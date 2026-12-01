// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// fakeTransport answers every request without a socket and records the URL.
type fakeTransport struct {
	status int
	body   string
	err    error
	gotURL string
}

func (f *fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.gotURL = r.URL.String()
	if f.err != nil {
		return nil, f.err
	}
	return &http.Response{
		StatusCode: f.status,
		Header:     http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
		Body:       io.NopCloser(strings.NewReader(f.body)),
		Request:    r,
	}, nil
}

func TestRun(t *testing.T) {
	t.Setenv("TOMOSHIBI_HTTP_LISTEN", "") // the default port (listen_test.go covers the variable)
	tests := []struct {
		name    string
		args    []string
		ft      fakeTransport
		want    int
		wantURL string
	}{
		{"healthy", nil, fakeTransport{status: 200, body: "ok\n"}, 0, defaultURL},
		{"custom URL", []string{"http://127.0.0.1:9999/healthz"}, fakeTransport{status: 200, body: "ok\n"}, 0, "http://127.0.0.1:9999/healthz"},
		{"database down", nil, fakeTransport{status: 503, body: "database unavailable\n"}, 1, defaultURL},
		{"wrong body", nil, fakeTransport{status: 200, body: "<html></html>"}, 1, defaultURL},
		{"redirect", nil, fakeTransport{status: 302, body: ""}, 1, defaultURL},
		{"connection refused", nil, fakeTransport{err: errors.New("connection refused")}, 1, defaultURL},
		{"too many arguments", []string{"a", "b"}, fakeTransport{status: 200, body: "ok"}, 1, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ft := tc.ft
			var stderr bytes.Buffer
			got := run(tc.args, &http.Client{Transport: &ft}, &stderr)
			if got != tc.want {
				t.Errorf("run() = %d, want %d (stderr %q)", got, tc.want, stderr.String())
			}
			if ft.gotURL != tc.wantURL {
				t.Errorf("requested %q, want %q", ft.gotURL, tc.wantURL)
			}
			if got != 0 && stderr.Len() == 0 {
				t.Error("failure without a message on stderr")
			}
		})
	}
}

func TestNewClient(t *testing.T) {
	c := newClient()
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatal("the probe must not use a proxy from the environment")
	}
	if c.Timeout <= 0 || c.CheckRedirect == nil {
		t.Fatal("the probe needs a timeout and must not follow redirects")
	}
}
