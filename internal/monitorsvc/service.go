// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package monitorsvc

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/monitor"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Service manages the monitors of channels for the native API. Owners and
// administrators of a channel manage its monitors; for anyone else the
// channel does not exist (core.ErrNotFound), as for the channel itself.
type Service struct {
	store    store.Store
	settings core.SettingsSource
	clock    core.Clock
	log      *slog.Logger
	runner   *Runner
}

// NewService returns the monitor service; changes go through runner's
// per-channel lock and wake it.
func NewService(st store.Store, settings core.SettingsSource, clock core.Clock, log *slog.Logger, runner *Runner) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{store: st, settings: settings, clock: clock, log: log, runner: runner}
}

// Input carries the members of AliveMonitorInput and DataMonitorInput as
// they arrived: numbers may be numeric strings, notify a number, a digit
// string or "", active a boolean or "true"/"false" (SPEC 2.9). A nil
// member is absent.
type Input struct {
	Minutes, Field, Num, Calc, Eval, Val1, Val2, Notify, Active json.RawMessage
}

// AliveView is a receive monitor with the channel's last arrival.
type AliveView struct {
	Monitor  domain.Monitor
	LastPost int64 // epoch ms; 0 = never
}

// ChannelMonitors is one channel of the monitor overview.
type ChannelMonitors struct {
	Channel  domain.Channel
	LastPost int64
	Alive    *domain.Monitor
	Data     []domain.Monitor
}

// channel returns a channel the actor manages.
func (s *Service) channel(ctx context.Context, a domain.Actor, ch int64) (domain.Channel, error) {
	if a.UserID == 0 || a.Session != domain.SessionFull {
		return domain.Channel{}, core.ErrForbidden
	}
	c, err := s.store.Channels().Get(ctx, ch)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Channel{}, core.ErrNotFound
	}
	if err != nil {
		return domain.Channel{}, err
	}
	if c.UserID != a.UserID && a.Role != domain.RoleAdmin {
		return domain.Channel{}, core.ErrNotFound
	}
	return c, nil
}

// changeable returns a channel whose monitors the actor may change: as
// channel, and core.ErrForbidden for an account demoted to viewer (it
// keeps reading the monitors of the channels it owns).
func (s *Service) changeable(ctx context.Context, a domain.Actor, ch int64) (domain.Channel, error) {
	c, err := s.channel(ctx, a, ch)
	if err != nil {
		return c, err
	}
	if a.Role == domain.RoleViewer {
		return domain.Channel{}, core.ErrForbidden
	}
	return c, nil
}

func (s *Service) now() time.Time { return s.clock.Now().UTC().Truncate(time.Millisecond) }

func (s *Service) engine() monitor.Engine { return monitor.Engine{Clock: nowClock{s.now}} }

type nowClock struct{ now func() time.Time }

func (c nowClock) Now() time.Time { return c.now() }

// parseError words a monitor.Parse error as a field error of the API.
func parseError(err error) error {
	msg := err.Error()
	fields := []struct{ prefix, field string }{
		{"alive", "minutes"}, {"specify alive", "minutes"}, {"num", "num"}, {"val1", "val1"},
		{"threshold", "val1"}, {"val2", "val2"}, {"range requires", "val2"}, {"notify", "notify"},
		{"active", "active"}, {"field must", "field"}, {"unknown aggregate", "calc"},
		{"unknown comparison", "eval"}, {"index", "index"},
	}
	for _, f := range fields {
		if strings.HasPrefix(msg, f.prefix) {
			return domain.Invalid(f.field, "invalid", msg)
		}
	}
	return domain.Invalid("", "invalid", msg)
}

// checkTarget verifies that a monitor's target belongs to the channel
// owner and can deliver.
func (s *Service) checkTarget(ctx context.Context, owner, id int64) error {
	if id == 0 {
		return nil
	}
	t, err := s.store.Notify().Target(ctx, id)
	if errors.Is(err, store.ErrNotFound) || err == nil && t.UserID != owner {
		return domain.Invalid("notify", "unknown", "not a notification target of the channel owner")
	}
	if err != nil {
		return err
	}
	if t.Service == domain.ServiceLINENotify {
		return domain.Invalid("notify", "unusable", "LINE Notify has been discontinued")
	}
	return nil
}

func spec(m domain.Monitor) store.MonitorSpec {
	return store.MonitorSpec{AliveMinutes: m.AliveMinutes, Rule: m.Rule, NotifyID: m.NotifyID, Active: m.Active,
		Notified: m.Notified, ArmedAt: m.ArmedAt, Now: m.Updated}
}

func notifyJSON(id int64) json.RawMessage {
	if id == 0 {
		return json.RawMessage(`""`)
	}
	return json.RawMessage(strconv.Quote(strconv.FormatInt(id, 10)))
}

