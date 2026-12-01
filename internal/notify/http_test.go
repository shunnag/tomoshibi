// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestURLPolicy(t *testing.T) {
	for _, tc := range []struct {
		url           string
		http, allowed bool
	}{
		{"https://hooks.example.invalid/path?key=x", false, true},
		{"http://hooks.example.invalid/path", false, false}, {"http://hooks.example.invalid/path", true, true},
		{"https://8.8.8.8:443", false, true}, {"https://[2606:4700:4700::1111]/", false, true},
		{"ftp://example.invalid", true, false}, {"//example.invalid/x", false, false},
		{"https://user:secret@example.invalid", false, false}, {"https://@example.invalid", true, false},
		{"https://127.0.0.1", true, false}, {"http://10.1.2.3", true, false}, {"https://192.168.4.5", false, false},
		{"https://172.16.255.255", false, false}, {"https://169.254.169.254/latest", true, false},
		{"https://168.63.129.16", false, false}, {"https://100.100.100.200", false, false},
		{"https://[::1]", true, false}, {"https://[::ffff:127.0.0.1]", false, false}, {"https://[fd00::1]", false, false},
		{"https://[fe80::2%25en0]", false, false}, {"https://metadata.google.internal.", false, false},
		{"http://x.localhost.", true, false}, {"https://127.1", false, false}, {"https://0x7f000001", false, false},
		{"https://2130706433", false, false}, {"https://0177.0.0.1", false, false}, {"https://0.0.0.0", false, false},
		{"https://[hostname]", false, false}, {"https://example.invalid:65536", false, false},
		{"https://example.invalid/%zz", false, false}, {"https://example.invalid/#part", false, false},
	} {
		_, err := (URLPolicy{AllowHTTP: tc.http}).Parse(tc.url)
		if (err == nil) != tc.allowed {
			t.Errorf("Parse(%q, allowHTTP=%v): %v", tc.url, tc.http, err)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type countingBody struct {
	read   int
	closed bool
}

func (b *countingBody) Read(buf []byte) (int, error) { b.read += len(buf); return len(buf), nil }
func (b *countingBody) Close() error                 { b.closed = true; return nil }

func TestSend(t *testing.T) {
	body := new(countingBody)
	calls := 0
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		deadline, ok := req.Context().Deadline()
		if !ok || time.Until(deadline) > 10*time.Second {
			t.Fatal("missing delivery deadline")
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://other.invalid"}}, Body: body}, nil
	})
	req, err := JSONRequest(context.Background(), URLPolicy{}, "https://example.invalid/hook", map[string]int{"x": 1})
	if err != nil {
		t.Fatal(err)
	}
	status, err := Send(rt, URLPolicy{}, req)
	if status != 302 || err != nil || calls != 1 || !body.closed || body.read != 64<<10 {
		t.Fatalf("status=%d err=%v calls=%d body=%+v", status, err, calls, body)
	}
	bad, err := http.NewRequest("POST", "http://127.0.0.1/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Send(rt, URLPolicy{AllowHTTP: true}, bad); !errors.Is(err, ErrInvalidTarget) || calls != 1 {
		t.Fatalf("invalid dispatch: %v, %d calls", err, calls)
	}
	failure := roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("secret endpoint") })
	if _, err := Send(failure, URLPolicy{}, req); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("unsafe error %v", err)
	}
	if _, err := Send(nil, URLPolicy{}, req); !errors.Is(err, ErrInvalidTarget) {
		t.Error("missing transport", err)
	}
}

func TestGenericRequest(t *testing.T) {
	req, err := JSONRequest(context.Background(), URLPolicy{}, "https://example.invalid/hook", map[string]bool{"ok": true})
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(req.Body)
	if err != nil || string(b) != `{"ok":true}` || req.Method != "POST" || req.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("%s %v %v", b, req, err)
	}
}
