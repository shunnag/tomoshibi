// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sim

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// resp builds a complete response the way the server writes /api/v2 replies.
func resp(statusLine, contentType, body string) []byte {
	return []byte(statusLine + "\r\nAccess-Control-Allow-Origin: *\r\nConnection: close\r\nContent-Length: " +
		strconv.Itoa(len(body)) + "\r\nContent-Type: " + contentType + "\r\nDate: Mon, 30 Nov 2026 03:00:05 GMT\r\n\r\n" + body)
}

func jsonResp(body string) []byte {
	return resp("HTTP/1.1 200 OK", "application/json; charset=utf-8", body)
}

const (
	rowN1     = `[{"d1":22,"d2":42.5,"created":"2026-11-30T03:00:05.000Z"}]`
	level1    = `{"writeKey":"a1b2c3d4e5f60718","ch":"70001"}`
	ownerHead = `{"ch":"70001","readKey":"f0e1d2c3b4a59687","writeKey":"a1b2c3d4e5f60718","user":"70001","created":"2026-11-30T03:00:05.120Z"}`
)

func TestStatus(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{"HTTP/1.1 200 OK\r\n\r\n", 200},
		{"HTTP/1.1 404 Not Found\r\n\r\nNot Found", 404},
		{"HTTP/1.1 501 Not Implemented\r\n\r\n", 501},
		{"HTTP/1.0 200 OK\r\n\r\n", 0},
		{"HTTP/1.1 20", 0},
		{"HTTP/1.1 2x0 OK\r\n", 0},
		{"", 0},
		{"HTTP/2 200\r\n", 0},
	}
	for _, c := range cases {
		if got := Status([]byte(c.raw)); got != c.want {
			t.Errorf("Status(%q) = %d, want %d", c.raw, got, c.want)
		}
	}
}

func TestReadN1(t *testing.T) {
	r := Read(jsonResp(rowN1+"\n"), 0)
	if !r.OK() || r.Line != rowN1 || r.Truncated {
		t.Fatalf("Read = %+v, want the whole row line without waiting", r)
	}
	vals, err := FixedPattern(r.Line, 2)
	if err != nil || len(vals) != 2 || vals[0] != 22 || vals[1] != 42.5 {
		t.Fatalf("FixedPattern = %v, %v", vals, err)
	}
}

func TestReadWithoutTrailingLFWaits(t *testing.T) {
	r := Read(jsonResp(rowN1), 0)
	if !r.Waited || r.OK() {
		t.Fatalf("Read without LF = %+v, want Waited", r)
	}
	if r.Line != rowN1 {
		t.Fatalf("line after the timeout = %q, want the whole body", r.Line)
	}
}

