// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) Problem {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content type %q, body %s", ct, rec.Body)
	}
	var p Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.Status != rec.Code || p.Type != "about:blank" || p.Title == "" {
		t.Fatalf("problem %+v for status %d", p, rec.Code)
	}
	return p
}

func TestGuard(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	pub, _ := url.Parse("https://tomoshibi.example.invalid")
	tests := []struct {
		name   string
		guard  Guard
		method string
		hdr    map[string]string
		body   string
		status int
		code   string
	}{
		{"get passes", Guard{}, "GET", nil, "", 204, ""},
		{"missing header", Guard{}, "POST", nil, "", 403, CodeForbidden},
		{"wrong header value", Guard{}, "POST", map[string]string{RequestHeader: "true"}, "", 403, CodeForbidden},
		{"no browser headers", Guard{}, "POST", map[string]string{RequestHeader: "1"}, "", 204, ""},
		{"same origin", Guard{}, "DELETE", map[string]string{RequestHeader: "1", "Origin": "http://example.invalid"}, "", 204, ""},
		{"cross origin", Guard{}, "DELETE", map[string]string{RequestHeader: "1", "Origin": "http://evil.example.invalid"}, "", 403, CodeForbidden},
		{"null origin", Guard{}, "DELETE", map[string]string{RequestHeader: "1", "Origin": "null"}, "", 403, CodeForbidden},
		{"scheme differs", Guard{}, "DELETE", map[string]string{RequestHeader: "1", "Origin": "https://example.invalid"}, "", 403, CodeForbidden},
		{"public url", Guard{PublicURL: pub}, "PATCH", map[string]string{RequestHeader: "1", "Origin": "https://tomoshibi.example.invalid"}, "", 204, ""},
		{"public url, request host", Guard{PublicURL: pub}, "PATCH", map[string]string{RequestHeader: "1", "Origin": "http://example.invalid"}, "", 403, CodeForbidden},
		{"fetch site same-origin", Guard{}, "POST", map[string]string{RequestHeader: "1", "Sec-Fetch-Site": "same-origin"}, "", 204, ""},
		{"fetch site cross-site", Guard{}, "POST", map[string]string{RequestHeader: "1", "Sec-Fetch-Site": "cross-site"}, "", 403, CodeForbidden},
		{"fetch site same-site", Guard{}, "POST", map[string]string{RequestHeader: "1", "Sec-Fetch-Site": "same-site"}, "", 403, CodeForbidden},
		{"json body", Guard{}, "POST", map[string]string{RequestHeader: "1", "Content-Type": "application/json; charset=utf-8"}, "{}", 204, ""},
		{"form body", Guard{}, "POST", map[string]string{RequestHeader: "1", "Content-Type": "application/x-www-form-urlencoded"}, "a=b", 415, CodeUnsupportedMediaType},
		{"text body", Guard{}, "POST", map[string]string{RequestHeader: "1", "Content-Type": "text/plain"}, "{}", 415, CodeUnsupportedMediaType},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "http://example.invalid/api/t1/x", strings.NewReader(tt.body))
			if tt.body == "" {
				req.Body, req.ContentLength = http.NoBody, 0
			}
			for k, v := range tt.hdr {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			tt.guard.Wrap(ok).ServeHTTP(rec, req)
			if rec.Code != tt.status {
				t.Fatalf("status %d, want %d (%s)", rec.Code, tt.status, rec.Body)
			}
			if tt.code != "" && decodeProblem(t, rec).Code != tt.code {
				t.Fatalf("code: %s", rec.Body)
			}
			if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("headers %v", rec.Header())
			}
		})
	}
}

func TestSecure(t *testing.T) {
	pub, _ := url.Parse("https://tomoshibi.example.invalid")
	plain := httptest.NewRequest("GET", "http://example.invalid/", nil)
	tls := httptest.NewRequest("GET", "https://example.invalid/", nil)
	if (Guard{}).Secure(plain) || !(Guard{}).Secure(tls) || !(Guard{PublicURL: pub}).Secure(plain) {
		t.Fatal("Secure decision")
	}
	rec := httptest.NewRecorder()
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	SetSessionCookie(rec, "tok", now, now.Add(time.Hour), true)
	c := rec.Result().Cookies()[0]
	if c.Name != SecureCookieName || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge != 3600 {
		t.Fatalf("cookie %+v", c)
	}
	rec = httptest.NewRecorder()
	SetSessionCookie(rec, "tok", now, now.Add(time.Hour), false)
	if c := rec.Result().Cookies()[0]; c.Name != CookieName || c.Secure {
		t.Fatalf("insecure cookie %+v", c)
	}
}

