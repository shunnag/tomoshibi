// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sim

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// StatusLiteral is the text the official Arduino parser searches for to find
// the status code (SPEC T3): anything else is read as status 0.
const StatusLiteral = "HTTP/1.1 "

// DefaultKeyBuffer is the write-key buffer size of the documented
// getchannel() usage (SPEC C-03, Appendix C item 4).
const DefaultKeyBuffer = 20

// stream is the receive side of a client socket after the server has sent
// raw and closed the connection. Reads consume bytes in order. A read that
// needs a byte beyond the end of raw stands for an Arduino Stream call that
// blocks until its timeout expires; it sets waited.
type stream struct {
	b      []byte
	pos    int
	waited bool
}

// find advances past the first occurrence of lit at or after the current
// position. Without a match it consumes everything, sets waited and
// returns false.
func (s *stream) find(lit string) bool {
	i := bytes.Index(s.b[s.pos:], []byte(lit))
	if i < 0 {
		s.pos, s.waited = len(s.b), true
		return false
	}
	s.pos += i + len(lit)
	return true
}

// readUntil returns the bytes before the next term and consumes term. When
// term never arrives it returns the remaining bytes and sets waited.
func (s *stream) readUntil(term byte) string {
	rest := s.b[s.pos:]
	i := bytes.IndexByte(rest, term)
	if i < 0 {
		s.pos, s.waited = len(s.b), true
		return string(rest)
	}
	s.pos += i + 1
	return string(rest[:i])
}

// status searches for StatusLiteral and reads the three digits after it.
func (s *stream) status() int {
	if !s.find(StatusLiteral) {
		return 0
	}
	if len(s.b)-s.pos < 3 {
		s.pos, s.waited = len(s.b), true
		return 0
	}
	n := 0
	for _, c := range s.b[s.pos : s.pos+3] {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	s.pos += 3
	return n
}

// skipHeaders reads lines up to LF until an empty one (a lone CR counts as
// empty): the rest of the status line, the header lines, the blank line.
func (s *stream) skipHeaders() {
	for s.pos < len(s.b) {
		if strings.TrimSuffix(s.readUntil('\n'), "\r") == "" {
			return
		}
	}
}

// rejected consumes the rest of a non-200 reply the way the device calls do
// (header block, then one line up to LF) and reports whether that waited
// for the stream timeout (SPEC A1).
func (s *stream) rejected() bool {
	s.skipHeaders()
	s.readUntil('\n')
	return s.waited
}

// Status returns the status code a constrained client reads from raw: the
// three digits after the first occurrence of StatusLiteral, or 0 when the
// literal is absent or not followed by three digits (SPEC T3).
func Status(raw []byte) int {
	s := &stream{b: raw}
	return s.status()
}

// ReadResult is what the simulated read() call delivers.
type ReadResult struct {
	// Status is the status code as the client reads it (0: no literal).
	Status int
	// Line is the body line handed to the caller (bytes before the first LF
	// after the header block, LF excluded, truncated to the buffer).
	Line string
	// Truncated: the line was longer than the buffer holds (bufLen-1 bytes
	// plus the terminating NUL).
	Truncated bool
	// Waited: no LF followed the line, so the call returns only when the
	// stream timeout expires (SPEC T7, C-17; for a non-200 reply SPEC A1).
	Waited bool
}

// OK reports whether the call succeeded promptly: exact status 200 and a
// line obtained without waiting for the stream timeout.
func (r ReadResult) OK() bool { return r.Status == 200 && !r.Waited }

// Read simulates the official Arduino read() response handling as SPEC
// Appendix C item 3 describes it: status search by literal, header skip to
// the blank line, one line up to LF; exact 200 required for the line to be
// copied into a buffer of bufLen bytes (0 = unlimited). The line is read up
// to LF whatever the status, so a non-200 reply whose body has no LF makes
// the call wait for its stream timeout too (SPEC amendment A1); Line stays
// empty then.
func Read(raw []byte, bufLen int) ReadResult {
	s := &stream{b: raw}
	r := ReadResult{Status: s.status()}
	if r.Status != 200 {
		r.Waited = s.rejected()
		return r
	}
	s.skipHeaders()
	r.Line = s.readUntil('\n')
	r.Waited = s.waited
	if bufLen > 0 && len(r.Line) > bufLen-1 {
		r.Line, r.Truncated = r.Line[:max(bufLen-1, 0)], true
	}
	return r
}

// FixedPattern applies the documented fixed text pattern of Arduino read()
// usage, [{"d1":<v>,"d2":<v>,...,"dN":<v>, to line and returns the N values
// (SPEC R2, Appendix C item 3). Like a scanf-style parse, each value is the
// longest decimal floating-point prefix (sign, digits, fraction, exponent);
// whatever follows the last value is ignored. An error names the first
// field that does not match.
func FixedPattern(line string, n int) ([]float64, error) {
	if n < 1 || n > 8 {
		return nil, fmt.Errorf("sim: field count %d outside 1..8", n)
	}
	rest, ok := strings.CutPrefix(line, "[{")
	if !ok {
		return nil, errors.New("sim: line does not start with [{")
	}
	vals := make([]float64, 0, n)
	for i := 1; i <= n; i++ {
		lit := fmt.Sprintf("\"d%d\":", i)
		if i > 1 {
			lit = "," + lit
		}
		if rest, ok = strings.CutPrefix(rest, lit); !ok {
			return vals, fmt.Errorf("sim: d%d: pattern %q not found at %q", i, lit, clip(rest))
		}
		tok := floatPrefix(strings.TrimLeft(rest, " \t\r\n"))
		if tok == "" {
			return vals, fmt.Errorf("sim: d%d: no number at %q", i, clip(rest))
		}
		v, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			return vals, fmt.Errorf("sim: d%d: %v", i, err)
		}
		vals = append(vals, v)
		rest = strings.TrimLeft(rest, " \t\r\n")[len(tok):]
	}
	return vals, nil
}

