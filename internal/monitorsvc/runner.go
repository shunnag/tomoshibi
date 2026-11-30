// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package monitorsvc

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/monitor"
	"github.com/shunnag/tomoshibi/internal/notify"
	"github.com/shunnag/tomoshibi/internal/store"
)

// DefaultEvalBound is how long a device reply waits at most for the
// monitor evaluation of its ingest; a slower evaluation finishes beside it.
const DefaultEvalBound = 500 * time.Millisecond

// needsTTL bounds how long the "nothing to evaluate" answer of a channel
// is trusted (monitors created outside this process, e.g. by an import).
const needsTTL = time.Minute

// Runner evaluates monitors (see the package documentation).
type Runner struct {
	store    store.Store
	settings core.SettingsSource
	clock    core.Clock
	log      *slog.Logger

	// Enqueue puts a fired event into the notification outbox; nil drops
	// events (tests of the latch only).
	Enqueue func(ctx context.Context, target int64, e notify.Event) error
	// PublicURL is server.public_url, for the board link of messages.
	PublicURL string
	// EvalBound is how long AfterIngest waits; 0 = DefaultEvalBound.
	EvalBound time.Duration

	locks sync.Map // channel id -> *sync.Mutex
	zones sync.Map // time zone name -> *time.Location

	pendMu  sync.Mutex
	pending map[int64]chan struct{} // channel id -> done of a queued evaluation

	needMu sync.Mutex
	needs  map[int64]needEntry

	wake     chan struct{}
	stop     chan struct{}
	done     chan struct{}
	evals    sync.WaitGroup
	started  atomic.Bool
	startOne sync.Once
	stopOne  sync.Once
}

type needEntry struct {
	need bool
	at   time.Time
}

// NewRunner returns a runner; Start begins the receive-monitor scheduler.
func NewRunner(st store.Store, settings core.SettingsSource, clock core.Clock, log *slog.Logger) *Runner {
	if log == nil {
		log = slog.Default()
	}
	return &Runner{store: st, settings: settings, clock: clock, log: log, needs: map[int64]needEntry{}, pending: map[int64]chan struct{}{},
		wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{})}
}

