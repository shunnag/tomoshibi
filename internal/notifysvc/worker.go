// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notifysvc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/mailer"
	"github.com/shunnag/tomoshibi/internal/notify"
	"github.com/shunnag/tomoshibi/internal/notify/target"
	"github.com/shunnag/tomoshibi/internal/store"
)

// pollInterval is the longest sleep of the worker: items queued by
// another process, or left over from a previous run, are found within it.
const pollInterval = 30 * time.Second

// batchSize is the number of due items read at a time.
const batchSize = 100

// rateGap is the per-target cap: one dispatch every ten seconds
// (DESIGN 13.3, notify.ReadyAt).
const rateGap = 10 * time.Second

// Worker delivers the notification outbox (see the package documentation).
type Worker struct {
	store    store.Store
	settings core.SettingsSource
	clock    core.Clock
	log      *slog.Logger
	key      []byte
	mailer   mailer.Mailer

	// Transport returns the HTTP transport for a policy; nil =
	// notify.PinnedTransport. Tests replace it.
	Transport func(notify.URLPolicy) http.RoundTripper
	// AllowLoopback admits targets on this machine's loopback address. It
	// is for end-to-end tests with a mock receiver only, set from the
	// environment of the process, never from a runtime setting.
	AllowLoopback bool

	retry notify.RetryPolicy

	mu     sync.Mutex
	last   map[int64]time.Time // target -> last dispatch
	nextAt time.Time           // earliest known future attempt

	wake     chan struct{}
	stop     chan struct{}
	done     chan struct{}
	started  atomic.Bool
	startOne sync.Once
	stopOne  sync.Once
}

// NewWorker returns the outbox worker; key decrypts target parameters.
func NewWorker(st store.Store, settings core.SettingsSource, clock core.Clock, log *slog.Logger, key []byte, m mailer.Mailer) *Worker {
	if log == nil {
		log = slog.Default()
	}
	if m == nil {
		m = mailer.Disabled{}
	}
	return &Worker{store: st, settings: settings, clock: clock, log: log, key: key, mailer: m,
		last: map[int64]time.Time{}, wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{})}
}

// policy is the outbound policy of the current settings (DESIGN 13.3).
func (w *Worker) policy() notify.URLPolicy {
	return notify.URLPolicy{AllowHTTP: true, AllowPrivate: w.settings.Settings().Bool(config.KeyNotifyAllowPrivate),
		AllowLoopback: w.AllowLoopback}
}

func (w *Worker) transport(p notify.URLPolicy) http.RoundTripper {
	if w.Transport != nil {
		return w.Transport(p)
	}
	return notify.PinnedTransport{Policy: p}
}

// Enqueue puts an event for a target into the outbox (first attempt after
// the policy's first delay).
func (w *Worker) Enqueue(ctx context.Context, targetID int64, e notify.Event) error {
	item, err := w.retry.Enqueue(targetID, e)
	if err != nil {
		return err
	}
	if _, err := w.store.Notify().Enqueue(ctx, item); err != nil {
		return err
	}
	w.noteNext(item.NextTry)
	return nil
}

func (w *Worker) noteNext(t time.Time) {
	w.mu.Lock()
	if w.nextAt.IsZero() || t.Before(w.nextAt) {
		w.nextAt = t
	}
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// reserve claims the dispatch slot of a target; it returns how long the
// caller must wait when the target was used less than ten seconds ago.
func (w *Worker) reserve(targetID int64, now time.Time) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	if last, ok := w.last[targetID]; ok && now.Sub(last) < rateGap && !now.Before(last) {
		return rateGap - now.Sub(last)
	}
	w.last[targetID] = now
	return 0
}

// RunOnce attempts every due item whose target is not rate-capped and
// returns how long the worker may sleep.
func (w *Worker) RunOnce(ctx context.Context) time.Duration {
	now := w.clock.Now()
	w.mu.Lock()
	if !w.nextAt.After(now) {
		w.nextAt = time.Time{}
	}
	w.mu.Unlock()
	wait := pollInterval
	items, err := w.store.Notify().Due(ctx, now, batchSize)
	if err != nil {
		w.log.Warn("notification outbox not read", "err", err)
		return wait
	}
	// slots is the next free dispatch time of each target in this pass.
	slots := map[int64]time.Time{}
	for _, it := range items {
		w.mu.Lock()
		last := w.last[it.TargetID]
		w.mu.Unlock()
		ready := notify.ReadyAt(it, last)
		if s, ok := slots[it.TargetID]; ok && s.After(ready) {
			ready = s
		}
		if !ready.After(now) {
			if d := w.reserve(it.TargetID, now); d > 0 {
				ready = now.Add(d)
			}
		}
		if ready.After(now) {
			// Capped by the target's rate: the item moves to its own slot
			// behind the target's earlier items, so that one busy target
			// cannot fill every batch and hold back other targets.
			if err := w.store.Notify().MarkFailed(ctx, it.ID, it.Attempts, ready, it.LastError, false); err != nil {
				w.log.Warn("notification not rescheduled", "item", it.ID, "err", err)
			}
			slots[it.TargetID] = ready.Add(rateGap)
			wait = min(wait, ready.Sub(now))
			continue
		}
		w.attempt(ctx, it)
		slots[it.TargetID] = now.Add(rateGap)
	}
	if len(items) == batchSize {
		wait = 0 // more items are due: read the next batch at once
	}
	w.mu.Lock()
	if !w.nextAt.IsZero() {
		wait = min(wait, max(w.nextAt.Sub(w.clock.Now()), 0))
	}
	w.mu.Unlock()
	return max(wait, 100*time.Millisecond)
}

