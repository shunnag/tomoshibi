// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package storetest

import (
	"errors"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// testPeekToken: PeekToken reads an unused, unexpired token without using
// it (input checks before ConsumeToken, DESIGN 11.2).
func testPeekToken(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	exp := now.Add(time.Hour)
	if err := s.Users().CreateToken(ctx(t), domain.UserToken{TokenHash: []byte{4}, Kind: domain.TokenInvite, Payload: "x", Expires: exp}); err != nil {
		t.Fatal(err)
	}
	if err := s.Users().CreateToken(ctx(t), domain.UserToken{TokenHash: []byte{5}, Kind: domain.TokenReset, UserID: u.ID, Expires: exp}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := s.Users().PeekToken(ctx(t), []byte{4}, domain.TokenInvite, now)
		if err != nil || got.Payload != "x" || got.UserID != 0 || got.UsedAt != nil || !got.Expires.Equal(exp) {
			t.Fatalf("PeekToken = %+v, %v", got, err)
		}
	}
	if _, err := s.Users().PeekToken(ctx(t), []byte{4}, domain.TokenReset, now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("wrong kind: %v", err)
	}
	if _, err := s.Users().PeekToken(ctx(t), []byte{4}, domain.TokenInvite, exp); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired: %v", err)
	}
	if got, err := s.Users().PeekToken(ctx(t), []byte{5}, domain.TokenReset, now); err != nil || got.UserID != u.ID {
		t.Fatalf("user token: %+v, %v", got, err)
	}
	if _, err := s.Users().ConsumeToken(ctx(t), []byte{4}, domain.TokenInvite, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Users().PeekToken(ctx(t), []byte{4}, domain.TokenInvite, now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("used token: %v", err)
	}
}

// testImportBatchLifecycle: a preview or rolled-back batch can be deleted
// so that the same file can be uploaded again; a committed one cannot.
func testImportBatchLifecycle(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001)
	sum := []byte("fedcba9876543210fedcba9876543210")
	if _, err := s.Imports().BatchBySHA(ctx(t), ch.ID, sum); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("BatchBySHA before any batch: %v", err)
	}
	b, err := s.Imports().CreateBatch(ctx(t), domain.ImportBatch{UserID: ch.UserID, Channel: ch.ID, SHA256: sum, Filename: "a.csv", Created: now})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Imports().BatchBySHA(ctx(t), ch.ID, sum); err != nil || got.ID != b.ID {
		t.Fatalf("BatchBySHA = %+v, %v", got, err)
	}
	if _, err := s.Imports().AppendRows(ctx(t), b.ID, []domain.Point{pt(100, 1)}, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Imports().DeleteBatch(ctx(t), b.ID); err != nil {
		t.Fatalf("DeleteBatch of a preview: %v", err)
	}
	if n := len(query(t, s, all(ch.ID))); n != 0 {
		t.Fatalf("%d rows of the deleted batch remain", n)
	}
	if _, err := s.Imports().Batch(ctx(t), b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted batch: %v", err)
	}
	b, err = s.Imports().CreateBatch(ctx(t), domain.ImportBatch{UserID: ch.UserID, Channel: ch.ID, SHA256: sum, Filename: "a.csv", Created: now})
	if err != nil {
		t.Fatalf("same file after DeleteBatch: %v", err)
	}
	if err := s.Imports().Commit(ctx(t), b.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Imports().DeleteBatch(ctx(t), b.ID); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("DeleteBatch of a committed batch: %v", err)
	}
	if err := s.Imports().Rollback(ctx(t), b.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Imports().DeleteBatch(ctx(t), b.ID); err != nil {
		t.Fatalf("DeleteBatch of a rolled-back batch: %v", err)
	}
	if err := s.Imports().DeleteBatch(ctx(t), b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("DeleteBatch twice: %v", err)
	}
	// PreviewBatches lists the previews only; deleting the channel removes
	// every batch of it.
	p, err := s.Imports().CreateBatch(ctx(t), domain.ImportBatch{UserID: ch.UserID, Channel: ch.ID, SHA256: []byte("preview"), Filename: "p.csv", Created: now})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Imports().CreateBatch(ctx(t), domain.ImportBatch{UserID: ch.UserID, Channel: ch.ID, SHA256: []byte("committed"), Filename: "c.csv", Created: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Imports().Commit(ctx(t), c.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Imports().PreviewBatches(ctx(t)); err != nil || len(list) != 1 || list[0].ID != p.ID || list[0].UserID != ch.UserID ||
		!list[0].Created.Equal(now) || list[0].State != domain.ImportPreview {
		t.Fatalf("PreviewBatches = %+v, %v", list, err)
	}
	if err := s.Channels().Delete(ctx(t), ch.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{p.ID, c.ID} {
		if _, err := s.Imports().Batch(ctx(t), id); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("batch %d of the deleted channel: %v", id, err)
		}
	}
	if list, err := s.Imports().PreviewBatches(ctx(t)); err != nil || len(list) != 0 {
		t.Fatalf("PreviewBatches after the channel was deleted = %+v, %v", list, err)
	}
}