// lock serialises the monitor changes of one channel.
func (r *Runner) lock(ch int64) func() {
	v, _ := r.locks.LoadOrStore(ch, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// Changed tells the runner that the monitors of channel ch changed: the
// ingest shortcut is recomputed and the scheduler looks again.
func (r *Runner) Changed(ch int64) {
	r.needMu.Lock()
	delete(r.needs, ch)
	r.needMu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// mayNeed reports whether an ingest of ch can change a monitor.
func (r *Runner) mayNeed(ch int64) bool {
	r.needMu.Lock()
	defer r.needMu.Unlock()
	e, ok := r.needs[ch]
	return !ok || e.need || time.Since(e.at) > needsTTL
}

func (r *Runner) setNeed(ch int64, need bool) {
	r.needMu.Lock()
	r.needs[ch] = needEntry{need: need, at: time.Now()}
	r.needMu.Unlock()
}

// AfterIngest evaluates the monitors of channel ch after an accepted
// ingest request stored points. It waits at most EvalBound and never
// fails: errors are logged. An evaluation of ch that is queued but has
// not read the channel yet covers this ingest too (it reads the committed
// points when it starts), so at most one evaluation per channel waits
// beside the one running.
func (r *Runner) AfterIngest(ctx context.Context, ch int64) {
	if !r.mayNeed(ch) {
		return
	}
	r.pendMu.Lock()
	select {
	case <-r.stop: // under pendMu: no evaluation starts once Stop waits
		r.pendMu.Unlock()
		return
	default:
	}
	done, queued := r.pending[ch]
	if !queued {
		done = make(chan struct{})
		r.pending[ch] = done
		r.evals.Add(1)
		go r.evaluateQueued(context.WithoutCancel(ctx), ch, done)
	}
	r.pendMu.Unlock()
	bound := r.EvalBound
	if bound <= 0 {
		bound = DefaultEvalBound
	}
	t := time.NewTimer(bound)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
}

// evaluateQueued runs a queued evaluation of ch; it stops being the
// queued one when it holds the channel's lock, before it reads anything.
func (r *Runner) evaluateQueued(ctx context.Context, ch int64, done chan struct{}) {
	defer r.evals.Done()
	defer close(done)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := r.evaluate(ctx, ch, func() {
		r.pendMu.Lock()
		if r.pending[ch] == done {
			delete(r.pending, ch)
		}
		r.pendMu.Unlock()
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		r.log.Warn("monitors not evaluated after ingest", "channel", ch, "err", err)
	}
}

// location returns the instance time zone (UTC when unknown), cached.
func (r *Runner) location(name string) *time.Location {
	if v, ok := r.zones.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		loc = time.UTC
	}
	r.zones.Store(name, loc)
	return loc
}

// engine returns the monitor engine for messages to the owner of ch.
func (r *Runner) engine(ctx context.Context, ch domain.Channel) monitor.Engine {
	s := r.settings.Settings()
	locale := s.String(config.KeyInstanceDefaultLocale)
	if u, err := r.store.Users().Get(ctx, ch.UserID); err == nil && u.Locale != "" {
		locale = u.Locale
	}
	return monitor.Engine{Clock: r.clock, Locale: locale, Location: r.location(s.String(config.KeyInstanceTimezone)),
		PublicURL: r.PublicURL}
}

// Evaluate applies one accepted ingest of channel ch: a fired receive
// monitor re-arms, and every switched-on data rule with a target is
// evaluated over the newest N visible points carrying its field.
func (r *Runner) Evaluate(ctx context.Context, ch int64) error {
	return r.evaluate(ctx, ch, nil)
}

// evaluate is Evaluate; locked runs once the channel's lock is held.
func (r *Runner) evaluate(ctx context.Context, ch int64, locked func()) error {
	unlock := r.lock(ch)
	defer unlock()
	if locked != nil {
		locked()
	}
	c, err := r.store.Channels().Get(ctx, ch)
	if errors.Is(err, store.ErrNotFound) {
		r.setNeed(ch, false)
		return nil
	}
	if err != nil {
		return err
	}
	alive, aerr := r.store.Monitors().Alive(ctx, ch)
	if aerr != nil && !errors.Is(aerr, store.ErrNotFound) {
		return aerr
	}
	rules, err := r.store.Monitors().DataRules(ctx, ch)
	if err != nil {
		return err
	}
	var eng monitor.Engine
	engReady := false
	getEngine := func() monitor.Engine {
		if !engReady {
			eng, engReady = r.engine(ctx, c), true
		}
		return eng
	}
	if aerr == nil && alive.Active && alive.Notified {
		next, _ := getEngine().OnIngest(alive, c, nil)
		if next.Notified != alive.Notified {
			if err := r.store.Monitors().SetLatch(ctx, next.ID, next.Notified, next.ArmedAt, next.Updated); err != nil {
				return err
			}
		}
	}
	need := false
	for _, m := range rules {
		if !m.Active || m.NotifyID == 0 || monitor.ValidateRule(m.Rule) != nil {
			continue
		}
		need = true
		field := int(m.Rule.Field[1] - '0')
		pts, err := r.store.Points().Query(ctx, store.PointQuery{Channel: ch, From: math.MinInt64, To: math.MaxInt64,
			Limit: m.Rule.Num, ExcludeHidden: true, RequireField: field})
		if err != nil {
			return err
		}
		next, ev := getEngine().OnIngest(m, c, pts)
		if next.Notified == m.Notified {
			continue
		}
		if err := r.fire(ctx, m, next, ev); err != nil {
			return err
		}
	}
	r.setNeed(ch, need)
	return nil
}

// fire persists a latch change and enqueues its event. When the event
// cannot be queued the latch is put back, so that the next evaluation
// tries again rather than losing the notification.
func (r *Runner) fire(ctx context.Context, before, after domain.Monitor, ev *notify.Event) error {
	if err := r.store.Monitors().SetLatch(ctx, after.ID, after.Notified, after.ArmedAt, after.Updated); err != nil {
		return err
	}
	if ev == nil || r.Enqueue == nil {
		return nil
	}
	if err := r.Enqueue(ctx, after.NotifyID, *ev); err != nil {
		if rerr := r.store.Monitors().SetLatch(ctx, before.ID, before.Notified, before.ArmedAt, r.clock.Now()); rerr != nil {
			r.log.Warn("monitor latch not restored after a failed enqueue", "monitor", before.ID, "err", rerr)
		}
		return err
	}
	r.log.Info("monitor fired", "channel", after.Channel, "monitor", after.ID, "kind", string(after.Kind), "target", after.NotifyID)
	return nil
}

// Tick checks every switched-on receive monitor once and returns how long
// the scheduler may sleep: until the next monitor is due, at most
// monitor.CheckInterval.
func (r *Runner) Tick(ctx context.Context) time.Duration {
	wait := monitor.CheckInterval
	active, err := r.store.Monitors().ListActive(ctx, domain.MonitorAlive)
	if err != nil {
		r.log.Warn("receive monitors not checked", "err", err)
		return wait
	}
	for _, m := range active {
		d, err := r.tickOne(ctx, m.Channel)
		if err != nil {
			r.log.Warn("receive monitor not checked", "channel", m.Channel, "err", err)
			continue
		}
		if d > 0 && d < wait {
			wait = d
		}
	}
	return wait
}

// tickOne checks the receive monitor of ch and returns the time until it
// is due (0 when it is not waiting for anything).
func (r *Runner) tickOne(ctx context.Context, ch int64) (time.Duration, error) {
	unlock := r.lock(ch)
	defer unlock()
	m, err := r.store.Monitors().Alive(ctx, ch)
	if errors.Is(err, store.ErrNotFound) {
		return 0, nil
	}
	if err != nil || !m.Active {
		return 0, err
	}
	c, err := r.store.Channels().Get(ctx, ch)
	if errors.Is(err, store.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	st, err := r.store.Channels().State(ctx, ch)
	if err != nil {
		return 0, err
	}
	next, ev := r.engine(ctx, c).Tick(m, c, st.LastPost)
	if next.Notified != m.Notified || !sameTime(next.ArmedAt, m.ArmedAt) {
		if err := r.fire(ctx, m, next, ev); err != nil {
			return 0, err
		}
		if next.Notified {
			r.setNeed(ch, true) // the next arrival re-arms it
		}
	}
	if next.Notified || next.NotifyID == 0 {
		return 0, nil
	}
	base := next.Updated
	switch {
	case st.LastPost != 0:
		base = time.UnixMilli(st.LastPost)
	case next.ArmedAt != nil:
		base = *next.ArmedAt
	}
	due := base.Add(time.Duration(next.AliveMinutes) * time.Minute).Sub(r.clock.Now())
	return max(due, time.Second), nil
}

func sameTime(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

// Start begins the receive-monitor scheduler.
func (r *Runner) Start() {
	r.startOne.Do(func() {
		select {
		case <-r.stop:
			return
		default:
		}
		r.started.Store(true)
		go r.loop()
	})
}

func (r *Runner) loop() {
	defer close(r.done)
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-r.stop:
			return
		case <-t.C:
		case <-r.wake:
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		wait := r.Tick(ctx)
		cancel()
		t.Reset(wait)
	}
}

// Stop ends the scheduler and waits for running evaluations.
func (r *Runner) Stop() {
	r.stopOne.Do(func() {
		r.pendMu.Lock()
		close(r.stop)
		r.pendMu.Unlock()
	})
	r.startOne.Do(func() {}) // a runner stopped before Start never starts
	if r.started.Load() {
		<-r.done
	}
	r.evals.Wait()
}
