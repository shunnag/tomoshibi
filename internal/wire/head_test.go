// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"testing"
)

func TestRepairHead(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		direct bool
		want   string // "" = unchanged
		info   HeadInfo
	}{
		{name: "device request untouched",
			in:   "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: ambidata.io\r\nContent-Length: 2\r\n\r\n{}",
			info: HeadInfo{Proto: "HTTP/1.1", API: true}},
		{name: "HTTP/1.0 api without Host",
			in:   "POST /api/v2/channels/70001/data HTTP/1.0\r\nContent-Length: 2\r\n\r\n{}",
			want: "POST /api/v2/channels/70001/data HTTP/1.1\r\nContent-Length: 2\r\nHost:\r\n\r\n{}",
			info: HeadInfo{Proto: "HTTP/1.0", API: true, Repaired: true, Upgraded: true, HostSet: true}},
		{name: "HTTP/1.0 api drops Expect",
			in:   "POST /api/v2/x HTTP/1.0\r\nHost: a\r\nExpect: 100-continue\r\nContent-Length: 1\r\n\r\n",
			want: "POST /api/v2/x HTTP/1.1\r\nHost: a\r\nContent-Length: 1\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0", API: true, Repaired: true, Upgraded: true}},
		{name: "HTTP/1.0 ui untouched",
			in:   "GET /index.html HTTP/1.0\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0"}},
		{name: "HTTP/1.1 ui without Host",
			in:   "GET / HTTP/1.1\r\nAccept: */*\r\n\r\n",
			want: "GET / HTTP/1.1\r\nAccept: */*\r\nHost:\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1", Repaired: true, HostSet: true}},
		{name: "bare LF repaired to CRLF",
			in:   "GET /api/v2/channels/ HTTP/1.1\nAccept: x\n\nrest",
			want: "GET /api/v2/channels/ HTTP/1.1\r\nAccept: x\r\nHost:\r\n\r\nrest",
			info: HeadInfo{Proto: "HTTP/1.1", API: true, Repaired: true, HostSet: true}},
		{name: "bare LF untouched when nothing to repair",
			in:   "GET /api/v2/channels/ HTTP/1.1\nHost: a\n\n",
			info: HeadInfo{Proto: "HTTP/1.1", API: true}},
		{name: "LF CR LF ends the head",
			in:   "GET /api/v2/x HTTP/1.0\nHost: a\n\r\nbody",
			want: "GET /api/v2/x HTTP/1.1\r\nHost: a\r\n\r\nbody",
			info: HeadInfo{Proto: "HTTP/1.0", API: true, Repaired: true, Upgraded: true}},
		{name: "raw spaces on a direct listener", direct: true,
			in:   "GET /api/v2/channels/70001/data?readKey=k&start=2026-11-30 00:00:00&end=2026-11-30 23:59:59.999 HTTP/1.1\r\nHost: a\r\n\r\n",
			want: "GET /api/v2/channels/70001/data?readKey=k&start=2026-11-30%2000:00:00&end=2026-11-30%2023:59:59.999 HTTP/1.1\r\nHost: a\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1", API: true, Repaired: true, TargetRepaired: true}},
		{name: "raw spaces untouched behind a proxy",
			in:   "GET /api/v2/channels/70001/data?start=2026-11-30 00:00:00 HTTP/1.1\r\nHost: a\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1", API: true}},
		{name: "doubled space before the target", direct: true,
			in:   "GET  /api/v2/x HTTP/1.1\r\nHost: a\r\n\r\n",
			want: "GET /api/v2/x HTTP/1.1\r\nHost: a\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1", API: true, Repaired: true, TargetRepaired: true}},
		{name: "absolute-form HTTP/1.0 api",
			in:   "POST http://ambidata.io/api/v2/channels/70001/data HTTP/1.0\r\nContent-Length: 0\r\n\r\n",
			want: "POST http://ambidata.io/api/v2/channels/70001/data HTTP/1.1\r\nContent-Length: 0\r\nHost:\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0", API: true, Repaired: true, Upgraded: true, HostSet: true}},
		{name: "api path only in the query",
			in:   "GET /x?u=http://h/api/v2/ HTTP/1.0\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0"}},
		{name: "absolute-form without path",
			in:   "GET http://h?x=/api/v2 HTTP/1.0\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0"}},
		{name: "api duplicate Host replaced",
			in:   "GET /api/v2/x HTTP/1.1\r\nHost: a\r\nX: 1\r\nhost: b\r\n\r\n",
			want: "GET /api/v2/x HTTP/1.1\r\nX: 1\r\nHost:\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1", API: true, Repaired: true, HostSet: true}},
		{name: "api malformed Host replaced",
			in:   "GET /api/v2/x HTTP/1.1\r\nHost: my device\r\n\r\n",
			want: "GET /api/v2/x HTTP/1.1\r\nHost:\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1", API: true, Repaired: true, HostSet: true}},
		{name: "api folded Host replaced with its continuation",
			in:   "GET /api/v2/x HTTP/1.1\r\nHost: a\r\n b\r\nX: 1\r\n\r\n",
			want: "GET /api/v2/x HTTP/1.1\r\nX: 1\r\nHost:\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1", API: true, Repaired: true, HostSet: true}},
		{name: "ui malformed Host untouched",
			in:   "GET / HTTP/1.1\r\nHost: my device\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1"}},
		{name: "api unknown Expect dropped",
			in:   "POST /api/v2/x HTTP/1.1\r\nHost: a\r\nExpect: foo\r\n\r\n",
			want: "POST /api/v2/x HTTP/1.1\r\nHost: a\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1", API: true, Repaired: true}},
		{name: "api 100-continue kept",
			in:   "POST /api/v2/x HTTP/1.1\r\nHost: a\r\nexpect: 100-Continue\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1", API: true}},
		{name: "ui unknown Expect untouched",
			in:   "POST /x HTTP/1.1\r\nHost: a\r\nExpect: foo\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1"}},
		{name: "empty lines before the request line",
			in:   "\r\n\nGET / HTTP/1.1\r\nHost: a\r\n\r\n",
			want: "GET / HTTP/1.1\r\nHost: a\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1", Repaired: true}},
		{name: "leading slashes are api",
			in:   "POST //api/v2/channels/1/data HTTP/1.0\r\n\r\n",
			want: "POST //api/v2/channels/1/data HTTP/1.1\r\nHost:\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0", API: true, Repaired: true, Upgraded: true, HostSet: true}},
		{name: "encoded api path",
			in:   "GET /api%2Fv2/x HTTP/1.0\r\n\r\n",
			want: "GET /api%2Fv2/x HTTP/1.1\r\nHost:\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0", API: true, Repaired: true, Upgraded: true, HostSet: true}},
		{name: "orphan continuation line stays first",
			in:   "GET /api/v2 HTTP/1.0\n 0\n\n",
			want: "GET /api/v2 HTTP/1.1\r\n 0\r\nHost:\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0", API: true, Repaired: true, Upgraded: true, HostSet: true}},
		{name: "HTTP/1.0 api drops Transfer-Encoding (also folded)",
			in:   "POST /api/v2/x HTTP/1.0\r\nTransfer-Encoding: chunked\r\nContent-Length: 2\r\ntransfer-encoding:\r\n gzip\r\n\r\n{}",
			want: "POST /api/v2/x HTTP/1.1\r\nContent-Length: 2\r\nHost:\r\n\r\n{}",
			info: HeadInfo{Proto: "HTTP/1.0", API: true, Repaired: true, Upgraded: true, HostSet: true}},
		{name: "HTTP/1.1 api keeps Transfer-Encoding",
			in:   "POST /api/v2/x HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.1", API: true}},
		{name: "opaque URL is not an api target (net/http reads no path)",
			in:   "GET x:y://h/api/v2/z HTTP/1.0\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0"}},
		{name: "query only is not an api target",
			in:   "GET http://h?/api/v2 HTTP/1.0\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0"}},
		{name: "authority-form CONNECT read as net/http reads it",
			in:   "CONNECT h/api/v2/x HTTP/1.0\r\n\r\n",
			want: "CONNECT h/api/v2/x HTTP/1.1\r\nHost:\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0", API: true, Repaired: true, Upgraded: true, HostSet: true}},
		{name: "invalid escape: net/http rejects it, not an api target",
			in:   "GET /api/v2/%zz HTTP/1.0\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/1.0"}},
		{name: "incomplete head", in: "GET /api/v2/x HTTP/1.0\r\nHost: a\r\n"},
		{name: "no version", in: "GET /api/v2/x\r\n\r\n"},
		{name: "garbage", in: "\x00\x01 \r\n\r\n"},
		{name: "unsupported version untouched",
			in:   "GET /api/v2/x HTTP/0.9\r\n\r\n",
			info: HeadInfo{Proto: "HTTP/0.9", API: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, info := RepairHead([]byte(tt.in), RepairOptions{RawSpaces: tt.direct})
			want := tt.want
			if want == "" {
				want = tt.in
			}
			if string(got) != want {
				t.Errorf("got  %q\nwant %q", got, want)
			}
			if info != tt.info {
				t.Errorf("info = %+v, want %+v", info, tt.info)
			}
		})
	}
}

