// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestVersionAndConfig(t *testing.T) {
	ctx := t.Context()
	var out, errb bytes.Buffer
	if code := run(ctx, []string{"version"}, nil, &out, &errb); code != 0 || !strings.HasPrefix(out.String(), "tomoshibi ") {
		t.Fatalf("version: %d %q %q", code, out.String(), errb.String())
	}
	out.Reset()
	if code := run(ctx, []string{"config", "defaults"}, nil, &out, &errb); code != 0 || !strings.Contains(out.String(), "[compat]") {
		t.Fatalf("config defaults: %d", code)
	}
	if code := run(ctx, []string{"nope"}, nil, &out, &errb); code != 2 {
		t.Fatalf("unknown command: %d", code)
	}
}

func TestServeFlagErrors(t *testing.T) {
	for _, args := range [][]string{
		{"serve", "--read-timeout-s", "29"},
		{"serve", "--write-timeout-s", "9"},
		{"serve", "--max-connections", "0"},
		{"serve", "--listen", ""},
		{"serve", "extra"},
	} {
		var out, errb bytes.Buffer
		if code := run(t.Context(), append(args, "--data", t.TempDir()), nil, &out, &errb); code != 2 {
			t.Errorf("%v: exit %d, want 2 (%s)", args, code, errb.String())
		}
	}
}

// syncBuffer is a goroutine-safe log sink.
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

var listenRE = regexp.MustCompile(`msg="tomoshibi started".* listen=(\S+)`)

// TestServeListenersAndShutdown starts serve on two listeners, talks to
// both (UI and /api/v2 over HTTP/1.0) and stops it through the context, as
// SIGINT/SIGTERM do.
func TestServeListenersAndShutdown(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	_ = probe.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out, errb syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--listen", "127.0.0.1:0", "--listen", "127.0.0.1:0", "--data", t.TempDir()}, nil, &out, &errb)
	}()
	var addrs []string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if m := listenRE.FindStringSubmatch(errb.String()); m != nil {
			addrs = strings.Split(m[1], ",")
			break
		}
		select {
		case code := <-done:
			t.Fatalf("serve exited early with %d: %s", code, errb.String())
		default:
		}
	}
	if len(addrs) != 2 {
		t.Fatalf("listen addresses not logged: %s", errb.String())
	}
	for _, addr := range addrs {
		resp, err := http.Get("http://" + addr + "/healthz")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != 200 || string(body) != "ok\n" {
			t.Errorf("%s /healthz: %d %q", addr, resp.StatusCode, body)
		}
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = io.WriteString(c, "GET /api/v2/channels/70001/data?n=1 HTTP/1.0\r\n\r\n")
		raw, _ := io.ReadAll(c)
		_ = c.Close()
		if !bytes.HasPrefix(raw, []byte("HTTP/1.1 ")) || !bytes.Contains(raw, []byte("Content-Length: ")) {
			t.Errorf("%s HTTP/1.0 /api/v2: %q", addr, raw)
		}
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("serve exit %d: %s", code, errb.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop after the context ended")
	}
	if !strings.Contains(errb.String(), "tomoshibi stopped") {
		t.Errorf("no stop message: %s", errb.String())
	}
}

func TestOpenListenersFallback(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	defer func() { _ = busy.Close() }()
	var errb bytes.Buffer
	lns, err := openListeners(nil, []string{busy.Addr().String()}, "127.0.0.1:0", &errb)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lns[0].Close() }()
	if len(lns) != 1 || lns[0].Addr().String() == busy.Addr().String() {
		t.Fatalf("fallback not used: %v", lns[0].Addr())
	}
	if !strings.Contains(errb.String(), "*** Cannot listen on "+busy.Addr().String()) || !strings.Contains(errb.String(), "ポート") {
		t.Errorf("no loud warning: %q", errb.String())
	}
	// An explicit address is never replaced.
	errb.Reset()
	if _, err := openListeners([]string{busy.Addr().String()}, []string{":80"}, "127.0.0.1:0", &errb); err == nil {
		t.Fatal("explicit busy address: no error")
	}
	// Several explicit addresses: all bound.
	lns2, err := openListeners([]string{"127.0.0.1:0", "127.0.0.1:0"}, nil, "", &errb)
	if err != nil || len(lns2) != 2 {
		t.Fatalf("two listeners: %v %v", lns2, err)
	}
	for _, ln := range lns2 {
		_ = ln.Close()
	}
}