func number(v float64) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// Alive returns the receive monitor of a channel (core.ErrNotFound when
// it has none).
func (s *Service) Alive(ctx context.Context, a domain.Actor, ch int64) (AliveView, error) {
	c, err := s.channel(ctx, a, ch)
	if err != nil {
		return AliveView{}, err
	}
	m, err := s.store.Monitors().Alive(ctx, c.ID)
	if errors.Is(err, store.ErrNotFound) {
		return AliveView{}, core.ErrNotFound
	}
	if err != nil {
		return AliveView{}, err
	}
	return s.aliveView(ctx, m)
}

func (s *Service) aliveView(ctx context.Context, m domain.Monitor) (AliveView, error) {
	st, err := s.store.Channels().State(ctx, m.Channel)
	if err != nil {
		return AliveView{}, err
	}
	return AliveView{Monitor: m, LastPost: st.LastPost}, nil
}

// PutAlive creates or changes the receive monitor of a channel. Absent
// members keep their values (minutes is required for a new monitor); an
// edit keeps the switch unless active is given and always resets the
// latch (SPEC 4.11). A new monitor starts off unless active is given.
func (s *Service) PutAlive(ctx context.Context, a domain.Actor, ch int64, in Input) (AliveView, error) {
	c, err := s.changeable(ctx, a, ch)
	if err != nil {
		return AliveView{}, err
	}
	unlock := s.runner.lock(c.ID)
	defer s.runner.Changed(c.ID)
	defer unlock()
	existing, err := s.store.Monitors().Alive(ctx, c.ID)
	found := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return AliveView{}, err
	}
	obj := map[string]json.RawMessage{}
	if found {
		obj["alive"] = json.RawMessage(strconv.Itoa(existing.AliveMinutes))
		obj["notify"] = notifyJSON(existing.NotifyID)
	}
	for k, v := range map[string]json.RawMessage{"alive": in.Minutes, "notify": in.Notify, "active": in.Active} {
		if v != nil {
			obj[k] = v
		}
	}
	if obj["alive"] == nil {
		return AliveView{}, domain.Invalid("minutes", "required", "the receive interval in minutes is required")
	}
	raw, _ := json.Marshal(obj)
	cfg, err := monitor.Parse(domain.MonitorAlive, raw)
	if err != nil {
		return AliveView{}, parseError(err)
	}
	set := s.settings.Settings()
	if lo, hi := set.Int(config.KeyMonitorAliveMinMinutes), set.Int(config.KeyMonitorAliveMaxMinutes); int64(cfg.AliveMinutes) < lo || int64(cfg.AliveMinutes) > hi {
		return AliveView{}, domain.Invalid("minutes", "out_of_range", "between "+strconv.FormatInt(lo, 10)+" and "+strconv.FormatInt(hi, 10)+" minutes")
	}
	if err := s.checkTarget(ctx, c.UserID, cfg.NotifyID); err != nil {
		return AliveView{}, err
	}
	eng := s.engine()
	m := domain.Monitor{Kind: domain.MonitorAlive, Channel: c.ID}
	if found {
		m = existing
	}
	m = eng.Edit(m, cfg)
	if in.Active != nil {
		m = eng.Switch(m, cfg.Active)
	}
	saved, err := s.store.Monitors().PutAlive(ctx, c.ID, spec(m))
	if err != nil {
		return AliveView{}, err
	}
	return s.aliveView(ctx, saved)
}

// DeleteAlive removes the receive monitor of a channel.
func (s *Service) DeleteAlive(ctx context.Context, a domain.Actor, ch int64) error {
	c, err := s.changeable(ctx, a, ch)
	if err != nil {
		return err
	}
	unlock := s.runner.lock(c.ID)
	defer s.runner.Changed(c.ID)
	defer unlock()
	err = s.store.Monitors().DeleteAlive(ctx, c.ID)
	if errors.Is(err, store.ErrNotFound) {
		return core.ErrNotFound
	}
	return err
}

// DataRules lists the data-monitor rules of a channel by position.
func (s *Service) DataRules(ctx context.Context, a domain.Actor, ch int64) ([]domain.Monitor, error) {
	c, err := s.channel(ctx, a, ch)
	if err != nil {
		return nil, err
	}
	return s.store.Monitors().DataRules(ctx, c.ID)
}

// dataConfig parses a data rule from the stored rule (nil for a new one)
// with the members of in laid over it.
func (s *Service) dataConfig(base *domain.Monitor, in Input) (domain.Monitor, error) {
	obj := map[string]json.RawMessage{}
	if base != nil {
		r := base.Rule
		obj["field"], _ = json.Marshal(r.Field)
		obj["num"] = json.RawMessage(strconv.Itoa(r.Num))
		obj["calc"], _ = json.Marshal(r.Calc)
		obj["eval"], _ = json.Marshal(r.Eval)
		obj["val1"], obj["val2"] = number(r.Val1), number(r.Val2)
		obj["notify"] = notifyJSON(base.NotifyID)
	}
	for k, v := range map[string]json.RawMessage{"field": in.Field, "num": in.Num, "calc": in.Calc, "eval": in.Eval,
		"val1": in.Val1, "val2": in.Val2, "notify": in.Notify, "active": in.Active} {
		if v != nil {
			obj[k] = v
		}
	}
	for _, k := range []string{"field", "num", "calc", "eval", "val1"} {
		if obj[k] == nil {
			return domain.Monitor{}, domain.Invalid(k, "required", "required")
		}
	}
	for _, k := range []string{"field", "calc", "eval"} {
		if len(obj[k]) == 0 || obj[k][0] != '"' {
			return domain.Monitor{}, domain.Invalid(k, "invalid", "must be a string")
		}
	}
	raw, _ := json.Marshal(obj)
	cfg, err := monitor.Parse(domain.MonitorData, raw)
	if err != nil {
		return domain.Monitor{}, parseError(err)
	}
	if max := s.settings.Settings().Int(config.KeyMonitorDataMaxN); int64(cfg.Rule.Num) > max {
		return domain.Monitor{}, domain.Invalid("num", "out_of_range", "at most "+strconv.FormatInt(max, 10))
	}
	return cfg, nil
}

