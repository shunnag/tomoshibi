// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package monitor

import (
	"cmp"
	"math"
	"math/big"
	"slices"
	"time"

	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/notify"
)

// CheckInterval is the cadence at which the scheduler calls Tick.
const CheckInterval = 30 * time.Second

// Engine evaluates one stored monitor at a time. The caller serializes changes
// for that monitor and persists the returned latch and event together.
type Engine struct {
	Clock     core.Clock
	Locale    string
	Location  *time.Location // instance time zone, UTC when nil
	PublicURL string         // instance base URL, optional
}

// Switch resets the latch and starts the never-received interval at switch-on.
func (e Engine) Switch(m domain.Monitor, active bool) domain.Monitor {
	now := e.Clock.Now()
	m.Active, m.Notified, m.Updated = active, false, now
	m.ArmedAt = nil
	if active {
		m.ArmedAt = &now
	}
	return m
}

// Edit applies the editable rule and target while preserving identity and switch.
func (e Engine) Edit(m, config domain.Monitor) domain.Monitor {
	m.Rule, m.AliveMinutes, m.NotifyID = config.Rule, config.AliveMinutes, config.NotifyID
	return e.Switch(m, m.Active)
}

// Tick checks an alive monitor against ChannelState.LastPost (arrival, epoch ms).
func (e Engine) Tick(m domain.Monitor, ch domain.Channel, lastPost int64) (domain.Monitor, *notify.Event) {
	if m.Kind != domain.MonitorAlive || !m.Active || m.Channel != ch.ID || m.AliveMinutes < 1 || m.AliveMinutes > 10080 {
		return m, nil
	}
	now := e.Clock.Now()
	var base time.Time
	switch {
	case lastPost != 0:
		base = time.UnixMilli(lastPost)
		// Also recognize a reception recorded while the checker was stopped.
		if m.Notified && base.After(m.Updated) {
			m.Notified, m.Updated = false, now
		}
	case m.ArmedAt != nil:
		base = *m.ArmedAt
	default:
		// Recover an active monitor saved without an arm time.
		base = m.Updated
		if base.IsZero() {
			base = now
		}
		m.ArmedAt = &base
	}
	if now.Before(base.Add(time.Duration(m.AliveMinutes)*time.Minute)) || m.Notified || m.NotifyID == 0 {
		return m, nil
	}
	m.Notified, m.Updated = true, now
	return m, e.message(m, ch, now, 0)
}

// OnIngest is called once per accepted ingest that stored points. Imports and
// rejected or empty ingests do not call it. History is the channel's stored
// points, including the accepted batch. A filtered store query can supply just
// the newest N visible points carrying the field.
func (e Engine) OnIngest(m domain.Monitor, ch domain.Channel, history []domain.Point) (domain.Monitor, *notify.Event) {
	if !m.Active || m.Channel != ch.ID {
		return m, nil
	}
	if m.Kind == domain.MonitorAlive {
		if m.Notified {
			m.Notified, m.Updated = false, e.Clock.Now()
		}
		return m, nil
	}
	if m.Kind != domain.MonitorData || m.NotifyID == 0 {
		return m, nil
	}
	value, ok := Aggregate(m.Rule, history)
	if !ok {
		return m, nil // No observation to change the latch.
	}
	holds := matches(m.Rule, value)
	if m.Notified == holds {
		return m, nil
	}
	m.Notified, m.Updated = holds, e.Clock.Now()
	if !holds {
		return m, nil
	}
	return m, e.message(m, ch, m.Updated, value)
}

// Aggregate selects the newest N visible values for the rule's field. Points
// belong to one channel and may arrive in any order. Input is never reordered.
func Aggregate(r domain.DataRule, points []domain.Point) (float64, bool) {
	if ValidateRule(r) != nil {
		return 0, false
	}
	field := int(r.Field[1] - '1')
	newest := make([]*domain.Point, 0, r.Num)
	for i := range points {
		p := &points[i]
		v, ok := p.Value(field)
		if !ok || p.Hide == domain.HideTrue || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		pos, _ := slices.BinarySearchFunc(newest, p, func(a, b *domain.Point) int {
			if a.Created != b.Created {
				return cmp.Compare(b.Created, a.Created)
			}
			return cmp.Compare(b.Seq, a.Seq)
		})
		if pos == r.Num {
			continue
		}
		if len(newest) < r.Num {
			newest = append(newest, nil)
		}
		copy(newest[pos+1:], newest[pos:])
		newest[pos] = p
	}
	if len(newest) == 0 {
		return 0, false
	}
	value := newest[0].D[field]
	for _, p := range newest[1:] {
		v := p.D[field]
		switch r.Calc {
		case "min":
			value = min(value, v)
		case "max":
			value = max(value, v)
		default:
			value += v
		}
	}
	if math.IsInf(value, 0) {
		// A partial sum can overflow even when the final sum or mean fits.
		var sum, term big.Rat
		for _, p := range newest {
			sum.Add(&sum, term.SetFloat64(p.D[field]))
		}
		if r.Calc == "avg" {
			sum.Quo(&sum, term.SetInt64(int64(len(newest))))
		}
		value, _ = sum.Float64()
	} else if r.Calc == "avg" {
		value /= float64(len(newest))
	}
	return value, true
}

func matches(r domain.DataRule, x float64) bool {
	switch r.Eval {
	case "lt":
		return x < r.Val1
	case "gt":
		return x > r.Val1
	case "le":
		return x <= r.Val1
	case "ge":
		return x >= r.Val1
	case "eq":
		return x == r.Val1
	case "ne":
		return x != r.Val1
	case "in":
		return r.Val1 < x && x < r.Val2
	case "out":
		return x < r.Val1 || x > r.Val2
	}
	return false
}
