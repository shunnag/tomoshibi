// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// ShareService implements public sharing (SPEC 4.9, DESIGN 11.5, 11.6):
// a board's visibility with its view token, the gallery of public boards
// and kiosk links. Board settings are managed by the owner and
// administrators (canEdit); a board the actor may not even read is
// ErrNotFound, a readable board that the actor may not change ErrForbidden.
type ShareService struct {
	store    store.Store
	settings SettingsSource
	clock    Clock
	log      *slog.Logger
	// PublicURL is server.public_url without a trailing slash; "" while
	// unset (kiosk URLs are then paths that the client completes).
	PublicURL string
}

// NewShares returns the sharing service.
func NewShares(st store.Store, settings SettingsSource, clock Clock, log *slog.Logger, publicURL string) *ShareService {
	if log == nil {
		log = slog.Default()
	}
	return &ShareService{store: st, settings: settings, clock: clock, log: log, PublicURL: strings.TrimRight(publicURL, "/")}
}

// GalleryPerPage is the number of boards on a gallery page (SPEC 4.9).
const GalleryPerPage = 16

// maxKioskLabel is the length limit of a kiosk link's label.
const maxKioskLabel = 80

// excerptLen is the length of a gallery card's description excerpt
// (Tomoshibi's own choice, SPEC 4.9).
const excerptLen = 100

// BoardShare is the sharing state of a board as its owner sees it.
type BoardShare struct {
	Board domain.Board
	// Anonymous: anyone with the link can read the board now (public,
	// public.boards on, no intranet mode).
	Anonymous bool
	// Listed: the board appears in the gallery now.
	Listed bool
}

// GalleryCard is one board of the gallery.
type GalleryCard struct {
	Board     domain.Board
	OwnerName string
	Excerpt   string
	Photo     string // https image of the board, or ""
}

// newViewToken returns a board view token: 16 lower-case hex characters,
// the form of a read key (SPEC 1.7 condition 4).
func newViewToken() string { return newKey() }

// VisibilityPatch is the board change for a new visibility (S-07): a
// board that becomes public gets a fresh view token, a public board keeps
// its token (or gets one when it has none), and a board that stops being
// public loses it, so that a later publication never revives an old
// token. Every path that changes a board's visibility applies it.
func VisibilityPatch(b domain.Board, vis domain.Visibility, now time.Time) store.BoardPatch {
	p := store.BoardPatch{Visibility: &vis, Now: now}
	switch {
	case vis == domain.VisibilityPublic && (b.Visibility != domain.VisibilityPublic || b.ViewToken == ""):
		t := newViewToken()
		p.ViewToken = &t
	case vis != domain.VisibilityPublic && b.ViewToken != "":
		empty := ""
		p.ViewToken = &empty
	}
	return p
}

// editable loads a board the actor may change.
func (s *ShareService) editable(ctx context.Context, a domain.Actor, id int64) (domain.Board, error) {
	b, err := s.store.Boards().Get(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Board{}, ErrNotFound
	}
	if err != nil {
		return domain.Board{}, err
	}
	if !canEdit(a, b) {
		if canView(a, b, s.settings.Settings()) {
			return domain.Board{}, ErrForbidden
		}
		return domain.Board{}, ErrNotFound
	}
	return b, nil
}

func (s *ShareService) share(b domain.Board) BoardShare {
	set := s.settings.Settings()
	public := b.Visibility == domain.VisibilityPublic && set.Bool(config.KeyPublicBoards)
	return BoardShare{Board: b,
		Anonymous: public && !set.Bool(config.KeyPublicRequireLogin),
		Listed:    public && set.Bool(config.KeyPublicGallery)}
}

// Get returns the sharing state of a board.
func (s *ShareService) Get(ctx context.Context, a domain.Actor, id int64) (BoardShare, error) {
	b, err := s.editable(ctx, a, id)
	if err != nil {
		return BoardShare{}, err
	}
	if b.Visibility == domain.VisibilityPublic && b.ViewToken == "" {
		// A board published by a path that did not issue a token (an
		// import, an older version) gets one now.
		if b, err = s.store.Boards().Update(ctx, b.ID, VisibilityPatch(b, b.Visibility, s.now())); err != nil {
			return BoardShare{}, err
		}
	}
	return s.share(b), nil
}

// SetVisibility changes a board's visibility with its view token.
func (s *ShareService) SetVisibility(ctx context.Context, a domain.Actor, id int64, vis domain.Visibility) (BoardShare, error) {
	switch vis {
	case domain.VisibilityPrivate, domain.VisibilityMembers, domain.VisibilityPublic:
	default:
		return BoardShare{}, domain.Invalid("visibility", "invalid", "private, members or public")
	}
	b, err := s.editable(ctx, a, id)
	if err != nil {
		return BoardShare{}, err
	}
	if b.Visibility != vis || vis == domain.VisibilityPublic && b.ViewToken == "" {
		if b, err = s.store.Boards().Update(ctx, b.ID, VisibilityPatch(b, vis, s.now())); err != nil {
			return BoardShare{}, err
		}
		s.log.Info("board visibility changed", "board", b.ID, "visibility", string(vis), "by", a.UserID)
	}
	return s.share(b), nil
}

