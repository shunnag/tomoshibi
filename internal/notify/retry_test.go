// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notify

import (
	"errors"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

func TestOutboxSchedule(t *testing.T) {
	at := time.Unix(100, 0).UTC()
	p := RetryPolicy{Sample: func() float64 { return .5 }}
	item, err := p.Enqueue(8, TestEvent(at, "en"))
	if err != nil {
		t.Fatal(err)
	}
	if item.TargetID != 8 || item.Kind != "test" || item.Payload == "" || item.Attempts != 0 || item.NextTry.Sub(at) != 11*time.Second {
		t.Fatalf("enqueue: %+v", item)
	}
	if got := ReadyAt(item, at.Add(4*time.Second)); !got.Equal(at.Add(14 * time.Second)) {
		t.Errorf("rate cap %s", got)
	}
	if got := ReadyAt(item, time.Time{}); !got.Equal(item.NextTry) {
		t.Errorf("first attempt %s", got)
	}
	for i, delay := range []time.Duration{66 * time.Second, 330 * time.Second, 0} {
		now := item.NextTry
		item = p.AfterAttempt(item, now, 503, nil)
		if item.Attempts != i+1 {
			t.Fatal("attempt count", item)
		}
		if delay == 0 {
			if item.State != domain.OutboxFailed || !item.NextTry.IsZero() {
				t.Fatal("retry after exhaustion", item)
			}
		} else if item.State != domain.OutboxPending || item.NextTry.Sub(now) != delay {
			t.Fatalf("retry %d: %+v", i, item)
		}
	}
	if got := p.AfterAttempt(item, at, 200, nil); got != item {
		t.Fatal("terminal item changed")
	}
}

func TestDeliveryClassification(t *testing.T) {
	at := time.Unix(0, 0)
	for _, tc := range []struct {
		status int
		err    error
		want   domain.OutboxState
	}{
		{200, nil, domain.OutboxSent}, {204, nil, domain.OutboxSent}, {301, nil, domain.OutboxFailed}, {400, nil, domain.OutboxFailed},
		{401, nil, domain.OutboxFailed}, {403, nil, domain.OutboxFailed}, {404, nil, domain.OutboxFailed},
		{408, nil, domain.OutboxPending}, {425, nil, domain.OutboxPending}, {429, nil, domain.OutboxPending},
		{500, nil, domain.OutboxPending}, {503, nil, domain.OutboxPending}, {0, errors.New("connection error"), domain.OutboxPending},
		{0, ErrInvalidTarget, domain.OutboxFailed},
	} {
		r := (RetryPolicy{}).AfterAttempt(domain.OutboxItem{State: domain.OutboxPending}, at, tc.status, tc.err)
		if r.State != tc.want || r.Attempts != 1 || (r.SentAt != nil) != (r.State == domain.OutboxSent) || (r.LastError == "") != (r.State == domain.OutboxSent) {
			t.Errorf("status %d, err %v: %+v", tc.status, tc.err, r)
		}
	}
}
