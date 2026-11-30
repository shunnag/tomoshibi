// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// TestPerfIngestLatency measures single-point POSTs to /api/v2 through the
// whole application over TCP (wire layer, default charts, monitors, gallery
// score, disk guard): 20 requests a second for 60 s to a channel with an
// active data monitor and receive monitor, and to one without monitors,
// each twice in alternating order. Requests follow a fixed schedule (open
// loop); latency counts from the scheduled send time to the end of the
// reply, so a slow reply cannot hide the wait of the next one. Every
// request opens its own connection, as /api/v2 replies close it. It runs
// only with TOMOSHIBI_PERF=1 and should run without -race on an idle
// machine:
//
//	TOMOSHIBI_PERF=1 go test -run TestPerfIngestLatency -v -timeout 10m ./internal/app
//
// -short runs 5 s per round. It fails when a p99 exceeds 100 ms.
func TestPerfIngestLatency(t *testing.T) {
	if os.Getenv("TOMOSHIBI_PERF") != "1" {
		t.Skip("set TOMOSHIBI_PERF=1 to run the performance check")
	}
	const rate = 20 // requests per second
	duration := 60 * time.Second
	if testing.Short() {
		duration = 5 * time.Second
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := New(t.Context(), Options{DataDir: t.TempDir(), Logger: quiet, Version: "perf",
		ReadTimeout: 60 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 30 * time.Second,
		MaxConnections: 2048, MaxConnectionsPerIP: 64, MinFreeBytes: config.DefaultMinFreeBytes,
		PasswordParams: auth.Params{MemoryKiB: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = a.Serve(ln) }()
	base := "http://" + ln.Addr().String()

	// An owner with two channels; the first gets a data monitor (average
	// of the newest 10 d1 values, never true) and a receive monitor.
	ctx := context.Background()
	hash, err := a.native.auth.HashPassword(ctx, "a long password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.Users().Create(ctx, store.UserCreate{Email: "perf@example.invalid", Name: "perf", PasswordHash: hash,
		Role: domain.RoleMember, State: domain.UserActive, Locale: "en", Now: time.Now()}); err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	ui := &http.Client{Jar: jar}
	call := func(method, path string, body any, out any) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, base+path, rd)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Origin", base)
		req.Header.Set("X-Tomoshibi-Request", "1")
		resp, err := ui.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, raw)
		}
		if out != nil {
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatal(err)
			}
		}
	}
	call("POST", "/api/t1/session", map[string]any{"email": "perf@example.invalid", "password": "a long password"}, nil)
	channel := func(name string) (int64, string) {
		var c struct{ ID int64 }
		call("POST", "/api/t1/channels", map[string]any{"name": name}, &c)
		var keys struct{ WriteKey string }
		call("GET", fmt.Sprintf("/api/t1/channels/%d/keys", c.ID), nil, &keys)
		return c.ID, keys.WriteKey
	}
	monCh, monKey := channel("monitored")
	plainCh, plainKey := channel("plain")
	// Monitors are evaluated only when they have a notification target.
	// The name is never resolved: the measured rule never fires.
	var target struct{ ID int64 }
	call("POST", "/api/t1/notify-targets", map[string]any{"name": "perf", "service": "webhook",
		"param": "https://hooks.example.invalid/tomoshibi-perf"}, &target)
	rules := fmt.Sprintf("/api/t1/channels/%d/monitors/data", monCh)
	call("POST", rules, map[string]any{"field": "d1", "num": 10, "calc": "average", "eval": "gt", "val1": 1e9,
		"notify": target.ID, "active": true}, nil)
	call("PUT", fmt.Sprintf("/api/t1/channels/%d/monitors/alive", monCh), map[string]any{"minutes": 60,
		"notify": target.ID, "active": true}, nil)
	// A probe rule that is true at once shows that ingests evaluate the
	// monitors; it is removed before the measurement.
	call("POST", rules, map[string]any{"field": "d1", "num": 1, "calc": "average", "eval": "gt", "val1": -1,
		"notify": target.ID, "active": true}, nil)

	device := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, MaxConnsPerHost: 0}, Timeout: 30 * time.Second}
	post := func(ch int64, key string, i int) error {
		body := fmt.Sprintf(`{"writeKey":%q,"d1":%d,"d2":%d.5}`, key, i%100, i)
		resp, err := device.Post(fmt.Sprintf("%s/api/v2/channels/%d/data", base, ch), "application/json", strings.NewReader(body))
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("status %d", resp.StatusCode)
		}
		return nil
	}
	// Warm up both channels (default charts are made at the first data).
	for i := range 5 {
		if err := post(monCh, monKey, i); err != nil {
			t.Fatal(err)
		}
		if err := post(plainCh, plainKey, i); err != nil {
			t.Fatal(err)
		}
	}
	var state []struct{ Notified, Active bool }
	call("GET", rules, nil, &state)
	if len(state) != 2 || state[0].Notified || !state[1].Notified || !state[0].Active {
		t.Fatalf("monitors not evaluated at ingest: %+v", state)
	}
	call("DELETE", rules+"/1", nil, nil)
	call("GET", rules, nil, &state)
	if len(state) != 1 {
		t.Fatalf("probe rule not removed: %+v", state)
	}

	type result struct {
		name      string
		latencies []time.Duration
		errors    int
	}
	round := func(name string, ch int64, key string) result {
		n := int(duration.Seconds()) * rate
		gap := time.Second / rate
		lat := make([]time.Duration, n)
		errs := make([]error, n)
		var wg sync.WaitGroup
		start := time.Now().Add(50 * time.Millisecond)
		for i := range n {
			at := start.Add(time.Duration(i) * gap)
			time.Sleep(time.Until(at))
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = post(ch, key, i)
				lat[i] = time.Since(at)
			}()
		}
		wg.Wait()
		r := result{name: name, latencies: lat}
		for _, e := range errs {
			if e != nil {
				r.errors++
			}
		}
		return r
	}
	var results []result
	for _, order := range [][2]bool{{true, false}, {false, true}} {
		for _, monitored := range order {
			if monitored {
				results = append(results, round("with monitors", monCh, monKey))
			} else {
				results = append(results, round("without monitors", plainCh, plainKey))
			}
		}
	}
	pct := func(s []time.Duration, p float64) time.Duration {
		return s[min(len(s)-1, int(p*float64(len(s))))]
	}
	t.Logf("%d requests/s for %s per round, one connection each, GOMAXPROCS default", rate, duration)
	t.Logf("%-17s %6s %9s %9s %9s %9s %6s", "round", "n", "p50", "p90", "p99", "max", "errors")
	for _, r := range results {
		s := slices.Clone(r.latencies)
		slices.Sort(s)
		t.Logf("%-17s %6d %9s %9s %9s %9s %6d", r.name, len(s), pct(s, 0.50).Round(10*time.Microsecond),
			pct(s, 0.90).Round(10*time.Microsecond), pct(s, 0.99).Round(10*time.Microsecond),
			s[len(s)-1].Round(10*time.Microsecond), r.errors)
		if r.errors > 0 {
			t.Errorf("%s: %d failed requests", r.name, r.errors)
		}
		if p99 := pct(s, 0.99); p99 > 100*time.Millisecond {
			t.Errorf("%s: p99 %s exceeds 100 ms", r.name, p99)
		}
	}
}
