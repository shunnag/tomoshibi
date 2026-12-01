// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"io"
	"net"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/store"
)

// serveTCP runs a on a loopback listener and returns its address.
func serveTCP(t *testing.T, a *App) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	go func() { _ = a.Serve(ln) }()
	return ln.Addr().String()
}

// rawExchange sends req on a new connection and returns what arrives until
// the server closes it.
func rawExchange(t *testing.T, addr, req string) string {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Error(err)
		return ""
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(60 * time.Second))
	if _, err := io.WriteString(c, req); err != nil {
		t.Error(err)
		return ""
	}
	raw, _ := io.ReadAll(c)
	return string(raw)
}

func setSetting(t *testing.T, a *App, key string, v any) {
	t.Helper()
	n, err := config.Normalize(key, v)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Store.Settings().Set(t.Context(), key, strconv.FormatInt(n.(int64), 10), 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := a.ReloadSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// seedChannel creates user 70001 and its channel 70001 with the test keys.
func seedChannel(t *testing.T, a *App) {
	t.Helper()
	u, err := a.Store.Users().Create(t.Context(), store.UserCreate{ID: 70001, Email: "owner70001@example.invalid", UserKey: testUserKey, Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Store.Channels().Create(t.Context(), store.ChannelCreate{ID: 70001, UserID: u.ID, WriteKey: testWriteKey, ReadKey: testReadKey, Now: testNow}); err != nil {
		t.Fatal(err)
	}
}

// peakHeap samples the heap until stop is closed and returns the largest
// HeapAlloc seen.
func peakHeap(stop <-chan struct{}) <-chan uint64 {
	out := make(chan uint64, 1)
	go func() {
		var peak uint64
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			peak = max(peak, m.HeapAlloc)
			select {
			case <-stop:
				out <- peak
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	}()
	return out
}

// TestIngestMemoryBounded is the acceptance test of the pre-authentication
// amplification finding: 16 concurrent 2 MiB bulk bodies to a channel that
// does not exist keep the heap growth under 200 MiB. Three shapes:
// 699,000 empty points under the default point limit (413 before any
// point is built), the same with the limit raised to 1,000,000 (404: the
// points are never built because the channel is checked first), and
// 9,000 points carrying long strings (404).
func TestIngestMemoryBounded(t *testing.T) {
	a := newApp(t, Options{})
	addr := serveTCP(t, a)
	const maxBody = 2 << 20
	prefix := `{"writeKey":"a1b2c3d4e5f60718","data":[`
	empty := prefix + strings.Repeat("{},", (maxBody-len(prefix)-4)/3) + "{}]}"
	long := prefix + strings.Repeat(`{"d1":"`+strings.Repeat("7", 200)+`","cmnt":"x"},`, 9000) + "{}]}"
	if len(empty) > maxBody || len(long) > maxBody {
		t.Fatalf("bodies of %d and %d bytes exceed the limit", len(empty), len(long))
	}
	for _, tc := range []struct {
		name      string
		maxPoints int64
		body      string
		status    string
	}{
		{"empty points, default limit", 10_000, empty, "HTTP/1.1 413 "},
		{"empty points, limit raised", 1_000_000, empty, "HTTP/1.1 404 "},
		{"long points", 10_000, long, "HTTP/1.1 404 "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setSetting(t, a, config.KeyIngestMaxPointsPerRequest, tc.maxPoints)
			req := "POST /api/v2/channels/99999/dataarray HTTP/1.1\r\nHost: a\r\nContent-Type: application/json\r\nContent-Length: " +
				strconv.Itoa(len(tc.body)) + "\r\n\r\n" + tc.body
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			base := m.HeapAlloc
			stop := make(chan struct{})
			peak := peakHeap(stop)
			var wg sync.WaitGroup
			for range 16 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if raw := rawExchange(t, addr, req); !strings.HasPrefix(raw, tc.status) {
						t.Errorf("got %.60q, want %q", raw, tc.status)
					}
				}()
			}
			wg.Wait()
			close(stop)
			growth := int64(<-peak) - int64(base)
			t.Logf("heap growth %d MiB", growth>>20)
			if growth > 200<<20 {
				t.Fatalf("heap grew by %d MiB for 16 bodies of 2 MiB", growth>>20)
			}
		})
	}
}
