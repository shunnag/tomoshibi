// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newTestClock() *testClock {
	return &testClock{t: time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC)}
}

func TestThrottleGrowingDelays(t *testing.T) {
	c := newTestClock()
	th := NewThrottle(c, 3)
	for i := 0; i < 3; i++ {
		th.Fail("k")
		if w := th.Wait("k"); w != 0 {
			t.Fatalf("free failure %d: wait %v", i+1, w)
		}
	}
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}
	for i, w := range want {
		th.Fail("k")
		if got := th.Wait("k"); got != w {
			t.Fatalf("failure %d: wait %v, want %v", i+4, got, w)
		}
		c.Advance(w)
		if got := th.Wait("k"); got != 0 {
			t.Fatalf("after waiting: %v", got)
		}
	}
	if th.Wait("other") != 0 {
		t.Fatal("keys are not independent")
	}
	th.Reset("k")
	if th.Wait("k") != 0 {
		t.Fatal("reset did not clear the key")
	}
}

func TestThrottleCapAndForget(t *testing.T) {
	c := newTestClock()
	th := NewThrottle(c, 0)
	for i := 0; i < 100; i++ {
		th.Fail("k")
	}
	if got := th.Wait("k"); got != 15*time.Minute {
		t.Fatalf("capped wait = %v", got)
	}
	c.Advance(time.Hour)
	if got := th.Wait("k"); got != 0 {
		t.Fatalf("not forgotten after an hour: %v", got)
	}
	th.Fail("k")
	if got := th.Wait("k"); got != time.Second {
		t.Fatalf("count did not restart: %v", got)
	}
}

func TestThrottleBounded(t *testing.T) {
	c := newTestClock()
	th := NewThrottle(c, 0)
	th.limit = 10
	for i := 0; i < 50; i++ {
		c.Advance(time.Millisecond)
		th.Fail(fmt.Sprint("k", i))
	}
	if n := len(th.keys); n > 10 {
		t.Fatalf("%d keys kept, limit 10", n)
	}
	if th.Wait("k49") == 0 {
		t.Fatal("the newest key was evicted")
	}
}
