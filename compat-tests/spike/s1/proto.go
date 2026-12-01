// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package s1

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Seen is what the prototype handler observed for one request.
type Seen struct {
	Case       string // value of the X-S1-Case marker header
	Method     string
	RequestURI string
	Path       string
	RawQuery   string
	Proto      string
	Host       string
	BodyLen    int
	BodyErr    string
	At         time.Time
}

// Proto is the stock net/http prototype for /api/v2: it reads the whole
// body, then answers with explicit Content-Type, Content-Length,
// Access-Control-Allow-Origin and Connection: close, never chunked, never
// compressed, never redirected.
type Proto struct {
	// Hijack makes the handler take over the connection and write the whole
	// response itself in one write (configuration D): status line always
	// HTTP/1.1, fixed header order, Content-Length also on 204.
	Hijack bool

	mu   sync.Mutex
	seen []Seen
}

// Seen returns the requests observed since the last Reset.
func (p *Proto) Seen() []Seen {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Seen(nil), p.seen...)
}

// SeenCase returns the requests observed for one case marker.
func (p *Proto) SeenCase(id string) []Seen {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []Seen
	for _, s := range p.seen {
		if s.Case == id {
			out = append(out, s)
		}
	}
	return out
}

// Reset clears the observations.
func (p *Proto) Reset() {
	p.mu.Lock()
	p.seen = nil
	p.mu.Unlock()
}

// ServeHTTP implements http.Handler.
func (p *Proto) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20+1))
	s := Seen{Case: r.Header.Get("X-S1-Case"), Method: r.Method, RequestURI: r.RequestURI, Path: r.URL.Path, RawQuery: r.URL.RawQuery,
		Proto: r.Proto, Host: r.Host, BodyLen: len(body), At: time.Now()}
	if err != nil {
		s.BodyErr = err.Error()
	}
	p.mu.Lock()
	p.seen = append(p.seen, s)
	p.mu.Unlock()

	status, ctype, out := http.StatusOK, "text/plain; charset=utf-8", []byte("OK")
	h := w.Header()
	switch {
	case r.Method == http.MethodOptions:
		status, out = http.StatusNoContent, nil
		h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Content-Type")
		h.Set("Access-Control-Max-Age", "86400")
	case r.Method == http.MethodGet && strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/data"):
		ctype = "application/json; charset=utf-8"
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		out = rows(n)
	case r.Method == http.MethodGet:
		ctype = "application/json; charset=utf-8"
		out = []byte("{\"writeKey\":\"a1b2c3d4e5f60718\",\"ch\":\"70001\"}\n")
	}
	if p.Hijack {
		p.writeRaw(w, status, ctype, out)
		return
	}
	if status != http.StatusNoContent {
		h.Set("Content-Type", ctype)
	}
	h.Set("Content-Length", strconv.Itoa(len(out)))
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Connection", "close")
	w.WriteHeader(status)
	_, _ = w.Write(out)
}

// writeRaw hijacks the connection and writes the response bytes itself:
// one buffer, one write, then a half-close and a short drain before closing.
func (p *Proto) writeRaw(w http.ResponseWriter, status int, ctype string, out []byte) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "no hijack", http.StatusInternalServerError)
		return
	}
	extra := w.Header()
	conn, _, err := hj.Hijack()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	var b strings.Builder
	fmt.Fprintf(&b, "HTTP/1.1 %d %s\r\n", status, http.StatusText(status))
	if status != http.StatusNoContent {
		fmt.Fprintf(&b, "Content-Type: %s\r\n", ctype)
	}
	fmt.Fprintf(&b, "Content-Length: %d\r\nAccess-Control-Allow-Origin: *\r\n", len(out))
	for _, k := range []string{"Access-Control-Allow-Methods", "Access-Control-Allow-Headers", "Access-Control-Max-Age"} {
		if v := extra.Get(k); v != "" {
			fmt.Fprintf(&b, "%s: %s\r\n", k, v)
		}
	}
	fmt.Fprintf(&b, "Connection: close\r\nDate: %s\r\n\r\n", time.Now().UTC().Format(http.TimeFormat))
	b.Write(out)
	_, _ = conn.Write([]byte(b.String()))
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _ = io.Copy(io.Discard, conn)
}

// rows returns a synthetic newest-first read body with n rows (n <= 0: none).
func rows(n int) []byte {
	if n > 3000 {
		n = 3000
	}
	var b strings.Builder
	b.WriteByte('[')
	base := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	for i := n - 1; i >= 0; i-- {
		if i != n-1 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "{\"d1\":%d,\"created\":\"%s\"}", i, base.Add(time.Duration(i)*time.Second).Format("2006-01-02T15:04:05.000Z"))
	}
	b.WriteString("]\n")
	return []byte(b.String())
}

// PrefixDispatch routes every target whose path starts with /api/v2 to api
// before any http.ServeMux sees it (ServeMux cleans paths with a redirect).
func PrefixDispatch(api http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2" || strings.HasPrefix(r.URL.Path, "/api/v2/") {
			api.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}
