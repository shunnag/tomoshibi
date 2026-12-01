// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package vector

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ForbiddenHeaders may never appear on an /api/v2 response
// (SPEC T4, T5, T15; DESIGN 8.3).
var ForbiddenHeaders = []string{
	"Transfer-Encoding", "Content-Encoding", "Location", "Set-Cookie",
	"Server", "X-Powered-By", "Strict-Transport-Security", "Access-Control-Allow-Credentials",
}

// CheckTransport checks the invariants every /api/v2 response must satisfy
// whatever the request was (SPEC 1.1 T3, T4, T5, T9 and T15). A 204 is the
// one exception to "Content-Length on every response": SPEC T10 as amended
// in M1 follows RFC 9110 section 8.6, so a 204 must carry no Content-Length
// and no body.
func CheckTransport(r *Response) []string {
	var errs []string
	if !strings.HasPrefix(r.StatusLine, "HTTP/1.1 ") {
		errs = append(errs, fmt.Sprintf("T3: status line %q does not start with \"HTTP/1.1 \"", r.StatusLine))
	}
	cl, ok := r.Get("Content-Length")
	switch {
	case r.Status == 204:
		if ok {
			errs = append(errs, fmt.Sprintf("T10: Content-Length %q on a 204 response", cl))
		}
		if len(r.Body) > 0 {
			errs = append(errs, fmt.Sprintf("T10: %d body bytes after a 204 response", len(r.Body)))
		}
	case !ok:
		errs = append(errs, "T4: no Content-Length header")
	case r.Count("Content-Length") > 1:
		errs = append(errs, "T4: several Content-Length headers")
	default:
		n, err := strconv.Atoi(cl)
		if err != nil || n != len(r.Body) {
			errs = append(errs, fmt.Sprintf("T4: Content-Length %q but %d body bytes received", cl, len(r.Body)))
		}
	}
	for _, h := range ForbiddenHeaders {
		if v, ok := r.Get(h); ok {
			errs = append(errs, fmt.Sprintf("T4/T15: forbidden header %s: %s", h, v))
		}
	}
	if v, _ := r.Get("Connection"); !strings.EqualFold(v, "close") {
		errs = append(errs, fmt.Sprintf("T5: Connection = %q, want close", v))
	}
	if v, _ := r.Get("Access-Control-Allow-Origin"); v != "*" {
		errs = append(errs, fmt.Sprintf("T9: Access-Control-Allow-Origin = %q, want *", v))
	}
	if !r.Closed {
		errs = append(errs, "T5: server did not close the connection after the response")
	}
	return errs
}

// Check evaluates e against r and returns one message per failed assertion.
// With transportOnly, only the transport invariants and the interim-response
// count are checked (used when the target cannot load the pre-state).
func Check(e *Expect, r *Response, transportOnly bool) []string {
	var errs []string
	if !e.SkipTransport {
		errs = append(errs, CheckTransport(r)...)
	}
	if e.Interim100 != nil {
		n := 0
		for _, l := range r.Interim {
			if strings.HasPrefix(l, "HTTP/1.1 100") || strings.HasPrefix(l, "HTTP/1.0 100") {
				n++
			}
		}
		if n != *e.Interim100 {
			errs = append(errs, fmt.Sprintf("interim 100 responses = %d, want %d", n, *e.Interim100))
		}
	}
	if transportOnly {
		return errs
	}
	if e.StatusLine != "" && r.StatusLine != e.StatusLine {
		errs = append(errs, fmt.Sprintf("status line = %q, want %q", r.StatusLine, e.StatusLine))
	}
	if e.Status != 0 && r.Status != e.Status {
		errs = append(errs, fmt.Sprintf("status = %d, want %d", r.Status, e.Status))
	}
	for name, want := range e.Headers {
		got, ok := r.Get(name)
		if !ok {
			errs = append(errs, fmt.Sprintf("header %s missing, want %q", name, want))
		} else if got != want {
			errs = append(errs, fmt.Sprintf("header %s = %q, want %q", name, got, want))
		}
	}
	for _, name := range e.PresentHeaders {
		if _, ok := r.Get(name); !ok {
			errs = append(errs, fmt.Sprintf("header %s missing", name))
		}
	}
	for _, name := range e.AbsentHeaders {
		if v, ok := r.Get(name); ok {
			errs = append(errs, fmt.Sprintf("header %s present (%q), want absent", name, v))
		}
	}
	body := string(r.Body)
	if e.Body != nil && body != *e.Body {
		errs = append(errs, fmt.Sprintf("body = %s, want %s", quoteShort(body), quoteShort(*e.Body)))
	}
	if e.BodyPrefix != "" && !strings.HasPrefix(body, e.BodyPrefix) {
		errs = append(errs, fmt.Sprintf("body %s does not start with %q", quoteShort(body), e.BodyPrefix))
	}
	if e.BodySuffix != "" && !strings.HasSuffix(body, e.BodySuffix) {
		errs = append(errs, fmt.Sprintf("body %s does not end with %q", quoteShort(body), e.BodySuffix))
	}
	for _, s := range e.BodyContains {
		if !strings.Contains(body, s) {
			errs = append(errs, fmt.Sprintf("body %s does not contain %q", quoteShort(body), s))
		}
	}
	for _, s := range e.BodyNotContains {
		if strings.Contains(body, s) {
			errs = append(errs, fmt.Sprintf("body contains %q", s))
		}
	}
	for _, expr := range e.BodyRegex {
		re, err := regexp.Compile(expr)
		if err != nil {
			errs = append(errs, fmt.Sprintf("bad body_regex %q: %v", expr, err))
		} else if !re.MatchString(body) {
			errs = append(errs, fmt.Sprintf("body %s does not match %q", quoteShort(body), expr))
		}
	}
	if e.BodySingleLine {
		trimmed := strings.TrimSuffix(body, "\n")
		if strings.ContainsAny(trimmed, "\r\n") {
			errs = append(errs, "body spans more than one line")
		}
	}
	if e.JSONArrayLen != nil {
		var arr []json.RawMessage
		if err := json.Unmarshal(r.Body, &arr); err != nil {
			errs = append(errs, fmt.Sprintf("body is not a JSON array: %v", err))
		} else if len(arr) != *e.JSONArrayLen {
			errs = append(errs, fmt.Sprintf("JSON array has %d elements, want %d", len(arr), *e.JSONArrayLen))
		}
	}
	return errs
}

func quoteShort(s string) string {
	if len(s) > 160 {
		return strconv.Quote(s[:160]) + "..."
	}
	return strconv.Quote(s)
}
