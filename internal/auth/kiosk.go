// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Kiosk links (DESIGN 11.5): a 128-bit token, shown once as 32 hex
// characters and stored as its SHA-256, is exchanged for a view-only
// session bound to one board.
const kioskTokenBytes = 16

// kioskLinkMark starts the user-agent column of a kiosk-link session,
// followed by the id of the link it was made from. Kiosk sessions have no
// account and never appear in a session list, so the column is free; the
// store schema is frozen (M0) and has no column of its own for the link.
// Resolve reads it back to end the session once the link is revoked or
// has expired.
const kioskLinkMark = "kiosk-link/"

// MaxKioskSessionsPerLink bounds the live sessions made from one kiosk
// link, so that whoever holds a link cannot grow the sessions table
// without bound. Each display that opened the link holds one session (a
// display that opens the link at every start makes a new one each time).
// An exchange beyond the bound ends the sessions idle longest, but never
// one in use (seen within KioskIdleAfter) unless it was made from the
// same client prefix: when every session is in use, the exchange waits
// (*ThrottledError), so a link holder elsewhere cannot log the displays
// out. It is also the number of exchanges of one link per hour.
const MaxKioskSessionsPerLink = 20

// --- last-auth ---

// KioskIdleAfter is how long a kiosk session must have gone unused before
// an exchange of its link may end it to make room. A display in use reads
// its board at least every few minutes (ui.poll_max_s, 300 s by default),
// and a session's last use is recorded at most once a minute.
const KioskIdleAfter = 15 * time.Minute

// kioskExchangesPerSource bounds the kiosk-link exchanges of one client
// prefix per hour (several displays behind one router share an address).
const kioskExchangesPerSource = 3 * MaxKioskSessionsPerLink

// --- end last-auth ---

// ErrNoKioskLink is the answer to a token that names no usable kiosk link
// (unknown, revoked or expired); the native API answers 404.
var ErrNoKioskLink = fmt.Errorf("%w: kiosk link", store.ErrNotFound)

// NewKioskToken returns a fresh kiosk-link token and its stored hash.
func NewKioskToken() (token string, hash []byte) {
	b := make([]byte, kioskTokenBytes)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go 1.24+)
	token = hex.EncodeToString(b)
	return token, HashToken(token)
}