func TestRouter(t *testing.T) {
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(501) })
	rt := NewRouter("/api/t1", fallback)
	rt.Handle("GET", "/channels/{ch}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, r.PathValue("ch"))
	})
	rt.Handle("PATCH", "/channels/{ch}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, httptest.NewRequest("GET", "/api/t1/channels/42", nil))
	if rec.Code != 200 || rec.Body.String() != "42" {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	rt.ServeHTTP(rec, httptest.NewRequest("DELETE", "/api/t1/channels/42", nil))
	if rec.Code != 405 || rec.Header().Get("Allow") != "GET, PATCH" || decodeProblem(t, rec).Code != CodeMethodNotAllowed {
		t.Fatalf("DELETE: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	rec = httptest.NewRecorder()
	rt.ServeHTTP(rec, httptest.NewRequest("GET", "/api/t1/elsewhere", nil))
	if rec.Code != 501 {
		t.Fatalf("fallback: %d", rec.Code)
	}
}

func TestDecodeJSON(t *testing.T) {
	type in struct {
		Name string `json:"name"`
		N    int    `json:"n"`
	}
	tests := []struct {
		body, ct string
		status   int
		field    string
	}{
		{`{"name":"x","n":1}`, "application/json", 0, ""},
		{`{"name":"x","extra":1}`, "application/json", 400, "extra"},
		{`{"name":5}`, "application/json", 400, "name"},
		{`{"name":"x"} {}`, "application/json", 400, ""},
		{`{"name":`, "application/json", 400, ""},
		{`[]`, "application/json", 400, ""},
		{`{"name":"x"}`, "text/plain", 415, ""},
		{`{"name":"` + strings.Repeat("x", MaxJSONBytes) + `"}`, "application/json", 413, ""},
		{"", "application/json", 400, ""},
	}
	for _, tt := range tests {
		req := httptest.NewRequest("POST", "/", strings.NewReader(tt.body))
		req.Header.Set("Content-Type", tt.ct)
		rec := httptest.NewRecorder()
		var v in
		err := DecodeJSON(rec, req, &v)
		if tt.status == 0 {
			if err != nil || v.Name != "x" {
				t.Errorf("%s: %v %+v", tt.body, err, v)
			}
			continue
		}
		Error(rec, req, err)
		p := decodeProblem(t, rec)
		if rec.Code != tt.status {
			t.Errorf("%.40s: status %d, want %d", tt.body, rec.Code, tt.status)
		}
		if tt.field != "" && (len(p.Errors) != 1 || p.Errors[0].Field != tt.field) {
			t.Errorf("%s: errors %+v", tt.body, p.Errors)
		}
	}
}

func TestOptional(t *testing.T) {
	var v struct {
		A Optional[int] `json:"a"`
		B Optional[int] `json:"b"`
		C Optional[int] `json:"c"`
	}
	if err := json.Unmarshal([]byte(`{"a":null,"b":3}`), &v); err != nil {
		t.Fatal(err)
	}
	if !v.A.Set || !v.A.Null || !v.B.Set || v.B.Null || v.B.Value != 3 || v.C.Set {
		t.Fatalf("%+v", v)
	}
}

func TestProblemFor(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{domain.Invalid("name", "too_long", "x"), 400, CodeInvalidInput},
		{core.ErrInvalid, 400, CodeInvalidInput},
		{fmt.Errorf("wrapped: %w", core.ErrNotFound), 404, CodeNotFound},
		{store.ErrNotFound, 404, CodeNotFound},
		{core.ErrForbidden, 403, CodeForbidden},
		{&store.QuotaError{Limit: "maxCh", Max: 100}, 409, CodeQuotaExceeded},
		{store.ErrConflict, 409, CodeConflict},
		{auth.ErrSetupDone, 409, CodeSetupDone},
		{auth.ErrInvalidCredentials, 401, CodeInvalidCredentials},
		{auth.ErrNoSession, 401, CodeUnauthenticated},
		{auth.ErrBadSetupCode, 403, CodeInvalidSetupCode},
		{&auth.ThrottledError{RetryAfter: 1500 * time.Millisecond}, 429, CodeRateLimited},
		{core.ErrNotImplemented, 501, CodeNotImplemented},
		{errors.New("disk on fire"), 500, CodeInternal},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		WriteError(rec, req, tt.err)
		p := decodeProblem(t, rec)
		if rec.Code != tt.status || p.Code != tt.code {
			t.Errorf("%v: %d %s", tt.err, rec.Code, p.Code)
		}
		if tt.code == CodeQuotaExceeded && (p.Limit != "maxCh" || p.Max == nil || *p.Max != 100) {
			t.Errorf("quota members %+v", p)
		}
		if tt.code == CodeRateLimited && rec.Header().Get("Retry-After") != "2" {
			t.Errorf("Retry-After %q", rec.Header().Get("Retry-After"))
		}
		if tt.code == CodeInternal && strings.Contains(rec.Body.String(), "disk") {
			t.Error("internal error details leaked")
		}
	}
}
