// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/compat-tests/runner/vector"
	"github.com/shunnag/tomoshibi/internal/store"
)

// TestDeviceHalfClose: a sender that half-closes its connection right after
// the body (fire and forget) still gets its point stored and answered.
// net/http cancels the request context when it reads EOF behind a
// complete request; the device path must not depend on that context.
func TestDeviceHalfClose(t *testing.T) {
	a, err := New(t.Context(), Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	now := time.Now()
	u, err := a.Store.Users().Create(t.Context(), store.UserCreate{ID: 70001, Email: "owner70001@example.invalid", UserKey: "0a1b2c3d4e5f607182", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Store.Channels().Create(t.Context(), store.ChannelCreate{ID: 70001, UserID: u.ID, WriteKey: "a1b2c3d4e5f60718", ReadKey: "f0e1d2c3b4a59687", Now: now}); err != nil {
		t.Fatal(err)
	}
	const rounds = 20
	for i := 0; i < rounds; i++ {
		client, server := vector.Pipe()
		a.ServeConn(server)
		body := fmt.Sprintf(`{"writeKey":"a1b2c3d4e5f60718","d1":%d}`, i)
		req := fmt.Sprintf("POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: ambidata.io\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
		if _, err := io.WriteString(client, req); err != nil {
			t.Fatal(err)
		}
		_ = client.(interface{ CloseWrite() error }).CloseWrite()
		_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
		resp, err := http.ReadResponse(bufio.NewReader(client), nil)
		if err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		got, _ := io.ReadAll(resp.Body)
		_ = client.Close()
		if resp.StatusCode != 200 || strings.TrimSpace(string(got)) != "OK" {
			t.Fatalf("round %d: %d %q", i, resp.StatusCode, got)
		}
	}
	if n, err := a.Store.Points().Count(t.Context(), 70001); err != nil || n != rounds {
		t.Fatalf("stored %d points, want %d (%v)", n, rounds, err)
	}
}