func TestReadN3000(t *testing.T) {
	var b strings.Builder
	b.WriteByte('[')
	for i := 2999; i >= 0; i-- {
		if i != 2999 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"d1":%d,"created":"2026-11-30T00:%02d:%02d.000Z"}`, i, i/60%60, i%60)
	}
	b.WriteByte(']')
	body := b.String()
	r := Read(jsonResp(body+"\n"), 0)
	if !r.OK() || r.Line != body {
		t.Fatalf("n=3000: OK=%v, line %d bytes, want %d", r.OK(), len(r.Line), len(body))
	}
	if msgs := Check(ArduinoRead, jsonResp(body+"\n"), DefaultOptions()); len(msgs) != 0 {
		t.Fatalf("Check n=3000: %v", msgs)
	}
}

func TestReadNon200(t *testing.T) {
	for _, c := range []struct {
		raw    []byte
		waited bool
	}{
		{resp("HTTP/1.1 403 Forbidden", "text/plain; charset=utf-8", "Forbidden\n"), false},
		{resp("HTTP/1.1 501 Not Implemented", "text/plain; charset=utf-8", "Not Implemented\n"), false},
		// SPEC A1: without LF the call reads the error body until its
		// stream timeout expires.
		{resp("HTTP/1.1 403 Forbidden", "text/plain; charset=utf-8", "Forbidden"), true},
		{resp("HTTP/1.1 404 Not Found", "text/plain; charset=utf-8", ""), true},
		{resp("HTTP/1.0 200 OK", "application/json; charset=utf-8", rowN1+"\n"), true},
	} {
		if r := Read(c.raw, 0); r.OK() || r.Line != "" || r.Waited != c.waited {
			t.Errorf("Read(%q) = %+v, want failure without a line, waited %v", c.raw, r, c.waited)
		}
	}
}

func TestReadBuffer(t *testing.T) {
	r := Read(jsonResp(rowN1+"\n"), 11)
	if !r.Truncated || r.Line != rowN1[:10] {
		t.Fatalf("Read with an 11-byte buffer = %+v", r)
	}
	r = Read(jsonResp(rowN1+"\n"), len(rowN1)+1)
	if r.Truncated || r.Line != rowN1 {
		t.Fatalf("Read with an exact buffer = %+v", r)
	}
}

func TestReadBareLFHeaders(t *testing.T) {
	raw := []byte("HTTP/1.1 200 OK\nContent-Length: 3\n\n[]\n")
	if r := Read(raw, 0); !r.OK() || r.Line != "[]" {
		t.Fatalf("bare-LF head: %+v", r)
	}
}

func TestFixedPattern(t *testing.T) {
	cases := []struct {
		line string
		n    int
		want []float64
		err  string
	}{
		{`[{"d1":23.4,"d2":51,"d3":1013.25,"created":"x"}]`, 3, []float64{23.4, 51, 1013.25}, ""},
		{`[{"d1":-0.5,"d2":1e-7,"d3":1e+21}]`, 3, []float64{-0.5, 1e-7, 1e21}, ""},
		{`[{"d1":5e,"d2":1}]`, 2, nil, "d2"},
		{`[{"d1":1,"d3":2}]`, 2, nil, "d2"},
		{`[{"d2":1}]`, 1, nil, "d1"},
		{`[{"cmnt":"x","d1":1}]`, 1, nil, "d1"},
		{`[]`, 1, nil, "[{"},
		{`{"d1":1}`, 1, nil, "[{"},
		{`[{"d1":"23.5"}]`, 1, nil, "no number"},
	}
	for _, c := range cases {
		got, err := FixedPattern(c.line, c.n)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("FixedPattern(%s) err = %v, want mention of %q", c.line, err, c.err)
			}
			continue
		}
		if err != nil || fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("FixedPattern(%s) = %v, %v; want %v", c.line, got, err, c.want)
		}
	}
	// "5e" without exponent digits: the number is 5 and the parse stops at
	// "e", so the next literal does not match (scanf-like behaviour).
	if v, err := FixedPattern(`[{"d1":5e,"d2":1}]`, 1); err != nil || v[0] != 5 {
		t.Errorf("FixedPattern 5e = %v, %v", v, err)
	}
}

func TestGetChannelLevel1(t *testing.T) {
	r := GetChannel(jsonResp(level1+"\n"), 20)
	if !r.OK() || r.Ch != 70001 || r.WriteKey != "a1b2c3d4e5f60718" {
		t.Fatalf("level=1: %+v", r)
	}
}

func TestGetChannelOwnerShape(t *testing.T) {
	r := GetChannel(jsonResp(ownerHead+"\n"), 20)
	if !r.OK() || r.Ch != 70001 || r.WriteKey != "a1b2c3d4e5f60718" {
		t.Fatalf("owner shape: %+v", r)
	}
}

// SPEC C-03: a key in last position is corrupted for any buffer longer
// than 17 bytes, while an id in last position parses correctly.
func TestGetChannelKeyLast(t *testing.T) {
	keyLast := `{"ch":"70001","writeKey":"a1b2c3d4e5f60718"}`
	r := GetChannel(jsonResp(keyLast+"\n"), 20)
	if r.Ch != 70001 || r.WriteKey != `a1b2c3d4e5f60718"}` {
		t.Fatalf("key last, 20-byte buffer: %+v", r)
	}
	if r := GetChannel(jsonResp(keyLast+"\n"), 17); r.WriteKey != "a1b2c3d4e5f60718" {
		t.Fatalf("key last, 17-byte buffer: %+v", r)
	}
	msgs := Check(ArduinoGetChannel, jsonResp(keyLast+"\n"), DefaultOptions())
	if len(msgs) != 1 || !strings.Contains(msgs[0], "C-03") {
		t.Fatalf("Check key last = %v, want one C-03 message", msgs)
	}
}

func TestGetChannelWaitsWithoutLF(t *testing.T) {
	r := GetChannel(jsonResp(level1), 20)
	if !r.Waited || r.OK() || r.WriteKey != "a1b2c3d4e5f60718" {
		t.Fatalf("no LF: %+v", r)
	}
	if msgs := Check(ArduinoGetChannel, jsonResp(level1), DefaultOptions()); len(msgs) != 1 {
		t.Fatalf("Check no LF with trailing_newline on = %v", msgs)
	}
	if msgs := Check(ArduinoGetChannel, jsonResp(level1), Options{TrailingNewline: false}); len(msgs) != 0 {
		t.Fatalf("Check no LF with trailing_newline off = %v", msgs)
	}
}

