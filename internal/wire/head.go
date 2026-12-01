// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"bytes"
	"net/url"
	"strings"

	"github.com/shunnag/tomoshibi/internal/compat"
)

// MaxHeadBytes is the largest request head (request line, header fields and
// the empty line) accepted on a connection (DESIGN 8.2). The first request
// of a connection is measured by the repair; later requests on a kept-alive
// connection by net/http (http.Server.MaxHeaderBytes).
const MaxHeadBytes = 16 << 10

// HeadInfo describes the head of the first request on a connection as the
// client sent it, and what the repair changed before net/http parsed it.
type HeadInfo struct {
	// Proto is the HTTP version in the client's request line ("HTTP/1.0",
	// "HTTP/1.1"); "" when the request line could not be parsed.
	Proto string
	// API reports a target whose path is /api/v2 or below.
	API bool
	// Repaired reports that the bytes handed to net/http differ from the
	// bytes received.
	Repaired bool
	// Upgraded reports an HTTP/1.0 /api/v2 request rewritten to HTTP/1.1,
	// so that the status line is HTTP/1.1 (SPEC T3). Every
	// Transfer-Encoding field is dropped with it: net/http ignores
	// Transfer-Encoding on HTTP/1.0 requests and frames the body by
	// Content-Length, and the upgrade must not change that.
	Upgraded bool
	// HostSet reports that a Host field was injected or replaced (SPEC T2).
	HostSet bool
	// TargetRepaired reports that raw spaces in the request target were
	// percent-encoded or trimmed (SPEC T12a).
	TargetRepaired bool
}

// RepairOptions select the optional repairs.
type RepairOptions struct {
	// RawSpaces percent-encodes raw spaces inside the request target
	// (SPEC T12a). Only for listeners that clients reach directly, never
	// for traffic forwarded by a reverse proxy.
	RawSpaces bool
}

// RepairHead rewrites the request head at the start of b so that net/http
// accepts what SPEC 1.1 requires it to accept, and returns the bytes to
// hand to net/http together with what it found. Bytes after the head are
// returned unchanged. When b holds no complete head, or the request line is
// not "METHOD target HTTP/x.y", b is returned unchanged and net/http
// decides.
//
// Repairs, each applied only when needed (a head that needs none is
// returned byte-identical):
//
//   - empty lines before the request line are dropped (RFC 9112 section 2.2);
//   - with RawSpaces, spaces inside the target are percent-encoded and
//     spaces around it trimmed: the method is the first token, the version
//     the last (SPEC T12a);
//   - for /api/v2 targets: HTTP/1.0 becomes HTTP/1.1 (SPEC T3) and every
//     Expect field (SPEC T18: ignored on HTTP/1.0) and every
//     Transfer-Encoding field (net/http frames an HTTP/1.0 body by
//     Content-Length only) is dropped; on HTTP/1.1
//     an Expect field without the 100-continue token is dropped (net/http
//     would answer 417 itself); a missing, repeated or malformed Host is
//     replaced by one empty Host field (SPEC T2: Host is ignored);
//   - for other targets an HTTP/1.1 request without Host gets an empty
//     Host field (what RFC 9112 section 3.2 asks a client without an
//     authority to send).
//
// A rewritten head uses CRLF line ends; every header line that is kept is
// copied byte for byte.
func RepairHead(b []byte, opt RepairOptions) ([]byte, HeadInfo) {
	var info HeadInfo
	skip := leadingBlank(b)
	end := headEnd(b[skip:], 0)
	if end < 0 {
		return b, info
	}
	head, rest := b[skip:skip+end], b[skip+end:]
	lines := bytes.Split(head, []byte("\n"))
	// lines ends with the empty line and the empty remainder after its LF.
	lines = lines[:len(lines)-2]
	for i := range lines {
		lines[i] = trimCR(lines[i])
	}
	method, target, version, ok := parseRequestLine(lines[0])
	if !ok {
		return b, info
	}
	info.Proto = version
	changed := skip > 0

	t := target
	if strings.Contains(t, " ") {
		if !opt.RawSpaces {
			info.API = isAPITarget(method, strings.TrimSpace(t))
			return b, info
		}
		t = strings.ReplaceAll(strings.Trim(t, " "), " ", "%20")
		if t == "" {
			return b, info
		}
		info.TargetRepaired, changed = true, true
	}
	info.API = isAPITarget(method, t)
	v := version
	if info.API && v == "HTTP/1.0" {
		v = "HTTP/1.1"
		info.Upgraded, changed = true, true
	}

	fields := splitFields(lines[1:])
	needHost := v >= "HTTP/1.1" // versions are "HTTP/d.d" here
	hosts, validHosts := 0, 0
	for _, f := range fields {
		if f.is("Host") {
			hosts++
			if validHost(f.value()) {
				validHosts++
			}
		}
	}
	replaceHost := needHost && (hosts == 0 || info.API && (hosts != 1 || validHosts != 1))
	if replaceHost {
		info.HostSet, changed = true, true
	}
	kept := fields[:0:0]
	for _, f := range fields {
		switch {
		case replaceHost && f.is("Host"):
			continue
		case info.API && f.is("Expect") && (info.Upgraded || !hasToken(f.value(), "100-continue")):
			changed = true
			continue
		case info.Upgraded && f.is("Transfer-Encoding"):
			changed = true
			continue
		}
		kept = append(kept, f)
	}
	if !changed {
		return b, info
	}
	info.Repaired = true
	out := make([]byte, 0, len(b)+len("Host:\r\n")+2*strings.Count(target, " ")+len(lines)+8)
	out = append(out, method...)
	out = append(out, ' ')
	out = append(out, t...)
	out = append(out, ' ')
	out = append(out, v...)
	out = append(out, "\r\n"...)
	for _, f := range kept {
		for _, l := range f.lines {
			out = append(out, l...)
			out = append(out, "\r\n"...)
		}
	}
	if replaceHost {
		// Last, so that it never becomes or absorbs a continuation line.
		out = append(out, "Host:\r\n"...)
	}
	out = append(out, "\r\n"...)
	return append(out, rest...), info
}

