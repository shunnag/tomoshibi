// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Kind is the device call whose response handling is simulated.
type Kind int

// Kinds.
const (
	// None: no device simulator applies beyond the status search.
	None Kind = iota
	// ArduinoRead: GET /api/v2/channels/<ch>/data.
	ArduinoRead
	// ArduinoGetChannel: GET /api/v2/channels/?userKey=..&devKey=..[&level=1].
	ArduinoGetChannel
)

func (k Kind) String() string {
	switch k {
	case ArduinoRead:
		return "arduino-read"
	case ArduinoGetChannel:
		return "arduino-getchannel"
	}
	return "none"
}

// Classify maps a request line ("GET /api/v2/... HTTP/1.1") to the device
// call it stands for. Origin-form and absolute-form targets are accepted.
func Classify(requestLine string) Kind {
	f := strings.Fields(requestLine)
	if len(f) < 2 || f[0] != "GET" {
		return None
	}
	target := f[1]
	if i := strings.Index(target, "://"); i >= 0 {
		rest := target[i+3:]
		j := strings.IndexByte(rest, '/')
		if j < 0 {
			return None
		}
		target = rest[j:]
	}
	path, query, _ := strings.Cut(target, "?")
	path = strings.TrimSuffix(path, "/")
	if path == "/api/v2/channels" {
		for _, kv := range strings.Split(query, "&") {
			if strings.HasPrefix(kv, "devKey=") {
				return ArduinoGetChannel
			}
		}
		return None
	}
	if rest, ok := strings.CutPrefix(path, "/api/v2/channels/"); ok {
		if id, tail, _ := strings.Cut(rest, "/"); tail == "data" && id != "" && strings.Trim(id, "0123456789") == "" {
			return ArduinoRead
		}
	}
	return None
}

// Options tune Check.
type Options struct {
	// TrailingNewline is the server setting compat.trailing_newline (SPEC
	// T7 and A1, default on). When set, a device must obtain its body line,
	// and get through a non-200 reply, without waiting for the stream
	// timeout.
	TrailingNewline bool
	// KeyBuffer is the getchannel write-key buffer size (0 = 20).
	KeyBuffer int
}

// DefaultOptions are the server defaults (trailing newline on, 20-byte key
// buffer).
func DefaultOptions() Options { return Options{TrailingNewline: true, KeyBuffer: DefaultKeyBuffer} }

// Check feeds one complete raw response (as received until the server
// closed the connection) through the simulator of kind and returns one
// message per problem a device would have; nil means the device reads it
// as intended. Every response is checked for the status search (SPEC T3);
// 200 responses of ArduinoRead and ArduinoGetChannel are also parsed the
// device way and compared with a JSON decode of the same body, and their
// non-200 responses must not make the call wait for its stream timeout
// when TrailingNewline is set (SPEC A1).
func Check(kind Kind, raw []byte, o Options) []string {
	var msgs []string
	want, body, err := splitResponse(raw)
	if err != nil {
		return []string{"sim: " + err.Error()}
	}
	got := Status(raw)
	if got != want {
		msgs = append(msgs, fmt.Sprintf("sim: the Arduino status search reads %d, the status line says %d (T3)", got, want))
	}
	if want != 200 {
		if got == want && o.TrailingNewline {
			msgs = append(msgs, checkRejected(kind, raw)...)
		}
		return msgs
	}
	switch kind {
	case ArduinoRead:
		msgs = append(msgs, checkRead(raw, body, o)...)
	case ArduinoGetChannel:
		msgs = append(msgs, checkGetChannel(raw, body, o)...)
	}
	return msgs
}

func checkRead(raw, body []byte, o Options) []string {
	var msgs []string
	r := Read(raw, 0)
	if r.Waited && o.TrailingNewline {
		msgs = append(msgs, "sim: read(): no LF after the body; the call would wait for its stream timeout (T7)")
	}
	if line := strings.TrimSuffix(string(body), "\n"); r.Line != line {
		msgs = append(msgs, fmt.Sprintf("sim: read(): the first line is not the whole body (T6): got %d of %d bytes", len(r.Line), len(line)))
	}
	rows, err := orderedArray([]byte(r.Line))
	if err != nil {
		return append(msgs, "sim: read(): line is not a JSON array: "+err.Error())
	}
	if len(rows) == 0 {
		return msgs
	}
	first := rows[0]
	n := 0
	for n < len(first) && first[n].key == "d"+strconv.Itoa(n+1) {
		n++
	}
	if n == 0 {
		if _, has := lookup(first, "d1"); has {
			msgs = append(msgs, "sim: read(): the newest row does not start with d1 (R2); the fixed-pattern parse fails")
		}
		return msgs
	}
	vals, err := FixedPattern(r.Line, n)
	if err != nil {
		return append(msgs, "sim: read(): fixed-pattern parse: "+err.Error())
	}
	for i, v := range vals {
		var want float64
		if err := json.Unmarshal(first[i].val, &want); err != nil {
			msgs = append(msgs, fmt.Sprintf("sim: read(): d%d is not a JSON number (R3): %s", i+1, first[i].val))
			continue
		}
		if v != want {
			msgs = append(msgs, fmt.Sprintf("sim: read(): fixed-pattern d%d = %v, JSON says %v", i+1, v, want))
		}
	}
	return msgs
}