// Gallery returns one page of public boards ordered by score (SPEC 4.9)
// with the total. It is ErrForbidden while the gallery or public boards
// are switched off, and for anonymous callers in intranet mode.
func (s *ShareService) Gallery(ctx context.Context, a domain.Actor, page int) ([]GalleryCard, int64, error) {
	set := s.settings.Settings()
	if !set.Bool(config.KeyPublicGallery) || !set.Bool(config.KeyPublicBoards) ||
		set.Bool(config.KeyPublicRequireLogin) && !isUser(a) {
		return nil, 0, ErrForbidden
	}
	if page < 1 {
		return nil, 0, domain.Invalid("page", "invalid", "a page number of at least 1")
	}
	boards, total, err := s.store.Boards().ListByVisibility(ctx, []domain.Visibility{domain.VisibilityPublic},
		store.Page{Page: page, PerPage: GalleryPerPage})
	if err != nil {
		return nil, 0, err
	}
	names := map[int64]string{}
	out := make([]GalleryCard, 0, len(boards))
	for _, b := range boards {
		name, ok := names[b.UserID]
		if !ok {
			u, err := s.store.Users().Get(ctx, b.UserID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return nil, 0, err
			}
			name, names[b.UserID] = u.Name, u.Name // display name only, never the e-mail
		}
		c := GalleryCard{Board: b, OwnerName: name, Excerpt: excerpt(b.Desc, excerptLen)}
		if strings.HasPrefix(b.BgImage, "https://") {
			c.Photo = b.BgImage
		}
		out = append(out, c)
	}
	return out, total, nil
}

// excerpt cuts s to n characters on a character boundary.
func excerpt(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n])) + "…"
}

func (s *ShareService) now() time.Time { return s.clock.Now().UTC().Truncate(time.Millisecond) }

// KioskLinks lists the kiosk links of a board (revoked ones included).
func (s *ShareService) KioskLinks(ctx context.Context, a domain.Actor, board int64) ([]domain.KioskLink, error) {
	b, err := s.editable(ctx, a, board)
	if err != nil {
		return nil, err
	}
	return s.store.Boards().KioskLinks(ctx, b.ID)
}

// KioskHash is the stored form of a kiosk-link token: its SHA-256, the
// same as auth.HashToken, which checks it at the exchange.
func KioskHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// CreateKioskLink adds a kiosk link to a board. The token (128 bits, 32
// hex characters) is returned once with the URL that opens it; only its
// hash is stored.
func (s *ShareService) CreateKioskLink(ctx context.Context, a domain.Actor, board int64, label string, expires *time.Time) (domain.KioskLink, string, string, error) {
	label = strings.TrimSpace(label)
	now := s.now()
	var bad []domain.FieldError
	if !utf8.ValidString(label) || utf8.RuneCountInString(label) > maxKioskLabel {
		bad = append(bad, domain.FieldError{Field: "label", Code: "too_long", Message: "at most 80 characters"})
	}
	if expires != nil && !expires.After(now) {
		bad = append(bad, domain.FieldError{Field: "expires", Code: "invalid", Message: "a time in the future"})
	}
	b, err := s.editable(ctx, a, board)
	if err != nil {
		return domain.KioskLink{}, "", "", err
	}
	if len(bad) > 0 {
		return domain.KioskLink{}, "", "", &domain.InvalidError{Fields: bad}
	}
	raw := make([]byte, 16)
	_, _ = rand.Read(raw) // crypto/rand.Read never fails (Go 1.24+)
	token := hex.EncodeToString(raw)
	k := domain.KioskLink{TokenHash: KioskHash(token), BoardID: b.ID, Label: label, Created: now}
	if expires != nil {
		e := expires.UTC().Truncate(time.Millisecond)
		k.Expires = &e
	}
	k, err = s.store.Boards().CreateKioskLink(ctx, k)
	if err != nil {
		return domain.KioskLink{}, "", "", err
	}
	s.log.Info("kiosk link created", "board", b.ID, "link", k.ID, "by", a.UserID)
	return k, token, s.PublicURL + "/k/" + token, nil
}

// RevokeKioskLink revokes a kiosk link of a board the actor may change;
// the sessions opened with it end at their next request.
func (s *ShareService) RevokeKioskLink(ctx context.Context, a domain.Actor, id int64) error {
	if !isUser(a) {
		return ErrNotFound
	}
	boards, err := s.store.Boards().ListByUser(ctx, a.UserID)
	if err != nil {
		return err
	}
	if a.Role == domain.RoleAdmin {
		all, _, err := s.store.Boards().ListByVisibility(ctx,
			[]domain.Visibility{domain.VisibilityPrivate, domain.VisibilityMembers, domain.VisibilityPublic}, store.Page{})
		if err != nil {
			return err
		}
		boards = append(boards, all...)
	}
	for _, b := range boards {
		links, err := s.store.Boards().KioskLinks(ctx, b.ID)
		if err != nil {
			return err
		}
		for _, l := range links {
			if l.ID != id {
				continue
			}
			if err := s.store.Boards().RevokeKioskLink(ctx, id, s.now()); err != nil {
				return err
			}
			s.log.Info("kiosk link revoked", "board", b.ID, "link", id, "by", a.UserID)
			return nil
		}
	}
	return ErrNotFound
}
