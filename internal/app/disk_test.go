// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// syncBuffer is a log sink for tests.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestDiskGuard: below storage.min_free_bytes an ingest with a valid key is
// answered 507 with the A1 body (reason phrase and LF) and stores nothing;
// the checks before it (404, 403) and reads keep working; one warning is
// logged; with space back, ingest works again.
func TestDiskGuard(t *testing.T) {
	logs := &syncBuffer{}
	a := newCounterApp(t, t.TempDir(), 0)
	t.Cleanup(func() { _ = a.Close() })
	a.disk = newDiskGuard(a.disk.dir, 256<<20, slog.New(slog.NewTextHandler(logs, nil)))
	a.device.SetDiskGuard(a.disk.Low)
	free := uint64(1 << 20)
	var mu sync.Mutex
	a.disk.stat = func(string) (uint64, error) {
		mu.Lock()
		defer mu.Unlock()
		return free, nil
	}
	h := a.Handler()
	valid := `{"writeKey":"` + testWriteKey + `","d1":1}`
	send := func(ch, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v2/channels/"+ch+"/data", strings.NewReader(body)))
		return rec
	}
	for range 3 {
		if rec := send("70002", valid); rec.Code != 507 || rec.Body.String() != "Insufficient Storage\n" ||
			rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Fatalf("low disk: %d %q", rec.Code, rec.Body.String())
		}
	}
	if rec := send("99999", valid); rec.Code != 404 {
		t.Fatalf("unknown channel on a low disk: %d", rec.Code)
	}
	if rec := send("70002", `{"writeKey":"`+wrongKey+`","d1":1}`); rec.Code != 403 {
		t.Fatalf("wrong key on a low disk: %d", rec.Code)
	}
	if n, _ := a.Store.Points().Count(t.Context(), 70002); n != 0 {
		t.Fatalf("%d points stored on a low disk", n)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/channels/70002/data?readKey="+testReadKey, nil))
	if rec.Code != 200 {
		t.Fatalf("read on a low disk: %d %q", rec.Code, rec.Body.String())
	}
	if n := strings.Count(logs.String(), "storage.min_free_bytes"); n != 1 {
		t.Fatalf("%d warnings logged, want 1:\n%s", n, logs.String())
	}
	mu.Lock()
	free = 1 << 30
	mu.Unlock()
	a.disk.mu.Lock()
	a.disk.checked = a.disk.checked.Add(-diskCheckInterval) // next call measures again
	a.disk.mu.Unlock()
	if rec := send("70002", valid); rec.Code != 200 {
		t.Fatalf("after space came back: %d %q", rec.Code, rec.Body.String())
	}
}

// TestFreeBytes measures the volume of a temporary directory.
func TestFreeBytes(t *testing.T) {
	n, err := freeBytes(t.TempDir())
	if err != nil {
		t.Skipf("free space not measurable here: %v", err)
	}
	if n == 0 {
		t.Fatal("no free space reported")
	}
	if g := newDiskGuard(t.TempDir(), 0, slog.Default()); g.Low() {
		t.Fatal("a guard of 0 bytes reported low")
	}
}
