// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat_test

import (
	"context"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// TestCancelledRequestContext: the routes that change data complete even
// when the request context is already cancelled (a sender that half-closed
// after its body; net/http cancels the context on that EOF); a read stops
// and is aborted without an answer (the client is gone).
func TestCancelledRequestContext(t *testing.T) {
	st, err := sqlite.Open(t.Context(), sqlite.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now()
	u, err := st.Users().Create(t.Context(), store.UserCreate{ID: 70001, Email: "owner70001@example.invalid", UserKey: "0a1b2c3d4e5f607182", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Channels().Create(t.Context(), store.ChannelCreate{ID: 70001, UserID: u.ID, WriteKey: "a1b2c3d4e5f60718", ReadKey: "f0e1d2c3b4a59687", Now: now}); err != nil {
		t.Fatal(err)
	}
	h := &compat.Handlers{Device: core.NewDevice(st, core.StaticSettings{S: config.Defaults()}, nil)}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := h.Serve(ctx, &compat.Request{Method: "POST", Path: "/api/v2/channels/70001/data", Body: []byte(`{"writeKey":"a1b2c3d4e5f60718","d1":1}`), Received: now})
	if r.Status != 200 {
		t.Fatalf("POST with a cancelled context = %d %s", r.Status, r.Body)
	}
	r = h.Serve(ctx, &compat.Request{Method: "GET", Path: "/api/v2/channels/70001/data", RawQuery: "readKey=f0e1d2c3b4a59687&n=1", Received: now})
	if !r.Abort {
		t.Fatalf("GET with a cancelled context = %d %s, want an abort", r.Status, r.Body)
	}
	r = h.Serve(context.Background(), &compat.Request{Method: "GET", Path: "/api/v2/channels/70001/data", RawQuery: "readKey=f0e1d2c3b4a59687&n=1", Received: now})
	if r.Status != 200 || r.Abort || len(r.Body) < 10 {
		t.Fatalf("GET = %d %s", r.Status, r.Body)
	}
	if n, _ := st.Points().Count(t.Context(), 70001); n != 1 {
		t.Fatalf("stored %d points", n)
	}
}
