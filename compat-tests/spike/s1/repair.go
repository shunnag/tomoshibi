// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package s1

import (
	"bytes"
	"io"
	"net"
	"regexp"
	"strings"
	"time"
)

// RepairListener is a prototype of the request-head repair recommended by
// ADR 0001: it reads the head of the first request on each connection and
// rewrites it before net/http parses it:
//
//   - a request line with more than three space-separated tokens whose last
//     token looks like HTTP/x.y gets the spaces inside its target
//     percent-encoded (SPEC T12a);
//   - for /api/v2 targets an HTTP/1.0 version is rewritten to HTTP/1.1 (and
//     an Expect header dropped, T18), so that the status line is HTTP/1.1
//     (T3); the handler always sends Content-Length and Connection: close;
//   - a missing Host header is injected (T2).
//
// It is a measurement tool, not the M1 implementation.
type RepairListener struct {
	net.Listener
	// KeepHTTP10 disables the HTTP/1.0 -> HTTP/1.1 rewrite (used when the
	// response side writes its own status line, configuration D).
	KeepHTTP10 bool
}

// Accept wraps each accepted connection.
func (l RepairListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &repairConn{Conn: c, keep10: l.KeepHTTP10}, nil
}

type repairConn struct {
	net.Conn
	keep10 bool
	done   bool
	buf    []byte
}

const maxHead = 16 << 10

var versionRE = regexp.MustCompile(`^HTTP/[0-9]\.[0-9]$`)

func (c *repairConn) Read(p []byte) (int, error) {
	if !c.done {
		c.done = true
		head, rest, err := readHead(c.Conn)
		switch {
		case err != nil && len(head) == 0:
			return 0, err
		case err != nil:
			c.buf = head // incomplete head: pass through unchanged
		default:
			c.buf = append(repairHead(head, c.keep10), rest...)
		}
	}
	if len(c.buf) > 0 {
		n := copy(p, c.buf)
		c.buf = c.buf[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}

// readHead reads until the end of the header block (CRLFCRLF or LFLF) and
// returns the head and any bytes read beyond it.
func readHead(c net.Conn) (head, rest []byte, err error) {
	var b []byte
	p := make([]byte, 4096)
	_ = c.SetReadDeadline(time.Now().Add(60 * time.Second))
	defer func() { _ = c.SetReadDeadline(time.Time{}) }()
	for len(b) < maxHead {
		n, rerr := c.Read(p)
		b = append(b, p[:n]...)
		if i := bytes.Index(b, []byte("\r\n\r\n")); i >= 0 {
			return b[:i+4], b[i+4:], nil
		}
		if i := bytes.Index(b, []byte("\n\n")); i >= 0 {
			return b[:i+2], b[i+2:], nil
		}
		if rerr != nil {
			return b, nil, rerr
		}
	}
	return b, nil, io.ErrShortBuffer
}

func repairHead(head []byte, keep10 bool) []byte {
	text := strings.ReplaceAll(string(head), "\r\n", "\n")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) == 0 {
		return head
	}
	tok := strings.Split(lines[0], " ")
	if len(tok) < 3 || !versionRE.MatchString(tok[len(tok)-1]) {
		return head
	}
	method, version := tok[0], tok[len(tok)-1]
	target := strings.Join(tok[1:len(tok)-1], "%20")
	path := target
	if i := strings.Index(path, "://"); i >= 0 {
		path = path[i+3:]
		if j := strings.IndexByte(path, '/'); j >= 0 {
			path = path[j:]
		} else {
			path = "/"
		}
	}
	api := path == "/api/v2" || strings.HasPrefix(path, "/api/v2/") || strings.HasPrefix(path, "/api/v2?")
	upgraded := api && version == "HTTP/1.0" && !keep10
	if upgraded {
		version = "HTTP/1.1"
	}
	out := []string{method + " " + target + " " + version}
	hasHost := false
	for _, l := range lines[1:] {
		name, _, _ := strings.Cut(l, ":")
		name = strings.TrimSpace(name)
		if strings.EqualFold(name, "Host") {
			hasHost = true
		}
		if upgraded && strings.EqualFold(name, "Expect") {
			continue
		}
		out = append(out, l)
	}
	if !hasHost && version == "HTTP/1.1" {
		out = append(out, "Host: tomoshibi.invalid")
	}
	return []byte(strings.Join(out, "\r\n") + "\r\n\r\n")
}