// ValidKioskToken reports whether s has the form of a kiosk-link token.
func ValidKioskToken(s string) bool {
	if len(s) != 2*kioskTokenBytes {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// KioskLinkUsable reports whether a kiosk link may still open its board.
func KioskLinkUsable(l domain.KioskLink, now time.Time) bool {
	return l.RevokedAt == nil && (l.Expires == nil || now.Before(*l.Expires))
}

// ExchangeKioskToken starts a view-only session for the board of the
// kiosk link named by token (POST /kiosk/{token}/session). Unknown,
// revoked and expired tokens are ErrNoKioskLink and count as failures of
// the source prefix, which is throttled like logins (*ThrottledError).
// Exchanges are limited per link (MaxKioskSessionsPerLink an hour) and per
// source prefix (kioskExchangesPerSource an hour), and wait while every
// session of the link is in use (kioskRoom).
func (s *Service) ExchangeKioskToken(ctx context.Context, token, source string) (string, domain.Session, error) {
	key := "kiosk:" + sourcePrefix(source) // --- last-auth ---
	if err := throttled(s.sources, key); err != nil {
		return "", domain.Session{}, err
	}
	if wait := s.kioskSources.Wait(key); wait > 0 { // --- last-auth ---
		return "", domain.Session{}, &ThrottledError{RetryAfter: wait}
	}
	fail := func() (string, domain.Session, error) {
		s.sources.Fail(key)
		return "", domain.Session{}, ErrNoKioskLink
	}
	if !ValidKioskToken(token) {
		return fail()
	}
	link, err := s.store.Boards().KioskLinkByHash(ctx, HashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return fail()
	}
	if err != nil {
		return "", domain.Session{}, err
	}
	now := s.clock.Now().UTC().Truncate(time.Millisecond)
	if !KioskLinkUsable(link, now) {
		return fail()
	}
	// --- last-auth ---
	s.kioskMu.Lock()
	defer s.kioskMu.Unlock()
	linkKey := strconv.FormatInt(link.ID, 10)
	if wait := max(s.kioskSources.Wait(key), s.kioskLinks.Wait(linkKey)); wait > 0 {
		return "", domain.Session{}, &ThrottledError{RetryAfter: wait}
	}
	if err := s.kioskRoom(ctx, link.BoardID, kioskLinkMark+linkKey, sourcePrefix(source), now); err != nil {
		return "", domain.Session{}, err
	}
	// --- end last-auth ---
	idle, abs := s.lifetimes()
	session := randomToken(sessionTokenBytes)
	sess := domain.Session{IDHash: HashToken(session), Kind: domain.SessionKioskLink, BoardID: link.BoardID,
		Created: now, LastSeen: now, Expires: expiry(now, now, idle, abs), IP: source,
		UA: kioskLinkMark + strconv.FormatInt(link.ID, 10)}
	if link.Expires != nil && link.Expires.Before(sess.Expires) {
		sess.Expires = link.Expires.UTC().Truncate(time.Millisecond)
	}
	if err := s.store.Sessions().Create(ctx, sess); err != nil {
		if errors.Is(err, store.ErrConflict) { // the board was deleted meanwhile
			return fail()
		}
		return "", domain.Session{}, err
	}
	s.kioskSources.Take(key) // --- last-auth ---
	s.kioskLinks.Take(linkKey)
	if err := s.boundKioskSessions(ctx, link.BoardID, sess.UA, sess.IDHash, now); err != nil {
		return "", domain.Session{}, err
	}
	return session, sess, nil
}

// --- last-auth ---

// kioskStalest returns the sessions of the kiosk link marked mark on
// board, the expired ones first, then by last use, oldest first.
func (s *Service) kioskStalest(ctx context.Context, board int64, mark string, now time.Time) ([]domain.Session, error) {
	list, err := s.store.Sessions().ListByBoard(ctx, board)
	if err != nil {
		return nil, err
	}
	var own []domain.Session
	for _, x := range list {
		if x.UA == mark {
			own = append(own, x)
		}
	}
	used := func(x domain.Session) time.Time {
		if !now.Before(x.Expires) {
			return time.Time{}
		}
		return x.LastSeen
	}
	sort.SliceStable(own, func(i, j int) bool { return used(own[i]).Before(used(own[j])) })
	return own, nil
}

// kioskRoom makes room for one more session of the kiosk link marked mark,
// asked for by a client of prefix: beyond MaxKioskSessionsPerLink-1
// sessions it ends the ones idle longest among those it may end: expired
// ones, ones unused for KioskIdleAfter, and ones made from the same client
// prefix (a display that restarted and opens its link again replaces its
// own session; a client elsewhere cannot end a display in use). When that
// is not enough the exchange waits (*ThrottledError) until enough sessions
// have been idle long enough.
func (s *Service) kioskRoom(ctx context.Context, board int64, mark, prefix string, now time.Time) error {
	own, err := s.kioskStalest(ctx, board, mark, now)
	if err != nil {
		return err
	}
	excess := len(own) - (MaxKioskSessionsPerLink - 1)
	if excess <= 0 {
		return nil
	}
	var ends, busy []domain.Session // both stalest first
	for _, x := range own {
		if !now.Before(x.Expires) || now.Sub(x.LastSeen) >= KioskIdleAfter || sourcePrefix(x.IP) == prefix {
			ends = append(ends, x)
		} else {
			busy = append(busy, x)
		}
	}
	if short := excess - len(ends); short > 0 {
		return &ThrottledError{RetryAfter: max(time.Second, busy[short-1].LastSeen.Add(KioskIdleAfter).Sub(now))}
	}
	for _, x := range ends[:excess] {
		if err := s.store.Sessions().Delete(ctx, x.IDHash); err != nil {
			return err
		}
	}
	return nil
}

// boundKioskSessions ends the sessions of the kiosk link marked mark idle
// longest beyond MaxKioskSessionsPerLink (only concurrent exchanges get
// past kioskRoom); the new session keep is never one of them.
func (s *Service) boundKioskSessions(ctx context.Context, board int64, mark string, keep []byte, now time.Time) error {
	own, err := s.kioskStalest(ctx, board, mark, now)
	if err != nil {
		return err
	}
	others := own[:0]
	for _, x := range own {
		if !bytes.Equal(x.IDHash, keep) {
			others = append(others, x)
		}
	}
	for i := 0; i < len(others)+1-MaxKioskSessionsPerLink; i++ {
		if err := s.store.Sessions().Delete(ctx, others[i].IDHash); err != nil {
			return err
		}
	}
	return nil
}

// --- end last-auth ---

// kioskLinkLive reports whether the kiosk link a kiosk-link session was
// made from still exists and is usable.
func (s *Service) kioskLinkLive(ctx context.Context, sess domain.Session, now time.Time) (bool, error) {
	id, err := strconv.ParseInt(strings.TrimPrefix(sess.UA, kioskLinkMark), 10, 64)
	if !strings.HasPrefix(sess.UA, kioskLinkMark) || err != nil {
		return false, nil
	}
	links, err := s.store.Boards().KioskLinks(ctx, sess.BoardID)
	if err != nil {
		return false, err
	}
	for _, l := range links {
		if l.ID == id {
			return KioskLinkUsable(l, now), nil
		}
	}
	return false, nil
}
