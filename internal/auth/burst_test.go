// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// --- last-auth: concurrent attempts ---

// TestLoginBackstopHoldsUnderBurst: guesses sent all at once from many
// networks cannot get past the account-wide count while the earlier ones
// are still being verified: at most the hashing slots overshoot it.
func TestLoginBackstopHoldsUnderBurst(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.user(t, "owner@example.invalid", "correct horse", domain.RoleMember, domain.UserActive)
	const n = 300
	var verified atomic.Int64
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := f.svc.Login(ctx, "owner@example.invalid", "wrong", fmt.Sprintf("2001:db8:%x::1", 0x1000+i))
			if errors.Is(err, ErrInvalidCredentials) {
				verified.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if got, limit := verified.Load(), int64(accountFreeFailures+cap(f.svc.sem)); got > limit {
		t.Fatalf("%d of %d simultaneous guesses were verified, want at most %d", got, n, limit)
	}
}

// TestKioskExchangeHoldsUnderBurst: exchanges sent all at once from many
// networks cannot end a display in use, and the link keeps its bound.
func TestKioskExchangeHoldsUnderBurst(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner := f.user(t, "owner@example.invalid", "correct horse", domain.RoleMember, domain.UserActive)
	b, err := f.db.Boards().Create(ctx, store.BoardCreate{UserID: owner.ID, Name: "b", Now: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	token, hash := NewKioskToken()
	if _, err := f.db.Boards().CreateKioskLink(ctx, domain.KioskLink{TokenHash: hash, BoardID: b.ID, Label: "wall",
		Created: f.clock.Now()}); err != nil {
		t.Fatal(err)
	}
	display, _, err := f.svc.ExchangeKioskToken(ctx, token, "192.0.2.10")
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(time.Minute)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range 60 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, _, err := f.svc.ExchangeKioskToken(ctx, token, fmt.Sprintf("2001:db8:%x::1", 0x200+i))
			var te *ThrottledError
			if err != nil && !errors.As(err, &te) {
				t.Errorf("exchange %d: %v", i, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if _, _, err := f.svc.Resolve(ctx, display); err != nil {
		t.Fatalf("the display in use was logged out: %v", err)
	}
	list, err := f.db.Sessions().ListByBoard(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) > MaxKioskSessionsPerLink {
		t.Fatalf("%d sessions of the link", len(list))
	}
}

// --- end last-auth ---