func TestHeadEnd(t *testing.T) {
	for in, want := range map[string]int{
		"GET / HTTP/1.1\r\n\r\nx":    18,
		"GET / HTTP/1.1\n\nx":        16,
		"GET / HTTP/1.1\n\r\nx":      17,
		"GET / HTTP/1.1\r\nA: b\r\n": -1,
		"GET / HTTP/1.1\n\r":         -1,
		"":                           -1,
	} {
		if got := headEnd([]byte(in), 0); got != want {
			t.Errorf("headEnd(%q) = %d, want %d", in, got, want)
		}
	}
	if got := leadingBlank([]byte("\r\n\n\r\nG")); got != 5 {
		t.Errorf("leadingBlank = %d", got)
	}
	if got := leadingBlank([]byte("\r")); got != 0 {
		t.Errorf("leadingBlank(CR) = %d", got)
	}
}

func TestIsAPIPath(t *testing.T) {
	for p, want := range map[string]bool{
		"/api/v2":    true,
		"/api/v2/":   true,
		"/api/v2/x":  true,
		"//api/v2/x": true,
		"///api/v2":  true,
		"/api/v20":   false,
		"/api/v1/x":  false,
		"/":          false,
		"//":         false,
		"/x//api/v2": false,
		"":           false,
	} {
		if got := IsAPIPath(p); got != want {
			t.Errorf("IsAPIPath(%q) = %v", p, got)
		}
	}
}