// AddDataRule appends a data-monitor rule; it starts off unless active is
// given.
func (s *Service) AddDataRule(ctx context.Context, a domain.Actor, ch int64, in Input) (domain.Monitor, error) {
	c, err := s.changeable(ctx, a, ch)
	if err != nil {
		return domain.Monitor{}, err
	}
	cfg, err := s.dataConfig(nil, in)
	if err != nil {
		return domain.Monitor{}, err
	}
	if err := s.checkTarget(ctx, c.UserID, cfg.NotifyID); err != nil {
		return domain.Monitor{}, err
	}
	unlock := s.runner.lock(c.ID)
	defer s.runner.Changed(c.ID)
	defer unlock()
	eng := s.engine()
	m := eng.Switch(eng.Edit(domain.Monitor{Kind: domain.MonitorData, Channel: c.ID}, cfg), cfg.Active)
	return s.store.Monitors().AddDataRule(ctx, c.ID, spec(m))
}

// UpdateDataRule changes rule index (merge); it keeps the switch unless
// active is given and resets the latch.
func (s *Service) UpdateDataRule(ctx context.Context, a domain.Actor, ch int64, index int, in Input) (domain.Monitor, error) {
	c, err := s.changeable(ctx, a, ch)
	if err != nil {
		return domain.Monitor{}, err
	}
	unlock := s.runner.lock(c.ID)
	defer s.runner.Changed(c.ID)
	defer unlock()
	rules, err := s.store.Monitors().DataRules(ctx, c.ID)
	if err != nil {
		return domain.Monitor{}, err
	}
	var base *domain.Monitor
	for i := range rules {
		if rules[i].Pos == index {
			base = &rules[i]
		}
	}
	if base == nil {
		return domain.Monitor{}, core.ErrNotFound
	}
	cfg, err := s.dataConfig(base, in)
	if err != nil {
		return domain.Monitor{}, err
	}
	if err := s.checkTarget(ctx, c.UserID, cfg.NotifyID); err != nil {
		return domain.Monitor{}, err
	}
	eng := s.engine()
	m := eng.Edit(*base, cfg)
	if in.Active != nil {
		m = eng.Switch(m, cfg.Active)
	}
	saved, err := s.store.Monitors().UpdateDataRule(ctx, c.ID, index, spec(m))
	if errors.Is(err, store.ErrNotFound) {
		return domain.Monitor{}, core.ErrNotFound
	}
	return saved, err
}

// DeleteDataRule removes rule index; later rules move down by one.
func (s *Service) DeleteDataRule(ctx context.Context, a domain.Actor, ch int64, index int) error {
	c, err := s.changeable(ctx, a, ch)
	if err != nil {
		return err
	}
	unlock := s.runner.lock(c.ID)
	defer s.runner.Changed(c.ID)
	defer unlock()
	err = s.store.Monitors().DeleteDataRule(ctx, c.ID, index)
	if errors.Is(err, store.ErrNotFound) {
		return core.ErrNotFound
	}
	return err
}

// Overview returns every channel of the actor with its monitors and last
// arrival, in channel id order.
func (s *Service) Overview(ctx context.Context, a domain.Actor) ([]ChannelMonitors, error) {
	if a.UserID == 0 || a.Session != domain.SessionFull {
		return nil, core.ErrForbidden
	}
	chs, err := s.store.Channels().ListByUser(ctx, a.UserID)
	if err != nil {
		return nil, err
	}
	all, err := s.store.Monitors().ListByUser(ctx, a.UserID)
	if err != nil {
		return nil, err
	}
	byCh := map[int64]*ChannelMonitors{}
	out := make([]ChannelMonitors, len(chs))
	for i, c := range chs {
		st, err := s.store.Channels().State(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		out[i] = ChannelMonitors{Channel: c, LastPost: st.LastPost, Data: []domain.Monitor{}}
		byCh[c.ID] = &out[i]
	}
	for _, m := range all {
		cm := byCh[m.Channel]
		if cm == nil {
			continue
		}
		if m.Kind == domain.MonitorAlive {
			m := m
			cm.Alive = &m
		} else {
			cm.Data = append(cm.Data, m)
		}
	}
	return out, nil
}
