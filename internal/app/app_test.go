// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	a, err := New(t.Context(), Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	tests := []struct {
		method, path string
		status       int
		contains     string
	}{
		{"GET", "/healthz", 200, "ok"},
		{"GET", "/", 200, "<html"},
		{"GET", "/api/t1/meta", 200, "\"setupNeeded\":true"},
		{"GET", "/api/t1/no-such-resource", 501, "not_implemented"},
		{"GET", "/api/t1/gallery", 403, "forbidden"}, // public.gallery is off by default
		{"POST", "/api/v2/channels/70001/data", 404, "Not Found"},
		{"GET", "/api/v2/unknown", 404, "Not Found"},
		{"GET", "/api/v2", 404, "Not Found"},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		a.Handler().ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, strings.NewReader("{}")))
		if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.contains) {
			t.Errorf("%s %s = %d %q, want %d containing %q", tt.method, tt.path, rec.Code, rec.Body.String(), tt.status, tt.contains)
		}
	}
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, "/api/v2/channels/70001/data", nil))
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "*" || rec.Header().Get("Connection") != "close" {
		t.Errorf("OPTIONS: %d %v", rec.Code, rec.Header())
	}
}
