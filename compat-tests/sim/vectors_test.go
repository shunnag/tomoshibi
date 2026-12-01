// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sim

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/shunnag/tomoshibi/compat-tests/runner/vector"
)

// TestVectorBodies feeds the exact bodies that the vectors expect for read
// and getchannel requests through the device simulators: whatever the
// server returns once it passes those vectors must also be readable by a
// constrained client, and its error replies must not stall the call
// (SPEC A1).
func TestVectorBodies(t *testing.T) {
	vs, err := vector.LoadDir("../vectors")
	if err != nil {
		t.Fatal(err)
	}
	checked := map[Kind]int{}
	rejected := 0
	for _, v := range vs {
		opts := DefaultOptions()
		if v.Given != nil {
			if on, ok := v.Given.Settings["compat.trailing_newline"].(bool); ok {
				opts.TrailingNewline = on
			}
		}
		for i, s := range v.Steps {
			e := s.Expect
			if e.Body == nil {
				continue
			}
			status := e.Status
			if f := strings.Fields(e.StatusLine); status == 0 && len(f) >= 2 {
				status, _ = strconv.Atoi(f[1])
			}
			if status == 0 {
				continue
			}
			line := s.Request.Line
			if line == "" {
				line, _, _ = strings.Cut(s.Request.Raw, "\n")
			}
			kind := Classify(line)
			if kind == None {
				continue
			}
			ct := e.Headers["Content-Type"]
			if ct == "" {
				ct = "application/json; charset=utf-8"
			}
			raw := []byte("HTTP/1.1 " + strconv.Itoa(status) + " " + http.StatusText(status) +
				"\r\nAccess-Control-Allow-Origin: *\r\nConnection: close\r\nContent-Length: " +
				strconv.Itoa(len(*e.Body)) + "\r\nContent-Type: " + ct + "\r\n\r\n" + *e.Body)
			if status != 200 {
				rejected++
			}
			checked[kind]++
			for _, m := range Check(kind, raw, opts) {
				t.Errorf("%s step %d (%s): %s", v.ID, i+1, kind, m)
			}
		}
	}
	if checked[ArduinoRead] == 0 || checked[ArduinoGetChannel] == 0 || rejected == 0 {
		t.Fatalf("expected vector bodies for both kinds and error replies, checked %v, %d errors", checked, rejected)
	}
	t.Logf("checked %d read and %d getchannel bodies (%d error replies)", checked[ArduinoRead], checked[ArduinoGetChannel], rejected)
}
