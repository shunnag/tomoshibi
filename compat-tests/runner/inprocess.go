// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"sort"
	"time"

	"github.com/shunnag/tomoshibi/compat-tests/runner/vector"
	"github.com/shunnag/tomoshibi/internal/app"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/tlsx"
)

// inProcess runs the real server stack on a temporary data directory and
// connects through vector.Pipe; with useTLS, through TLS over the pipe.
type inProcess struct {
	useTLS bool
	dir    string
	clock  *core.FakeClock
	app    *app.App
	tls    *tlsx.Server
}

func newInProcess(useTLS bool) *inProcess { return &inProcess{useTLS: useTLS} }

func (t *inProcess) Prepare(ctx context.Context, g *vector.Given) error {
	dir, err := os.MkdirTemp("", "tomoshibi-vector-")
	if err != nil {
		return err
	}
	t.dir = dir
	if t.clock, err = givenClock(g); err != nil {
		return err
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	if t.useTLS {
		// The TLS listener of the self-signed mode, as "tomoshibi serve
		// --tls-mode selfsigned" builds it.
		t.tls, err = tlsx.New(tlsx.Config{Mode: tlsx.ModeSelfSigned, DataDir: dir, Domains: []string{"localhost"},
			RedirectUI: true, Log: quiet})
		if err != nil {
			return err
		}
	}
	if t.app, err = app.New(ctx, app.Options{DataDir: dir, Clock: t.clock, Logger: quiet, TLS: t.tls}); err != nil {
		return err
	}
	if g == nil {
		return nil
	}
	if err := loadGiven(ctx, t.app, t.clock, g); err != nil {
		return fmt.Errorf("fixtures: %w", err)
	}
	return nil
}

func (t *inProcess) Dial(ctx context.Context) (net.Conn, error) {
	client, server := vector.Pipe()
	if t.tls == nil {
		t.app.ServeConn(server)
		return client, nil
	}
	t.app.ServeConn(t.tls.Conn(server))
	return tls.Client(client, insecureTLS("localhost")), nil
}

// givenClock returns a fake clock at g.Clock, or at the current time when
// g has no clock.
func givenClock(g *vector.Given) (*core.FakeClock, error) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	if g != nil && g.Clock != "" {
		var err error
		if now, err = time.Parse(time.RFC3339Nano, g.Clock); err != nil {
			return nil, fmt.Errorf("given.clock: %w", err)
		}
	}
	return core.NewFakeClock(now), nil
}

// seedVector writes the pre-state g into the data directory dir through
// the real server stack, as Prepare loads it, for a server that is started
// on dir afterwards (-seed). The fake clock stands at g.Clock while the
// state is written.
func seedVector(ctx context.Context, dir string, g *vector.Given) error {
	clock, err := givenClock(g)
	if err != nil {
		return err
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := app.New(ctx, app.Options{DataDir: dir, Clock: clock, Logger: quiet})
	if err != nil {
		return err
	}
	if g != nil {
		if err := loadGiven(ctx, a, clock, g); err != nil {
			_ = a.Close()
			return fmt.Errorf("fixtures: %w", err)
		}
	}
	return a.Close()
}

// insecureTLS is the client configuration of -tls: the vectors test the
// bytes inside TLS, not the certificate, so it is not verified.
func insecureTLS(serverName string) *tls.Config {
	return &tls.Config{ServerName: serverName, InsecureSkipVerify: true, NextProtos: []string{"http/1.1"}} //nolint:gosec // test runner only
}

func (t *inProcess) Advance(d time.Duration) error {
	t.clock.Advance(d)
	return nil
}

func (t *inProcess) Finish() error {
	var err error
	if t.app != nil {
		err = t.app.Close()
	}
	if t.dir != "" {
		_ = os.RemoveAll(t.dir)
	}
	return err
}

// loadGiven establishes a vector's pre-state through the store, exactly as
// documented in docs/dev/vectors.md.
func loadGiven(ctx context.Context, a *app.App, clock *core.FakeClock, g *vector.Given) error {
	s := a.Store
	now := clock.Now()
	keys := make([]string, 0, len(g.Settings))
	for k := range g.Settings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v, err := config.Normalize(k, g.Settings[k])
		if err != nil {
			return err
		}
		b, _ := json.Marshal(v)
		if err := s.Settings().Set(ctx, k, string(b), 0, now); err != nil {
			return err
		}
	}
	if err := a.ReloadSettings(ctx); err != nil {
		return err
	}
	for _, u := range g.Users {
		if _, err := s.Users().Create(ctx, store.UserCreate{ID: u.ID, Email: u.Email, UserKey: u.UserKey,
			Role: domain.Role(u.Role), Now: now}); err != nil {
			return fmt.Errorf("user %d: %w", u.ID, err)
		}
	}
	for _, c := range g.Channels {
		fields := domain.DefaultFields()
		for name, f := range c.Fields {
			var i int
			if _, err := fmt.Sscanf(name, "d%d", &i); err != nil || i < 1 || i > 8 {
				return fmt.Errorf("channel %d: bad field %q", c.Ch, name)
			}
			fields[i-1] = domain.Field{Name: f.Name, Color: f.Color}
		}
		_, _, err := s.Channels().Create(ctx, store.ChannelCreate{
			ID: c.Ch, UserID: c.User, WriteKey: c.WriteKey, ReadKey: c.ReadKey, Name: c.Name, Desc: c.Desc,
			Fields: &fields, Public: c.Public, CreatedZone: domain.CreatedZone(c.CreatedZone), DevKeys: c.DevKeys,
			DefaultBoard: &store.BoardCreate{FirstTime: true, AutoUntouched: true, Now: now}, Now: now,
		})
		if err != nil {
			return fmt.Errorf("channel %d: %w", c.Ch, err)
		}
		if c.MinIntervalMs != nil || c.DailyCap != nil {
			if _, err := s.Channels().Update(ctx, c.Ch, store.ChannelPatch{MinIntervalMs: c.MinIntervalMs, DailyCap: c.DailyCap, Now: now}); err != nil {
				return fmt.Errorf("channel %d limits: %w", c.Ch, err)
			}
		}
	}
	loc, err := time.LoadLocation(a.Settings().String(config.KeyInstanceTimezone))
	if err != nil {
		return err
	}
	for _, p := range g.Points {
		if err := insertPoint(ctx, s, loc, now, p); err != nil {
			return err
		}
	}
	for _, gen := range g.PointsGen {
		start, err := time.Parse(time.RFC3339Nano, gen.Start)
		if err != nil {
			return fmt.Errorf("points_gen.start: %w", err)
		}
		pts := make([]domain.Point, gen.Count)
		for i := range pts {
			pts[i].Created = start.UnixMilli() + int64(i)*gen.StepMs
			for _, f := range gen.Fields {
				var n int
				if _, err := fmt.Sscanf(f, "d%d", &n); err != nil || n < 1 || n > 8 {
					return fmt.Errorf("points_gen: bad field %q", f)
				}
				pts[i].SetValue(n-1, float64(i))
			}
		}
		if _, err := s.Points().Ingest(ctx, store.IngestBatch{Channel: gen.Ch, Points: pts, Now: now.UnixMilli(),
			Day: now.In(loc).Format("2006-01-02")}); err != nil {
			return fmt.Errorf("points_gen: %w", err)
		}
	}
	return nil
}

