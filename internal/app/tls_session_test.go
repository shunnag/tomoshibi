// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"crypto/tls"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestTLSSessionRules: on an instance with a TLS listener the session API
// is not served over plain HTTP (only /api/v2, ACME challenges and
// /healthz are exempt from the redirect), so no login sets a cookie
// without Secure; over HTTPS only the __Host- session cookie is read, so a
// cookie planted by a plain-HTTP response cannot log a browser in to
// someone else's account.
func TestTLSSessionRules(t *testing.T) {
	_, plain, secure := tlsTestApp(t)
	client := &http.Client{
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // self-signed test listener
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       10 * time.Second,
	}
	defer client.CloseIdleConnections()
	do := func(method, url, body string, cookie *http.Cookie) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Tomoshibi-Request", "1")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp
	}
	login := `{"email":"owner70001@example.invalid","password":"correct horse battery"}`
	r := do("POST", "http://"+plain+"/api/t1/session", login, nil)
	if r.StatusCode != http.StatusPermanentRedirect || r.Header.Get("Location") != "https://127.0.0.1/api/t1/session" || len(r.Cookies()) != 0 {
		t.Errorf("plain-HTTP login: %d %q %v", r.StatusCode, r.Header.Get("Location"), r.Cookies())
	}
	for _, path := range []string{"/api/t1/me", "//api/t1/me", "/api"} {
		if r := do("GET", "http://"+plain+path, "", nil); r.StatusCode != http.StatusPermanentRedirect {
			t.Errorf("plain-HTTP %s: %d, want 308", path, r.StatusCode)
		}
	}
	r = do("POST", "https://"+secure+"/api/t1/session", login, nil)
	var token string
	for _, c := range r.Cookies() {
		if c.Name == "__Host-tomoshibi_session" && c.Secure {
			token = c.Value
		}
	}
	if r.StatusCode != 200 || token == "" {
		t.Fatalf("HTTPS login: %d %v", r.StatusCode, r.Cookies())
	}
	if r := do("GET", "https://"+secure+"/api/t1/me", "", &http.Cookie{Name: "__Host-tomoshibi_session", Value: token}); r.StatusCode != 200 {
		t.Errorf("HTTPS with the __Host- cookie: %d", r.StatusCode)
	}
	if r := do("GET", "https://"+secure+"/api/t1/me", "", &http.Cookie{Name: "tomoshibi_session", Value: token}); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("HTTPS with only the un-prefixed cookie: %d, want 401", r.StatusCode)
	}
}
