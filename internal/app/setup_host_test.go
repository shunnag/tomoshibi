// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestSetupHostRule: the first-run setup is completed only at a Host that
// is an IP address literal, localhost or the host of server.public_url.
// A page on a DNS-rebinding domain is same-origin with an instance that
// has no public_url, so the origin rule alone cannot refuse it.
func TestSetupHostRule(t *testing.T) {
	for _, tc := range []struct {
		name, publicURL, host, origin string
		want                          int
	}{
		{"rebinding domain", "", "attacker.example", "http://attacker.example", http.StatusForbidden},
		{"rebinding domain, no Origin", "", "attacker.example", "", http.StatusForbidden},
		{"other name than public_url", "http://tomoshibi.example.invalid", "attacker.example", "", http.StatusForbidden},
		{"IPv4 literal", "", "192.0.2.10:8080", "http://192.0.2.10:8080", http.StatusCreated},
		{"IPv6 literal", "", "[2001:db8::1]", "http://[2001:db8::1]", http.StatusCreated},
		{"localhost", "", "localhost:8080", "http://localhost:8080", http.StatusCreated},
		{"public_url host", "http://tomoshibi.example.invalid", "tomoshibi.example.invalid", "http://tomoshibi.example.invalid", http.StatusCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := New(t.Context(), Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
				PasswordParams: cheap, PublicURL: tc.publicURL})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = a.Close() })
			code, _, err := a.SetupCode(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			body, _ := json.Marshal(map[string]string{"code": code, "email": "owner@example.invalid", "password": "correct horse battery"})
			req := httptest.NewRequest("POST", "/api/t1/setup", strings.NewReader(string(body)))
			req.Host = tc.host
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Tomoshibi-Request", "1")
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			a.Handler().ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("setup at Host %q: %d, want %d: %s", tc.host, rec.Code, tc.want, rec.Body)
			}
			if tc.want == http.StatusForbidden && !strings.Contains(rec.Body.String(), "setup_host") {
				t.Fatalf("refusal without the setup_host code: %s", rec.Body)
			}
		})
	}
}
