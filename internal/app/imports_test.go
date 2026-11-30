// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Data imports over the full stack (security review: CSV import resource
// exhaustion): one upload or commit at a time per member, abandoned
// previews and staged files purged at start and on a timer, and the
// batches of a deleted channel removed with it.

// importEnv is an app with a logged-in member and a channel of theirs.
type importEnv struct {
	t      *testing.T
	a      *App
	clock  *core.FakeClock
	srv    *httptest.Server
	member *http.Client
	ch     int64
}

var importTestParams = auth.Params{MemoryKiB: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

func newImportEnv(t *testing.T, dir string, clock *core.FakeClock) *importEnv {
	t.Helper()
	a, err := New(t.Context(), Options{DataDir: dir, Clock: clock, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Version: "test", PasswordParams: importTestParams})
	if err != nil {
		t.Fatal(err)
	}
	e := &importEnv{t: t, a: a, clock: clock}
	t.Cleanup(func() { _ = a.Close() })
	e.srv = httptest.NewServer(a.Handler())
	t.Cleanup(e.srv.Close)
	return e
}

// login creates (once) and logs in the member and creates a channel.
func (e *importEnv) login(create bool) {
	e.t.Helper()
	ctx := e.t.Context()
	const email, password = "importer@example.invalid", "a long test password"
	if create {
		hash, err := e.a.native.auth.HashPassword(ctx, password)
		if err != nil {
			e.t.Fatal(err)
		}
		if _, err := e.a.Store.Users().Create(ctx, store.UserCreate{Email: email, PasswordHash: hash, Role: domain.RoleMember, Now: e.clock.Now()}); err != nil {
			e.t.Fatal(err)
		}
	}
	jar, _ := cookiejar.New(nil)
	e.member = &http.Client{Jar: jar}
	if r := e.do("POST", "/api/t1/session", "application/json", strings.NewReader(fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))); r.status != 200 {
		e.t.Fatalf("login: %d %s", r.status, r.body)
	}
	if create {
		var ch struct{ ID int64 }
		r := e.do("POST", "/api/t1/channels", "application/json", strings.NewReader("{}"))
		if r.status != 201 {
			e.t.Fatalf("channel: %d %s", r.status, r.body)
		}
		_ = json.Unmarshal(r.body, &ch)
		e.ch = ch.ID
	}
}

type importReply struct {
	status int
	body   []byte
}

func (e *importEnv) do(method, path, ctype string, body io.Reader) importReply {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, body)
	if method != "GET" {
		req.Header.Set("X-Tomoshibi-Request", "1")
		req.Header.Set("Origin", e.srv.URL)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := e.member.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return importReply{resp.StatusCode, b}
}

// form is a multipart upload of data with the zone UTC.
func importForm(data string) (string, *bytes.Buffer) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("zone", "UTC")
	w, _ := mw.CreateFormFile("file", "data.csv")
	_, _ = io.WriteString(w, data)
	_ = mw.Close()
	return mw.FormDataContentType(), &buf
}

func importCSV(tag string) string {
	return "created,d1,cmnt\r\n2026-11-01T00:00:00.000Z,1," + tag + "\r\n2026-11-01T00:10:00.000Z,2,\r\n"
}

// upload sends a file and returns the preview's id.
func (e *importEnv) upload(tag string) int64 {
	e.t.Helper()
	ct, body := importForm(importCSV(tag))
	r := e.do("POST", fmt.Sprintf("/api/t1/channels/%d/imports", e.ch), ct, body)
	if r.status != 201 {
		e.t.Fatalf("upload %s: %d %s", tag, r.status, r.body)
	}
	var b struct{ ID int64 }
	_ = json.Unmarshal(r.body, &b)
	return b.ID
}

func (e *importEnv) importsDir() string { return filepath.Join(e.a.native.dataDir, ImportsDir) }

// TestImportOneAtATimePerMember: while an upload of a member is being
// received, another upload of the same member is answered 429; the first
// one then completes.
func TestImportOneAtATimePerMember(t *testing.T) {
	e := newImportEnv(t, t.TempDir(), core.NewFakeClock(time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC)))
	e.login(true)
	ct, body := importForm(importCSV("slow"))
	raw := body.Bytes()
	pr, pw := io.Pipe()
	done := make(chan importReply, 1)
	go func() { done <- e.do("POST", fmt.Sprintf("/api/t1/channels/%d/imports", e.ch), ct, pr) }()
	_, _ = pw.Write(raw[:len(raw)-40])
	// Wait until the first upload is being staged.
	deadline := time.Now().Add(5 * time.Second)
	for {
		m, _ := filepath.Glob(filepath.Join(e.importsDir(), ".upload-*"))
		if len(m) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first upload never reached the import directory")
		}
		time.Sleep(5 * time.Millisecond)
	}
	ct2, body2 := importForm(importCSV("second"))
	if r := e.do("POST", fmt.Sprintf("/api/t1/channels/%d/imports", e.ch), ct2, body2); r.status != 429 {
		t.Errorf("second upload while the first is received: %d %s", r.status, r.body)
	}
	_, _ = pw.Write(raw[len(raw)-40:])
	_ = pw.Close()
	if r := <-done; r.status != 201 {
		t.Fatalf("first upload: %d %s", r.status, r.body)
	}
	// Afterwards the member can upload again.
	e.upload("third")
}

// TestImportPurgeAtStart: at start the import directory loses staging
// leftovers and files of no preview, and previews older than a day are
// discarded with their files; younger ones stay.
func TestImportPurgeAtStart(t *testing.T) {
	dir := t.TempDir()
	clock := core.NewFakeClock(time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC))
	e := newImportEnv(t, dir, clock)
	e.login(true)
	old := e.upload("old")
	clock.Advance(23 * time.Hour)
	young := e.upload("young")
	for _, name := range []string{".upload-123456", "999999.upload", "999999.json"} {
		if err := os.WriteFile(filepath.Join(e.importsDir(), name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.srv.Close()
	if err := e.a.Close(); err != nil {
		t.Fatal(err)
	}
	clock.Advance(2 * time.Hour)
	e2 := newImportEnv(t, dir, clock)
	if _, err := e2.a.Store.Imports().Batch(t.Context(), old); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("preview of 25 h ago: %v", err)
	}
	if b, err := e2.a.Store.Imports().Batch(t.Context(), young); err != nil || b.State != domain.ImportPreview {
		t.Errorf("preview of 2 h ago: %+v %v", b, err)
	}
	var names []string
	entries, _ := os.ReadDir(e2.importsDir())
	for _, x := range entries {
		names = append(names, x.Name())
	}
	want := []string{fmt.Sprint(young) + ".json", fmt.Sprint(young) + ".upload"}
	if strings.Join(names, " ") != strings.Join(want, " ") {
		t.Errorf("import directory %v, want %v", names, want)
	}
}

// TestImportBatchesGoWithTheChannel: deleting a channel removes its import
// batches.
func TestImportBatchesGoWithTheChannel(t *testing.T) {
	e := newImportEnv(t, t.TempDir(), core.NewFakeClock(time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC)))
	e.login(true)
	id := e.upload("gone")
	if r := e.do("DELETE", fmt.Sprintf("/api/t1/channels/%d", e.ch), "", nil); r.status != 204 {
		t.Fatalf("delete channel: %d %s", r.status, r.body)
	}
	if _, err := e.a.Store.Imports().Batch(t.Context(), id); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("batch of the deleted channel: %v", err)
	}
}