// floatPrefix returns the longest prefix of s that reads as a decimal
// floating-point number: [sign] digits [. digits] [e [sign] digits], with at
// least one mantissa digit; an exponent without digits is not consumed.
func floatPrefix(s string) string {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && isDigit(s[i]) {
		i, digits = i+1, digits+1
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && isDigit(s[i]) {
			i, digits = i+1, digits+1
		}
	}
	if digits == 0 {
		return ""
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for k < len(s) && isDigit(s[k]) {
			k++
		}
		if k > j {
			i = k
		}
	}
	return s[:i]
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// ChannelResult is what the simulated getchannel() call delivers.
type ChannelResult struct {
	Status int
	// Line is the body line the substring extraction ran on.
	Line string
	// Ch is the channel id as the client converts it: a numeric parse of
	// the text after "ch":" that stops at the first non-digit.
	Ch int64
	// WriteKey is the key as copied into the caller's buffer.
	WriteKey string
	// Found: both opening patterns were present.
	Found  bool
	Waited bool
}

// OK reports whether the call succeeded promptly (exact 200, both members
// found, no wait for the stream timeout). It does not say that the values
// are right; compare Ch and WriteKey with the expected ones.
func (r ChannelResult) OK() bool { return r.Status == 200 && r.Found && !r.Waited }

const (
	chOpen  = "\"ch\":\""
	keyOpen = "\"writeKey\":\""
	closeQC = "\","
)

// GetChannel simulates the official Arduino getchannel() response handling
// as SPEC C-03 and Appendix C item 4 describe it: status by literal, header
// skip, one line up to LF (whatever the status: a non-200 reply without LF
// waits for the stream timeout, SPEC A1), exact 200 required for the
// extraction; then for "ch":" and
// "writeKey":" the closing quote-comma is searched from the opening match
// onward, and without one the extraction runs to the end of the line. The
// id is converted with a numeric parse that ignores trailing characters;
// the key is copied truncated to keyBufLen-1 bytes (0 = DefaultKeyBuffer).
func GetChannel(raw []byte, keyBufLen int) ChannelResult {
	if keyBufLen <= 0 {
		keyBufLen = DefaultKeyBuffer
	}
	s := &stream{b: raw}
	r := ChannelResult{Status: s.status()}
	if r.Status != 200 {
		r.Waited = s.rejected()
		return r
	}
	s.skipHeaders()
	r.Line = s.readUntil('\n')
	r.Waited = s.waited
	idText, okID := extract(r.Line, chOpen)
	key, okKey := extract(r.Line, keyOpen)
	r.Found = okID && okKey
	r.Ch = leadingInt(idText)
	if len(key) > keyBufLen-1 {
		key = key[:keyBufLen-1]
	}
	r.WriteKey = key
	return r
}

// extract returns the text after the first open, up to the next quote-comma
// or, without one, to the end of line.
func extract(line, open string) (string, bool) {
	i := strings.Index(line, open)
	if i < 0 {
		return "", false
	}
	rest := line[i+len(open):]
	if j := strings.Index(rest, closeQC); j >= 0 {
		return rest[:j], true
	}
	return rest, true
}

// leadingInt is an atol-style conversion: optional leading blanks and sign,
// then decimal digits up to the first other character.
func leadingInt(s string) int64 {
	s = strings.TrimLeft(s, " \t")
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg, s = s[0] == '-', s[1:]
	}
	var n int64
	for i := 0; i < len(s) && isDigit(s[i]); i++ {
		n = n*10 + int64(s[i]-'0')
	}
	if neg {
		return -n
	}
	return n
}

func clip(s string) string {
	if len(s) > 40 {
		return s[:40] + "..."
	}
	return s
}