// checkRejected reports a non-200 reply that the device call can only
// finish by waiting for its stream timeout (no LF after the body, SPEC A1).
func checkRejected(kind Kind, raw []byte) []string {
	switch kind {
	case ArduinoRead:
		if Read(raw, 0).Waited {
			return []string{"sim: read(): no LF after the error body; the call would wait for its stream timeout (A1)"}
		}
	case ArduinoGetChannel:
		if GetChannel(raw, 0).Waited {
			return []string{"sim: getchannel(): no LF after the error body; the call would wait for its stream timeout (A1)"}
		}
	}
	return nil
}

func checkGetChannel(raw, body []byte, o Options) []string {
	var msgs []string
	buf := o.KeyBuffer
	if buf <= 0 {
		buf = DefaultKeyBuffer
	}
	r := GetChannel(raw, buf)
	if r.Waited && o.TrailingNewline {
		msgs = append(msgs, "sim: getchannel(): no LF after the body; the call would wait for its stream timeout (T7)")
	}
	obj, err := orderedObject(bytes.TrimSuffix(body, []byte("\n")))
	if err != nil {
		return append(msgs, "sim: getchannel(): body is not one JSON object: "+err.Error())
	}
	var ch, key string
	if v, ok := lookup(obj, "ch"); !ok || json.Unmarshal(v, &ch) != nil {
		msgs = append(msgs, "sim: getchannel(): no string member ch (1.2: ids are strings)")
	}
	if v, ok := lookup(obj, "writeKey"); !ok || json.Unmarshal(v, &key) != nil {
		msgs = append(msgs, "sim: getchannel(): no string member writeKey")
	}
	if !r.Found {
		return append(msgs, "sim: getchannel(): \"ch\":\" or \"writeKey\":\" not found in the first line")
	}
	if id, err := strconv.ParseInt(ch, 10, 64); err == nil && r.Ch != id {
		msgs = append(msgs, fmt.Sprintf("sim: getchannel(): device reads channel %d, JSON says %s", r.Ch, ch))
	}
	if key != "" && r.WriteKey != key {
		msgs = append(msgs, fmt.Sprintf("sim: getchannel(): device reads write key %q with a %d-byte buffer, JSON says %q (C-03)", r.WriteKey, buf, key))
	}
	return msgs
}

// splitResponse returns the final status code (from the first line, which
// must look like "HTTP/x.y NNN") and the body after the blank line.
func splitResponse(raw []byte) (int, []byte, error) {
	line, _, ok := bytes.Cut(raw, []byte("\n"))
	if !ok {
		return 0, nil, fmt.Errorf("incomplete status line %q", clip(string(raw)))
	}
	f := strings.Fields(string(line))
	if len(f) < 2 || !strings.HasPrefix(f[0], "HTTP/") {
		return 0, nil, fmt.Errorf("malformed status line %q", clip(string(line)))
	}
	code, err := strconv.Atoi(f[1])
	if err != nil {
		return 0, nil, fmt.Errorf("malformed status line %q", clip(string(line)))
	}
	_, body, found := bytes.Cut(raw, []byte("\r\n\r\n"))
	if !found {
		_, body, _ = bytes.Cut(raw, []byte("\n\n"))
	}
	return code, body, nil
}

// member is one name/value pair of a JSON object, in wire order.
type member struct {
	key string
	val json.RawMessage
}

func lookup(obj []member, key string) (json.RawMessage, bool) {
	for _, m := range obj {
		if m.key == key {
			return m.val, true
		}
	}
	return nil, false
}

// orderedObject decodes one JSON object keeping member order.
func orderedObject(b []byte) ([]member, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	obj, err := readObject(dec)
	if err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("trailing data after the object")
	}
	return obj, nil
}

// orderedArray decodes a JSON array of objects keeping member order.
func orderedArray(b []byte) ([][]member, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return nil, fmt.Errorf("not an array")
	}
	var rows [][]member
	for dec.More() {
		obj, err := readObject(dec)
		if err != nil {
			return nil, err
		}
		rows = append(rows, obj)
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return rows, nil
}

func readObject(dec *json.Decoder) ([]member, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("not an object")
	}
	var obj []member
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		obj = append(obj, member{key: key, val: v})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return obj, nil
}
