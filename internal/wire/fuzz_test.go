// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"bufio"
	"bytes"
	"net/http"
	"net/textproto"
	"strings"
	"testing"

	"golang.org/x/net/http/httpguts"
)

// FuzzRepairHead checks RepairHead against net/http's own parser:
//
//   - it never panics, and an unrepaired input comes back byte-identical;
//   - bytes after the head are never touched, and the head grows by at most
//     the injected Host field plus two bytes per encoded space;
//   - repairing twice changes nothing more (idempotence);
//   - a head that net/http parses still parses after the repair, with the
//     same method, target and header fields (Host and Expect aside);
//   - an /api/v2 head of version HTTP/1.1 or later leaves the repair with
//     exactly one Host field that net/http accepts (SPEC T2), and an
//     upgraded one with HTTP/1.1 and no Expect (T3, T18).
//
// Run: go test ./internal/wire -run '^$' -fuzz FuzzRepairHead -fuzztime 60s
func FuzzRepairHead(f *testing.F) {
	for _, s := range []string{
		"POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: ambidata.io\r\nContent-Length: 2\r\nContent-Type: application/json\r\n\r\n{}",
		"POST /api/v2/channels/70001/data HTTP/1.0\r\nContent-Length: 2\r\n\r\n{}",
		"POST /api/v2/channels/70001/data HTTP/1.0\r\nExpect: 100-continue\r\n\r\n",
		"GET /api/v2/channels/70001/data?readKey=k&start=2026-11-30 00:00:00 HTTP/1.1\r\nHost: a\r\n\r\n",
		"GET /api/v2/channels/?userKey=0a1b&devKey=AA:BB:CC:DD:EE:01&level=1 HTTP/1.1\nhost: 54.65.206.59\n\n",
		"POST http://ambidata.io/api/v2/channels/1/data HTTP/1.1\r\nContent-Length: 0\r\n\r\n",
		"GET / HTTP/1.1\r\nAccept: */*\r\n\r\n",
		"GET /api/v2/x HTTP/1.1\r\nHost: a\r\n b\r\nHost: c\r\nExpect: foo\r\n\r\n",
		"\r\n\r\nGET //api/v2/x HTTP/1.0\n\r\nbody",
		"OPTIONS * HTTP/1.1\r\n\r\n",
		"GET  /api/v2/x  HTTP/1.1\r\n\r\n",
		"0 /api/v2  HTTP/1.0\n 0\n\n",
	} {
		f.Add([]byte(s), true)
		f.Add([]byte(s), false)
	}
	f.Fuzz(func(t *testing.T, in []byte, direct bool) {
		opt := RepairOptions{RawSpaces: direct}
		out, info := RepairHead(in, opt)
		if !info.Repaired {
			if !bytes.Equal(out, in) {
				t.Fatalf("unrepaired input changed: %q -> %q", in, out)
			}
		} else {
			skip := leadingBlank(in)
			end := skip + headEnd(in[skip:], 0)
			rest := in[end:]
			if !bytes.HasSuffix(out, rest) {
				t.Fatalf("bytes after the head changed: %q -> %q", in, out)
			}
			if grow := len(out) - len(in); grow > len("Host:\r\n")+2*bytes.Count(in[:end], []byte(" "))+bytes.Count(in[:end], []byte("\n")) {
				t.Fatalf("head grew by %d bytes: %q -> %q", grow, in, out)
			}
		}
		again, info2 := RepairHead(out, opt)
		if !bytes.Equal(again, out) || info2.Repaired {
			t.Fatalf("not idempotent:\n%q\n%q\n%q", in, out, again)
		}

		orig, origErr := http.ReadRequest(bufio.NewReader(bytes.NewReader(in)))
		rep, repErr := http.ReadRequest(bufio.NewReader(bytes.NewReader(out)))
		if origErr == nil {
			if repErr != nil {
				t.Fatalf("repair broke a valid head: %v\n%q\n%q", repErr, in, out)
			}
			if rep.Method != orig.Method || rep.RequestURI != orig.RequestURI {
				t.Fatalf("request line changed: %q %q -> %q %q", orig.Method, orig.RequestURI, rep.Method, rep.RequestURI)
			}
			for k, v := range orig.Header {
				if k == "Expect" {
					continue
				}
				if strings.Join(rep.Header[k], "\x00") != strings.Join(v, "\x00") {
					t.Fatalf("header %s changed: %q -> %q", k, v, rep.Header[k])
				}
			}
		}
		if !info.API || repErr != nil {
			return
		}
		if info.Upgraded {
			if rep.Proto != "HTTP/1.1" || rep.Header.Get("Expect") != "" {
				t.Fatalf("upgraded head: %s Expect=%q", rep.Proto, rep.Header.Get("Expect"))
			}
		}
		if !rep.ProtoAtLeast(1, 1) {
			return
		}
		// http.ReadRequest folds Host into Request.Host; count the fields
		// as the server does.
		tp := textproto.NewReader(bufio.NewReader(bytes.NewReader(out)))
		if _, err := tp.ReadLine(); err != nil {
			t.Fatal(err)
		}
		hdr, err := tp.ReadMIMEHeader()
		if err != nil {
			t.Fatalf("header block: %v", err)
		}
		hosts := hdr["Host"]
		if len(hosts) != 1 || !httpguts.ValidHostHeader(hosts[0]) {
			t.Fatalf("api head leaves Host %q: %q", hosts, out)
		}
	})
}