// attempt makes one delivery attempt of an outbox item and records it.
func (w *Worker) attempt(ctx context.Context, it domain.OutboxItem) {
	var status int
	var derr error
	t, err := w.store.Notify().Target(ctx, it.TargetID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		derr = fmt.Errorf("%w: the target was deleted", notify.ErrInvalidTarget)
	case err != nil:
		w.log.Warn("notification target not read", "target", it.TargetID, "err", err)
		return
	default:
		var e notify.Event
		if err := json.Unmarshal([]byte(it.Payload), &e); err != nil {
			derr = fmt.Errorf("%w: unreadable payload", notify.ErrInvalidTarget)
		} else {
			status, derr = w.deliver(ctx, t, e)
		}
	}
	next := w.retry.AfterAttempt(it, w.clock.Now(), status, derr)
	switch next.State {
	case domain.OutboxSent:
		err = w.store.Notify().MarkSent(ctx, it.ID, *next.SentAt)
	default:
		err = w.store.Notify().MarkFailed(ctx, it.ID, next.Attempts, next.NextTry, next.LastError, next.State == domain.OutboxFailed)
		if next.State == domain.OutboxPending {
			w.noteNext(next.NextTry)
		} else {
			w.log.Warn("notification not delivered", "target", it.TargetID, "item", it.ID, "kind", it.Kind,
				"attempts", next.Attempts, "error", next.LastError)
		}
	}
	if err != nil {
		w.log.Warn("notification outcome not recorded", "item", it.ID, "err", err)
	}
}

// deliver sends one event to a target now: the HTTP status (0 when there
// was none) and an error safe to show (never the parameters).
func (w *Worker) deliver(ctx context.Context, t domain.NotifyTarget, e notify.Event) (int, error) {
	p, err := target.Open(w.key, t.ParamEnc)
	if t.Service == domain.ServiceLINENotify {
		return 0, fmt.Errorf("%w: LINE Notify has been discontinued", notify.ErrInvalidTarget)
	}
	if err != nil {
		return 0, fmt.Errorf("%w: the target's settings cannot be read; enter them again", notify.ErrInvalidTarget)
	}
	if t.Service == domain.ServiceEmail {
		return w.mail(ctx, p.Param, e)
	}
	policy := w.policy()
	msg, err := target.Build(ctx, t, p, e, policy, "")
	if err != nil {
		if errors.Is(err, notify.ErrPrivateTarget) {
			return 0, notify.ErrPrivateTarget
		}
		if errors.Is(err, notify.ErrInvalidTarget) {
			return 0, notify.ErrInvalidTarget
		}
		return 0, fmt.Errorf("%w: the request could not be built", notify.ErrInvalidTarget)
	}
	return notify.Send(w.transport(policy), policy, msg.HTTP)
}

// mail sends an event to an e-mail target through the instance mailer.
func (w *Worker) mail(ctx context.Context, to string, e notify.Event) (int, error) {
	addr, err := mail.ParseAddress(to)
	if err != nil || addr.Address != to || strings.ContainsAny(e.Title, "\r\n") {
		return 0, notify.ErrInvalidTarget
	}
	if !w.mailer.Configured() {
		return 0, fmt.Errorf("%w: e-mail is not configured on this server", notify.ErrInvalidTarget)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := w.mailer.Send(ctx, mailer.Message{To: []string{to}, Subject: e.Title, Text: e.Body()}); err != nil {
		if errors.Is(err, mailer.ErrNotConfigured) {
			return 0, fmt.Errorf("%w: e-mail is not configured on this server", notify.ErrInvalidTarget)
		}
		w.log.Warn("e-mail notification failed", "err", err)
		return 0, errors.New("e-mail delivery failed")
	}
	return 250, nil
}

// Start begins delivering in the background.
func (w *Worker) Start() {
	w.startOne.Do(func() {
		select {
		case <-w.stop:
			return
		default:
		}
		w.started.Store(true)
		go w.loop()
	})
}

func (w *Worker) loop() {
	defer close(w.done)
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-t.C:
		case <-w.wake:
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		wait := w.RunOnce(ctx)
		cancel()
		t.Reset(wait)
	}
}

// Stop ends the background delivery and waits for an attempt in progress.
func (w *Worker) Stop() {
	w.stopOne.Do(func() { close(w.stop) })
	w.startOne.Do(func() {})
	if w.started.Load() {
		<-w.done
	}
}