func insertPoint(ctx context.Context, s store.Store, loc *time.Location, now time.Time, p vector.Point) error {
	created, err := time.Parse(time.RFC3339Nano, p.Created)
	if err != nil {
		return fmt.Errorf("point created: %w", err)
	}
	rcv := now
	if p.Rcv != "" {
		if rcv, err = time.Parse(time.RFC3339Nano, p.Rcv); err != nil {
			return fmt.Errorf("point rcv: %w", err)
		}
	}
	var dp domain.Point
	dp.Created = created.UnixMilli()
	for name, v := range p.D {
		var n int
		if _, err := fmt.Sscanf(name, "d%d", &n); err != nil || n < 1 || n > 8 {
			return fmt.Errorf("point: unknown member %q", name)
		}
		dp.SetValue(n-1, v)
	}
	if len(p.Loc) == 2 {
		dp.HasLoc, dp.Lng, dp.Lat = true, p.Loc[0], p.Loc[1]
	}
	if p.Cmnt != nil {
		dp.Cmnt = *p.Cmnt
	}
	if _, err := s.Points().Ingest(ctx, store.IngestBatch{Channel: p.Ch, Points: []domain.Point{dp},
		Now: rcv.UnixMilli(), Day: rcv.In(loc).Format("2006-01-02")}); err != nil {
		return fmt.Errorf("point: %w", err)
	}
	if p.Hide != nil {
		rows, err := s.Points().Query(ctx, store.PointQuery{Channel: p.Ch, From: dp.Created, To: dp.Created, Limit: 1})
		if err != nil || len(rows) == 0 {
			return errors.Join(errors.New("point hide: inserted row not found"), err)
		}
		if _, err := s.Points().AnnotateRow(ctx, p.Ch, rows[0].Created, rows[0].Seq, store.Annotation{Hide: p.Hide}); err != nil {
			return fmt.Errorf("point hide: %w", err)
		}
	}
	return nil
}

// tcpTarget talks to a running server; it cannot load pre-state. With
// seeded, the server was started on a data directory that -seed wrote for
// the vector, so its pre-state is in place.
type tcpTarget struct {
	addr   string
	tls    bool
	seeded bool
}

func (t tcpTarget) Prepare(ctx context.Context, g *vector.Given) error {
	if g.NeedsState() && !t.seeded {
		return fmt.Errorf("%w (use -transport-only, -seed and -seeded, or the in-process mode)", vector.ErrFixturesUnsupported)
	}
	return nil
}

func (t tcpTarget) Dial(ctx context.Context) (net.Conn, error) {
	if t.tls {
		host, _, err := net.SplitHostPort(t.addr)
		if err != nil {
			return nil, err
		}
		d := tls.Dialer{Config: insecureTLS(host)}
		return d.DialContext(ctx, "tcp", t.addr)
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", t.addr)
}

// Advance cannot move the clock of a running server: transport-only runs
// ignore it, a seeded run fails the step.
func (t tcpTarget) Advance(d time.Duration) error {
	if t.seeded && d != 0 {
		return errors.New("the clock of a running server cannot be moved (-seeded)")
	}
	return nil
}

func (t tcpTarget) Finish() error { return nil }
