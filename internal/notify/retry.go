// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notify

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

const MaxAttempts = 3

// RetryPolicy schedules the three outbox attempts at base delays of 10 s,
// 60 s and 300 s. Sample supplies a value in [0,1) for up to 20% additional
// jitter. Nil makes the schedule deterministic.
type RetryPolicy struct {
	Sample func() float64
}

func (p RetryPolicy) delay(previousAttempts int) time.Duration {
	base := [...]time.Duration{10 * time.Second, time.Minute, 5 * time.Minute}[previousAttempts]
	if p.Sample == nil {
		return base
	}
	return base + time.Duration(p.Sample()*0.2*float64(base))
}

// Enqueue prepares the first scheduled attempt for store.Notify.Enqueue.
func (p RetryPolicy) Enqueue(targetID int64, event Event) (domain.OutboxItem, error) {
	payload, err := json.Marshal(event)
	if err != nil {
		return domain.OutboxItem{}, err
	}
	return domain.OutboxItem{TargetID: targetID, Channel: event.Channel, Kind: event.Kind,
		Payload: string(payload), State: domain.OutboxPending, Created: event.Time,
		NextTry: event.Time.Add(p.delay(0))}, nil
}

// ReadyAt applies the default ten-second per-target cap to a pending attempt.
// lastAttempt is the last dispatch for this target across all of its items.
func ReadyAt(item domain.OutboxItem, lastAttempt time.Time) time.Time {
	if !lastAttempt.IsZero() && lastAttempt.Add(10*time.Second).After(item.NextTry) {
		return lastAttempt.Add(10 * time.Second)
	}
	return item.NextTry
}

// AfterAttempt computes the state for MarkSent or MarkFailed. Status zero
// represents a transport failure. Local policy errors are permanent.
func (p RetryPolicy) AfterAttempt(item domain.OutboxItem, now time.Time, status int, err error) domain.OutboxItem {
	if item.State != domain.OutboxPending || item.Attempts < 0 || item.Attempts >= MaxAttempts {
		return item
	}
	item.Attempts++
	item.NextTry = time.Time{}
	if err == nil && status >= 200 && status < 300 {
		item.State, item.SentAt, item.LastError = domain.OutboxSent, &now, ""
		return item
	}
	transient := status == 0 || status == 408 || status == 425 || status == 429 || status >= 500 && status < 600
	switch {
	case errors.Is(err, ErrPrivateTarget):
		transient = false
		item.LastError = ErrPrivateTarget.Error()
	case errors.Is(err, ErrInvalidTarget):
		transient = false
		item.LastError = ErrInvalidTarget.Error()
	case status == 0:
		item.LastError = "notification transport failed"
	default:
		item.LastError = StatusText(status)
	}
	if transient && item.Attempts < MaxAttempts {
		item.NextTry = now.Add(p.delay(item.Attempts))
	} else {
		item.State = domain.OutboxFailed
	}
	return item
}