// leadingBlank returns the length of the empty lines (LF or CRLF) at the
// start of b.
func leadingBlank(b []byte) int {
	n := 0
	for {
		switch {
		case n < len(b) && b[n] == '\n':
			n++
		case n+1 < len(b) && b[n] == '\r' && b[n+1] == '\n':
			n += 2
		default:
			return n
		}
	}
}

// headEnd returns the length of the request head at the start of b (up to
// and including the empty line that ends the header block), or -1 when b
// holds no complete head. Lines end with LF; one CR before the LF belongs
// to the line end, as net/textproto reads it, so "\n\n", "\n\r\n" and
// "\r\n\r\n" all end a head. The search starts at from (a resumption
// point; 0 scans everything).
func headEnd(b []byte, from int) int {
	for i := max(from, 0); i < len(b); i++ {
		if b[i] != '\n' {
			continue
		}
		j := i + 1
		if j < len(b) && b[j] == '\r' {
			j++
		}
		if j < len(b) && b[j] == '\n' {
			return j + 1
		}
	}
	return -1
}

func trimCR(l []byte) []byte {
	if n := len(l); n > 0 && l[n-1] == '\r' {
		return l[:n-1]
	}
	return l
}

// parseRequestLine splits "METHOD target HTTP/x.y" at the first and the
// last space; the target may itself contain spaces (SPEC T12a).
func parseRequestLine(l []byte) (method, target, version string, ok bool) {
	i := bytes.IndexByte(l, ' ')
	j := bytes.LastIndexByte(l, ' ')
	if i <= 0 || j == i {
		return "", "", "", false
	}
	version = string(l[j+1:])
	if !isVersion(version) {
		return "", "", "", false
	}
	return string(l[:i]), string(l[i+1 : j]), version, true
}

// isVersion reports whether v looks like HTTP/x.y with one digit each.
func isVersion(v string) bool {
	return len(v) == 8 && strings.HasPrefix(v, "HTTP/") &&
		isDigit(v[5]) && v[6] == '.' && isDigit(v[7])
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// field is one header field: its first line and any continuation lines
// (obs-fold, which net/http still accepts).
type field struct {
	lines [][]byte
}

func splitFields(lines [][]byte) []field {
	var fs []field
	for _, l := range lines {
		if len(fs) > 0 && len(l) > 0 && (l[0] == ' ' || l[0] == '\t') {
			fs[len(fs)-1].lines = append(fs[len(fs)-1].lines, l)
			continue
		}
		fs = append(fs, field{lines: [][]byte{l}})
	}
	return fs
}

// is reports whether the field name equals name (ASCII case-insensitive,
// nothing trimmed: "Host :" is not a Host field).
func (f field) is(name string) bool {
	n, _, ok := bytes.Cut(f.lines[0], []byte(":"))
	return ok && strings.EqualFold(string(n), name)
}

// value returns the field value with continuation lines joined by a space.
func (f field) value() string {
	_, v, _ := bytes.Cut(f.lines[0], []byte(":"))
	s := strings.Trim(string(v), " \t")
	for _, c := range f.lines[1:] {
		s += " " + strings.Trim(string(c), " \t")
	}
	return s
}

// validHost reports whether a Host value is made only of bytes that
// net/http accepts in a Host header (letters, digits and
// "!$%&'()*+,-.:;=[]_~"); the empty value is valid.
func validHost(h string) bool {
	for i := 0; i < len(h); i++ {
		c := h[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', isDigit(c):
		case strings.IndexByte("!$%&'()*+,-.:;=[]_~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

// hasToken reports whether the comma- or space-separated list v contains
// token (ASCII case-insensitive), as net/http reads Expect.
func hasToken(v, token string) bool {
	for _, t := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if strings.EqualFold(t, token) {
			return true
		}
	}
	return false
}

// isAPITarget reports whether a raw request target addresses /api/v2. It
// reads the target exactly as net/http does (url.ParseRequestURI, with an
// authority-form CONNECT target read as "http://" + target), so that the
// repair and Dispatch, which looks at the Request.URL.Path net/http
// derived, never disagree: a target net/http cannot parse is not an API
// target (net/http answers it 400 itself).
func isAPITarget(method, t string) bool {
	if method == "CONNECT" && !strings.HasPrefix(t, "/") {
		t = "http://" + t
	}
	u, err := url.ParseRequestURI(t)
	return err == nil && IsAPIPath(u.Path)
}

// IsAPIPath reports whether a decoded request path is answered by the
// /api/v2 handlers: /api/v2 or below, also behind a run of leading slashes
// ("//api/v2/...", which a base URL ending in "/" produces). Such paths are
// dispatched before any http.ServeMux, which would redirect them while
// cleaning the path (SPEC T1); internal/compat answers the ones that match
// no route with 404 (T16).
func IsAPIPath(p string) bool {
	if compat.IsAPIPath(p) {
		return true
	}
	return strings.HasPrefix(p, "//") && compat.IsAPIPath("/"+strings.TrimLeft(p, "/"))
}
