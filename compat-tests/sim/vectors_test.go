// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sim

import (
	"strconv"
	"strings"
	"testing"

	"github.com/shunnag/tomoshibi/compat-tests/runner/vector"
)

// TestVectorBodies feeds the exact 200 bodies that the vectors expect for
// read and getchannel requests through the device simulators: whatever the
// server returns once it passes those vectors must also be readable by a
// constrained client.
func TestVectorBodies(t *testing.T) {
	vs, err := vector.LoadDir("../vectors")
	if err != nil {
		t.Fatal(err)
	}
	checked := map[Kind]int{}
	for _, v := range vs {
		opts := DefaultOptions()
		if v.Given != nil {
			if on, ok := v.Given.Settings["compat.trailing_newline"].(bool); ok {
				opts.TrailingNewline = on
			}
		}
		for i, s := range v.Steps {
			e := s.Expect
			if e.Body == nil || !(e.Status == 200 || strings.HasPrefix(e.StatusLine, "HTTP/1.1 200 ")) {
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
			raw := []byte("HTTP/1.1 200 OK\r\nAccess-Control-Allow-Origin: *\r\nConnection: close\r\nContent-Length: " +
				strconv.Itoa(len(*e.Body)) + "\r\nContent-Type: " + ct + "\r\n\r\n" + *e.Body)
			checked[kind]++
			for _, m := range Check(kind, raw, opts) {
				t.Errorf("%s step %d (%s): %s", v.ID, i+1, kind, m)
			}
		}
	}
	if checked[ArduinoRead] == 0 || checked[ArduinoGetChannel] == 0 {
		t.Fatalf("expected vector bodies for both kinds, checked %v", checked)
	}
	t.Logf("checked %d read and %d getchannel bodies", checked[ArduinoRead], checked[ArduinoGetChannel])
}