func TestGetChannelNon200(t *testing.T) {
	r := GetChannel(resp("HTTP/1.1 404 Not Found", "text/plain; charset=utf-8", "Not Found\n"), 20)
	if r.OK() || r.Status != 404 || r.WriteKey != "" || r.Waited {
		t.Fatalf("404 with LF: %+v", r)
	}
	// SPEC A1: without LF the call waits for its stream timeout.
	r = GetChannel(resp("HTTP/1.1 403 Forbidden", "text/plain; charset=utf-8", "Forbidden"), 20)
	if r.OK() || r.Status != 403 || !r.Waited {
		t.Fatalf("403 without LF: %+v", r)
	}
	raw := resp("HTTP/1.1 403 Forbidden", "text/plain; charset=utf-8", "Forbidden")
	if msgs := Check(ArduinoGetChannel, raw, DefaultOptions()); len(msgs) != 1 || !strings.Contains(msgs[0], "A1") {
		t.Fatalf("Check 403 without LF = %v, want one A1 message", msgs)
	}
	if msgs := Check(ArduinoGetChannel, raw, Options{TrailingNewline: false}); len(msgs) != 0 {
		t.Fatalf("Check 403 without LF, trailing_newline off = %v", msgs)
	}
}

func TestClassify(t *testing.T) {
	cases := map[string]Kind{
		"GET /api/v2/channels/70001/data?readKey=f0e1d2c3b4a59687&n=1 HTTP/1.1":              ArduinoRead,
		"GET /api/v2/channels/70001/data/?n=1 HTTP/1.1":                                      ArduinoRead,
		"GET http://ambidata.io/api/v2/channels/70001/data?n=1 HTTP/1.1":                     ArduinoRead,
		"GET /api/v2/channels/?userKey=0a1b2c3d4e5f607182&devKey=AA:BB:CC:DD:EE:01 HTTP/1.1": ArduinoGetChannel,
		"GET /api/v2/channels?userKey=0a1b2c3d4e5f607182&devKey=ab+c%d&level=1 HTTP/1.1":     ArduinoGetChannel,
		"GET /api/v2/channels/?userKey=0a1b2c3d4e5f607182 HTTP/1.1":                          None,
		"GET /api/v2/channels/70001?readKey=f0e1d2c3b4a59687 HTTP/1.1":                       None,
		"POST /api/v2/channels/70001/data HTTP/1.1":                                          None,
		"GET /api/v2/channels/abc/data HTTP/1.1":                                             None,
		"":                                                                                   None,
	}
	for line, want := range cases {
		if got := Classify(line); got != want {
			t.Errorf("Classify(%q) = %v, want %v", line, got, want)
		}
	}
}

func TestCheck(t *testing.T) {
	opts := DefaultOptions()
	good := []struct {
		kind Kind
		raw  []byte
	}{
		{ArduinoRead, jsonResp(rowN1 + "\n")},
		{ArduinoRead, jsonResp("[]\n")},
		{ArduinoRead, jsonResp(`[{"cmnt":"only a comment","created":"2026-11-30T03:00:05.000Z"}]` + "\n")},
		{ArduinoGetChannel, jsonResp(level1 + "\n")},
		{ArduinoGetChannel, jsonResp(ownerHead + "\n")},
		{None, resp("HTTP/1.1 200 OK", "text/plain; charset=utf-8", "OK")},
		{None, resp("HTTP/1.1 403 Forbidden", "text/plain; charset=utf-8", "Forbidden")},
		{ArduinoRead, resp("HTTP/1.1 403 Forbidden", "text/plain; charset=utf-8", "Forbidden\n")},
		{ArduinoGetChannel, resp("HTTP/1.1 404 Not Found", "text/plain; charset=utf-8", "Not Found\n")},
	}
	for _, g := range good {
		if msgs := Check(g.kind, g.raw, opts); len(msgs) != 0 {
			t.Errorf("Check(%v, %q) = %v, want none", g.kind, g.raw, msgs)
		}
	}
	bad := []struct {
		kind Kind
		raw  []byte
		want string
	}{
		{None, resp("HTTP/1.0 200 OK", "text/plain; charset=utf-8", "OK"), "T3"},
		{ArduinoRead, jsonResp(rowN1), "T7"},
		{ArduinoRead, resp("HTTP/1.1 403 Forbidden", "text/plain; charset=utf-8", "Forbidden"), "A1"},
		{ArduinoGetChannel, resp("HTTP/1.1 403 Forbidden", "text/plain; charset=utf-8", "Forbidden"), "A1"},
		{ArduinoRead, jsonResp("[{\"d1\":1,\n\"created\":\"x\"}]\n"), "T6"},
		{ArduinoRead, jsonResp(`[{"d2":1,"d1":2,"created":"x"}]` + "\n"), "R2"},
		{ArduinoRead, jsonResp(`[{"d1":"1","created":"x"}]` + "\n"), "fixed-pattern"},
		{ArduinoGetChannel, jsonResp(`{"ch":70001,"writeKey":"a1b2c3d4e5f60718","x":1}` + "\n"), "ids are strings"},
	}
	for _, b := range bad {
		msgs := Check(b.kind, b.raw, opts)
		if !strings.Contains(strings.Join(msgs, "\n"), b.want) {
			t.Errorf("Check(%v, %q) = %v, want a message mentioning %q", b.kind, b.raw, msgs, b.want)
		}
	}
}
