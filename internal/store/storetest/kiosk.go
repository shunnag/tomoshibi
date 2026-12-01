// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package storetest

import (
	"bytes"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// testKioskSessionsByBoard: ListByBoard returns the kiosk-link sessions of
// one board, oldest first, and no full sessions.
func testKioskSessionsByBoard(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	b1, err := s.Boards().Create(ctx(t), store.BoardCreate{UserID: u.ID, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	b2, err := s.Boards().Create(ctx(t), store.BoardCreate{UserID: u.ID, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	exp := now.Add(time.Hour)
	for i, x := range []domain.Session{
		{IDHash: []byte{31}, Kind: domain.SessionKioskLink, BoardID: b1.ID, UA: "kiosk-link/1"},
		{IDHash: []byte{30}, Kind: domain.SessionKioskLink, BoardID: b1.ID, UA: "kiosk-link/2"},
		{IDHash: []byte{32}, Kind: domain.SessionKioskLink, BoardID: b2.ID, UA: "kiosk-link/3"},
		{IDHash: []byte{33}, UserID: u.ID},
	} {
		x.Created, x.LastSeen, x.Expires = now.Add(time.Duration(i)*time.Second), now, exp
		if err := s.Sessions().Create(ctx(t), x); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.Sessions().ListByBoard(ctx(t), b1.ID)
	if err != nil || len(list) != 2 || !bytes.Equal(list[0].IDHash, []byte{31}) || !bytes.Equal(list[1].IDHash, []byte{30}) ||
		list[0].UA != "kiosk-link/1" || list[0].BoardID != b1.ID || list[0].Kind != domain.SessionKioskLink {
		t.Fatalf("ListByBoard = %+v, %v", list, err)
	}
	if list, err := s.Sessions().ListByBoard(ctx(t), 999); err != nil || len(list) != 0 {
		t.Fatalf("ListByBoard of no board = %+v, %v", list, err)
	}
}
