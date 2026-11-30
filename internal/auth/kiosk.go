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
// link: an exchange beyond it ends the oldest, so that whoever holds a link
// cannot grow the sessions table without bound. Each display that opened
// the link holds one session (a display that opens the link at every start
// makes a new one each time; its older ones are the first to go).
const MaxKioskSessionsPerLink = 20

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
// the source, which is throttled like logins (*ThrottledError).
func (s *Service) ExchangeKioskToken(ctx context.Context, token, source string) (string, domain.Session, error) {
	key := "kiosk:" + source
	if err := throttled(s.sources, key); err != nil {
		return "", domain.Session{}, err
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
	if err := s.boundKioskSessions(ctx, link.BoardID, sess.UA, sess.IDHash); err != nil {
		return "", domain.Session{}, err
	}
	return session, sess, nil
}

// boundKioskSessions ends the oldest sessions of the kiosk link marked
// mark beyond MaxKioskSessionsPerLink; the new session keep is never one
// of them.
func (s *Service) boundKioskSessions(ctx context.Context, board int64, mark string, keep []byte) error {
	list, err := s.store.Sessions().ListByBoard(ctx, board)
	if err != nil {
		return err
	}
	own := []domain.Session{} // oldest first, the new one last
	for _, x := range list {
		if x.UA == mark && !bytes.Equal(x.IDHash, keep) {
			own = append(own, x)
		}
	}
	own = append(own, domain.Session{IDHash: keep})
	for i := 0; i < len(own)-MaxKioskSessionsPerLink; i++ {
		if err := s.store.Sessions().Delete(ctx, own[i].IDHash); err != nil {
			return err
		}
	}
	return nil
}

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
