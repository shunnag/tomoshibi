// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"bytes"
	"net/http"
	"testing"
)

// TestRunFollowsListenEnv: without a URL argument the probe asks the port
// of the first address in TOMOSHIBI_HTTP_LISTEN (the image's variable), on
// the loopback address unless the address names a host.
func TestRunFollowsListenEnv(t *testing.T) {
	for _, tc := range []struct {
		env, want string
		status    int
	}{
		{"", defaultURL, 0},
		{":9090", "http://127.0.0.1:9090/healthz", 0},
		{"0.0.0.0:9091,:9092", "http://127.0.0.1:9091/healthz", 0},
		{"[::]:9093", "http://127.0.0.1:9093/healthz", 0},
		{"127.0.0.1:9094", "http://127.0.0.1:9094/healthz", 0},
		{"[::1]:9095", "http://[::1]:9095/healthz", 0},
		{" :9096 ", "http://127.0.0.1:9096/healthz", 0},
		{":http", "http://127.0.0.1:80/healthz", 0},
		{"9097", "", 1},
	} {
		t.Run(tc.env, func(t *testing.T) {
			t.Setenv("TOMOSHIBI_HTTP_LISTEN", tc.env)
			ft := fakeTransport{status: 200, body: "ok\n"}
			var stderr bytes.Buffer
			if got := run(nil, &http.Client{Transport: &ft}, &stderr); got != tc.status {
				t.Fatalf("run() = %d, want %d (stderr %q)", got, tc.status, stderr.String())
			}
			if ft.gotURL != tc.want {
				t.Errorf("requested %q, want %q", ft.gotURL, tc.want)
			}
		})
	}
	// An explicit URL wins over the variable.
	t.Setenv("TOMOSHIBI_HTTP_LISTEN", ":9090")
	ft := fakeTransport{status: 200, body: "ok\n"}
	if got := run([]string{"http://127.0.0.1:7000/healthz"}, &http.Client{Transport: &ft}, &bytes.Buffer{}); got != 0 || ft.gotURL != "http://127.0.0.1:7000/healthz" {
		t.Fatalf("explicit URL: %d %q", got, ft.gotURL)
	}
}
