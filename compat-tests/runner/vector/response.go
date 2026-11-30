// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package vector

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Response is a raw HTTP response as read from the connection.
type Response struct {
	Raw        []byte   // every byte received, interim responses included
	Interim    []string // status lines of 1xx responses, in order
	StatusLine string
	Status     int
	Headers    []Header // final response headers in wire order
	Body       []byte   // bytes after the blank line (until EOF)
	Closed     bool     // the server closed the connection (EOF seen)
	Elapsed    time.Duration
}

// Header is one header line as received.
type Header struct {
	Name, Value string
}

// Get returns the value of the first header named name (case-insensitive).
func (r *Response) Get(name string) (string, bool) {
	for _, h := range r.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value, true
		}
	}
	return "", false
}

// Count returns how many headers named name were received.
func (r *Response) Count(name string) int {
	n := 0
	for _, h := range r.Headers {
		if strings.EqualFold(h.Name, name) {
			n++
		}
	}
	return n
}

// Parse splits raw response bytes into interim responses, the final status
// line, headers and body. Line ends may be CRLF or LF.
func Parse(raw []byte) (*Response, error) {
	r := &Response{Raw: raw}
	rest := raw
	for {
		line, after, ok := cutLine(rest)
		if !ok {
			return r, fmt.Errorf("incomplete status line in %q", truncate(raw))
		}
		code, err := statusCode(line)
		if err != nil {
			return r, err
		}
		// Headers of this (interim or final) response.
		var hdrs []Header
		for {
			var hl string
			hl, after, ok = cutLine(after)
			if !ok {
				return r, fmt.Errorf("incomplete header block in %q", truncate(raw))
			}
			if hl == "" {
				break
			}
			name, value, found := strings.Cut(hl, ":")
			if !found {
				return r, fmt.Errorf("malformed header line %q", hl)
			}
			hdrs = append(hdrs, Header{Name: name, Value: strings.TrimSpace(value)})
		}
		if code >= 100 && code < 200 {
			r.Interim = append(r.Interim, line)
			rest = after
			continue
		}
		r.StatusLine, r.Status, r.Headers, r.Body = line, code, hdrs, after
		return r, nil
	}
}

func cutLine(b []byte) (string, []byte, bool) {
	i := bytes.IndexByte(b, '\n')
	if i < 0 {
		return "", b, false
	}
	line := b[:i]
	line = bytes.TrimSuffix(line, []byte("\r"))
	return string(line), b[i+1:], true
}

func statusCode(line string) (int, error) {
	// "HTTP/x.y NNN reason"
	_, rest, ok := strings.Cut(line, " ")
	if !ok || !strings.HasPrefix(line, "HTTP/") || len(rest) < 3 {
		return 0, fmt.Errorf("malformed status line %q", line)
	}
	code, err := strconv.Atoi(rest[:3])
	if err != nil {
		return 0, fmt.Errorf("malformed status line %q", line)
	}
	return code, nil
}

func truncate(b []byte) []byte {
	if len(b) > 200 {
		return b[:200]
	}
	return b
}
