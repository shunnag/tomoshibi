// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package limit

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestBudgetOrderAndRelease(t *testing.T) {
	var b Budget
	ctx := context.Background()
	r1, err := b.Acquire(ctx, 6, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan int, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		r, err := b.Acquire(ctx, 6, 10) // waits for r1
		if err != nil {
			t.Error(err)
			return
		}
		got <- 2
		r()
	}()
	for b.Waiting() != 1 {
		time.Sleep(time.Millisecond)
	}
	go func() {
		defer wg.Done()
		r, err := b.Acquire(ctx, 1, 10) // fits, but queues behind the first waiter
		if err != nil {
			t.Error(err)
			return
		}
		got <- 3
		r()
	}()
	for b.Waiting() != 2 {
		time.Sleep(time.Millisecond)
	}
	if b.InUse() != 6 {
		t.Fatalf("in use %d", b.InUse())
	}
	r1()
	r1() // idempotent
	wg.Wait()
	if len(got) != 2 {
		t.Fatalf("%d waiters served", len(got))
	}
	if b.InUse() != 0 || b.Waiting() != 0 {
		t.Fatalf("in use %d, waiting %d", b.InUse(), b.Waiting())
	}
}

func TestBudgetCancelAndOversize(t *testing.T) {
	var b Budget
	r, _ := b.Acquire(context.Background(), 100, 10) // clamped to the capacity
	if b.InUse() != 10 {
		t.Fatalf("in use %d", b.InUse())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := b.Acquire(ctx, 1, 10); err == nil {
		t.Fatal("acquired beyond the capacity")
	}
	if b.Waiting() != 0 || b.InUse() != 10 {
		t.Fatalf("after timeout: waiting %d, in use %d", b.Waiting(), b.InUse())
	}
	r()
	// No limit.
	r2, err := b.Acquire(context.Background(), 5, 0)
	if err != nil || b.InUse() != 0 {
		t.Fatalf("capacity 0: %v, in use %d", err, b.InUse())
	}
	r2()
	// A waiter larger than a shrunk capacity still runs once the budget is idle.
	r3, _ := b.Acquire(context.Background(), 8, 10)
	done := make(chan struct{})
	go func() {
		r, err := b.Acquire(context.Background(), 8, 10)
		if err == nil {
			r()
		}
		close(done)
	}()
	for b.Waiting() != 1 {
		time.Sleep(time.Millisecond)
	}
	r4, _ := b.Acquire(context.Background(), 0, 4) // n 0: nothing reserved, capacity now 4
	r4()
	r3()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("waiter starved after the capacity shrank")
	}
}

func TestBuckets(t *testing.T) {
	var b Buckets
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	for i := range 3 {
		if !b.Take("a", 3, now) {
			t.Fatalf("take %d refused", i)
		}
	}
	if !b.Empty("a", 3, now) || b.Take("a", 3, now) {
		t.Fatal("bucket not empty after 3 takes")
	}
	if b.Empty("b", 3, now) {
		t.Fatal("unknown key reported empty")
	}
	now = now.Add(20 * time.Second) // one token back at 3 per minute
	if b.Empty("a", 3, now) || !b.Take("a", 3, now) || !b.Empty("a", 3, now) {
		t.Fatal("refill")
	}
	if !b.Take("a", 0, now) || b.Empty("a", 0, now) {
		t.Fatal("perMinute 0 must disable the limit")
	}
	// Bounded table: full buckets are forgotten to make room.
	small := Buckets{MaxKeys: 2}
	small.Take("x", 5, now)
	small.Take("y", 5, now)
	if !small.Take("z", 5, now) || small.Len() != 2 {
		t.Fatalf("full table: len %d", small.Len())
	}
	later := now.Add(2 * time.Minute)
	if !small.Take("z", 5, later) || small.Len() > 2 {
		t.Fatalf("after refill: len %d", small.Len())
	}
	if _, ok := small.m["z"]; !ok {
		t.Fatal("z not tracked after the full buckets were forgotten")
	}
}

func TestSampler(t *testing.T) {
	s := Sampler{Interval: time.Second, MaxKeys: 3}
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	if ok, n := s.Allow("a", now); !ok || n != 0 {
		t.Fatal("first line held back")
	}
	for range 5 {
		if ok, _ := s.Allow("a", now.Add(100*time.Millisecond)); ok {
			t.Fatal("line within the interval let through")
		}
	}
	if ok, n := s.Allow("a", now.Add(time.Second)); !ok || n != 5 {
		t.Fatalf("after the interval: %v %d", ok, n)
	}
	for i := range 10 {
		s.Allow("k"+strconv.Itoa(i), now)
	}
	if len(s.m) > 3+1 { // MaxKeys and the shared overflow key
		t.Fatalf("table grew to %d", len(s.m))
	}
}
