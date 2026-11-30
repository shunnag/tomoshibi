// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import "testing"

func TestMatch(t *testing.T) {
	tests := []struct {
		method, path string
		route        RouteID
		ch           int64
	}{
		{"POST", "/api/v2/channels/70001/data", RoutePostData, 70001},
		{"POST", "/api/v2/channels/70001/data/", RoutePostData, 70001},
		{"POST", "/api/v2/channels/70001/dataarray", RoutePostDataArray, 70001},
		{"POST", "/api/v2/channels/70001/urldataarray/", RoutePostURLDataArray, 70001},
		{"PUT", "/api/v2/channels/70001/data", RoutePutData, 70001},
		{"GET", "/api/v2/channels/70001/data", RouteGetData, 70001},
		{"DELETE", "/api/v2/channels/70001/data", RouteDeleteData, 70001},
		{"GET", "/api/v2/channels/70001", RouteGetChannel, 70001},
		{"GET", "/api/v2/channels/70001/", RouteGetChannel, 70001},
		{"GET", "/api/v2/channels/", RouteListChannels, 0},
		{"GET", "/api/v2/channels", RouteListChannels, 0},
		{"OPTIONS", "/api/v2/anything/at/all", RouteOptions, 0},
		{"GET", "/api/v2/channels/2147483647", RouteGetChannel, 2147483647},
		{"GET", "/api/v2/channels/2147483648", RouteNone, 0},
		{"GET", "/api/v2/channels/0", RouteNone, 0},
		{"GET", "/api/v2/channels/abc/data", RouteNone, 0},
		{"GET", "/api/v2/channels/-1/data", RouteNone, 0},
		{"GET", "/api/v2/channels/70001/data//", RouteNone, 0},
		{"GET", "/api/v2/Channels/70001", RouteNone, 0},
		{"PATCH", "/api/v2/channels/70001/data", RouteNone, 0},
		{"POST", "/api/v2/channels/70001", RouteNone, 0},
		{"POST", "/api/v2/channels/", RouteNone, 0},
		{"GET", "/api/v2", RouteNone, 0},
		{"GET", "/api/t1/meta", RouteNone, 0},
	}
	for _, tt := range tests {
		route, ch := Match(tt.method, tt.path)
		if route != tt.route || ch != tt.ch {
			t.Errorf("Match(%s %s) = %d, %d; want %d, %d", tt.method, tt.path, route, ch, tt.route, tt.ch)
		}
	}
}

func TestFixedResponses(t *testing.T) {
	for status, body := range map[int]string{400: "Invalid JSON format", 403: "Forbidden", 404: "Not Found", 413: "Payload Too Large", 429: "Too Many Requests"} {
		r := Text(status)
		if string(r.Body) != body || r.ContentType != ContentTypeText {
			t.Errorf("Text(%d) = %q %q", status, r.Body, r.ContentType)
		}
	}
	for _, status := range []int{400, 403, 404, 413, 429, 500} {
		if r := Error(status, true); string(r.Body) != string(Text(status).Body)+"\n" || r.Status != status || r.ContentType != ContentTypeText {
			t.Errorf("Error(%d, true) = %q", status, r.Body)
		}
		if r := Error(status, false); string(r.Body) != string(Text(status).Body) {
			t.Errorf("Error(%d, false) = %q", status, r.Body)
		}
	}
	if r := OK(); string(r.Body) != "OK" {
		t.Errorf("OK = %q", r.Body)
	}
	if r := JSON([]byte("[]"), true); string(r.Body) != "[]\n" || r.ContentType != ContentTypeJSON {
		t.Errorf("JSON with newline = %q", r.Body)
	}
	if r := Preflight(); r.Status != 204 || len(r.Body) != 0 || len(r.Header) != 3 {
		t.Errorf("Preflight = %+v", r)
	}
}
