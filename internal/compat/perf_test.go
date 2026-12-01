// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// TestPerfHandlers measures the device path end to end without the
// network: parse, core, store and encode. Run with
//
//	TOMOSHIBI_PERF=1 go test -run TestPerfHandlers -v ./internal/compat
func TestPerfHandlers(t *testing.T) {
	if os.Getenv("TOMOSHIBI_PERF") != "1" {
		t.Skip("set TOMOSHIBI_PERF=1 to run the performance check")
	}
	ctx := context.Background()
	st, err := sqlite.Open(ctx, sqlite.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	now := time.Now()
	u, err := st.Users().Create(ctx, store.UserCreate{ID: 70001, Email: "perf@example.invalid", UserKey: "0a1b2c3d4e5f607182", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{70001, 70002} {
		if _, _, err := st.Channels().Create(ctx, store.ChannelCreate{ID: id, UserID: u.ID, WriteKey: "a1b2c3d4e5f60718", ReadKey: "f0e1d2c3b4a59687", Now: now}); err != nil {
			t.Fatal(err)
		}
	}
	const total, chunk = 1_000_000, 10_000
	start := now.Add(-2 * total * time.Second).UnixMilli()
	for done := 0; done < total; done += chunk {
		pts := make([]domain.Point, chunk)
		for i := range pts {
			n := done + i
			pts[i].Created = start + int64(n)*1000
			pts[i].SetValue(0, float64(n%1000)/10)
			pts[i].SetValue(1, float64(n%97))
		}
		if _, err := st.Points().Ingest(ctx, store.IngestBatch{Channel: 70001, Points: pts, Now: now.UnixMilli(), Day: "2026-11-30"}); err != nil {
			t.Fatal(err)
		}
	}
	h := &compat.Handlers{Device: core.NewDevice(st, core.StaticSettings{S: config.Defaults()}, nil)}
	var best time.Duration
	for i := 0; i < 5; i++ {
		t0 := time.Now()
		r := h.Serve(ctx, &compat.Request{Method: "GET", Path: "/api/v2/channels/70001/data", RawQuery: "readKey=f0e1d2c3b4a59687&n=3000", Received: time.Now()})
		d := time.Since(t0)
		if r.Status != 200 || strings.Count(string(r.Body), "created") != 3000 {
			t.Fatalf("read: %d, %d bytes", r.Status, len(r.Body))
		}
		if i == 0 || d < best {
			best = d
		}
		t.Logf("GET n=3000 of %d rows (%d bytes), run %d: %v", total, len(r.Body), i+1, d.Round(time.Microsecond))
	}
	if best > 200*time.Millisecond {
		t.Errorf("GET n=3000 took %v, budget 200 ms", best)
	}
	var b strings.Builder
	b.WriteString(`{"writeKey":"a1b2c3d4e5f60718","data":[`)
	for i := 0; i < 3000; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"created":"2026-11-30T03:00:00.000Z","d1":"-1.2345678901234567e+300","d2":"-1.2345678901234567e+300","d3":"-1.2345678901234567e+300","d4":"-1.2345678901234567e+300","d5":"-1.2345678901234567e+300","d6":"-1.2345678901234567e+300","d7":"-1.2345678901234567e+300","d8":"-1.2345678901234567e+300","lat":"-89.12345678901234","lng":"-179.1234567890123","cmnt":"%064d"}`, i)
	}
	b.WriteString("]}")
	body := []byte(b.String())
	t1 := time.Now()
	r := h.Serve(ctx, &compat.Request{Method: "POST", Path: "/api/v2/channels/70002/dataarray", Body: body, Received: time.Now()})
	d := time.Since(t1)
	if r.Status != 200 {
		t.Fatalf("ingest: %d %s", r.Status, r.Body)
	}
	if n, _ := st.Points().Count(ctx, 70002); n != 3000 {
		t.Fatalf("stored %d", n)
	}
	t.Logf("POST /dataarray with 3000 maximal points (%d bytes): %v", len(body), d.Round(time.Microsecond))
	if d > time.Second {
		t.Errorf("ingest took %v, budget 1 s", d)
	}
}
