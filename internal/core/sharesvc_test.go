// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
)

func TestShareVisibilityAndViewToken(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	sh := core.NewShares(n.st, n.set, n.clock, nil, "https://tomoshibi.example.invalid/")
	board := n.create(n.owner).Channel.DefaultBoard
	if _, err := sh.Get(ctx, n.other, board); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("other on a private board: %v", err)
	}
	s, err := sh.SetVisibility(ctx, n.owner, board, domain.VisibilityPublic)
	if err != nil || !isHex16(s.Board.ViewToken) || !s.Anonymous || s.Listed {
		t.Fatalf("published %+v %v", s, err)
	}
	first := s.Board.ViewToken
	if s, _ = sh.SetVisibility(ctx, n.owner, board, domain.VisibilityPublic); s.Board.ViewToken != first {
		t.Fatal("token changed while staying public")
	}
	if _, err := sh.Get(ctx, n.other, board); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("other on a public board: %v", err)
	}
	if _, err := sh.SetVisibility(ctx, n.admin, board, domain.VisibilityMembers); err != nil {
		t.Fatalf("admin: %v", err)
	}
	b, _ := n.st.Boards().Get(ctx, board)
	if b.ViewToken != "" {
		t.Fatal("token kept after unpublishing")
	}
	if s, _ = sh.SetVisibility(ctx, n.owner, board, domain.VisibilityPublic); s.Board.ViewToken == first {
		t.Fatal("old token revived")
	}
	if _, err := sh.SetVisibility(ctx, n.owner, board, "hidden"); err == nil {
		t.Fatal("unknown visibility accepted")
	}
	n.set.s, _ = config.NewSnapshot(map[string]any{config.KeyPublicRequireLogin: true, config.KeyPublicGallery: true})
	if s, _ = sh.Get(ctx, n.owner, board); s.Anonymous || !s.Listed {
		t.Fatalf("intranet mode %+v", s)
	}
	if _, _, err := sh.Gallery(ctx, domain.Actor{}, 1); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("anonymous gallery in intranet mode: %v", err)
	}
	cards, total, err := sh.Gallery(ctx, n.viewer, 1)
	if err != nil || total != 1 || len(cards) != 1 || cards[0].OwnerName != "User A" {
		t.Fatalf("gallery %+v %d %v", cards, total, err)
	}
}

func TestKioskLinks(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	sh := core.NewShares(n.st, n.set, n.clock, nil, "https://tomoshibi.example.invalid/")
	board := n.create(n.owner).Channel.DefaultBoard
	if _, _, _, err := sh.CreateKioskLink(ctx, n.other, board, "", nil); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("other: %v", err)
	}
	past := n.clock.Now().Add(-time.Hour)
	if _, _, _, err := sh.CreateKioskLink(ctx, n.owner, board, "", &past); err == nil {
		t.Fatal("expiry in the past accepted")
	}
	k, token, url, err := sh.CreateKioskLink(ctx, n.owner, board, " Lobby ", nil)
	if err != nil || k.Label != "Lobby" || len(token) != 32 || url != "https://tomoshibi.example.invalid/k/"+token {
		t.Fatalf("created %+v %q %q %v", k, token, url, err)
	}
	if !bytes.Equal(k.TokenHash, auth.HashToken(token)) || !bytes.Equal(core.KioskHash(token), auth.HashToken(token)) {
		t.Fatal("the stored hash is not the one the exchange checks")
	}
	if err := sh.RevokeKioskLink(ctx, n.other, k.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("other revokes: %v", err)
	}
	if err := sh.RevokeKioskLink(ctx, n.admin, k.ID); err != nil {
		t.Fatalf("admin revokes: %v", err)
	}
	links, _ := sh.KioskLinks(ctx, n.owner, board)
	if len(links) != 1 || links[0].RevokedAt == nil {
		t.Fatalf("links %+v", links)
	}
}
