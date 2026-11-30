// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package s1

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/compat-tests/runner/vector"
)

var (
	longPause = flag.Bool("s1.long", false, "include the 10 s mid-body pause of Appendix C item 15")
	outFile   = flag.String("s1.out", "", "write the results table (Markdown) to this file")
)

// Case is one transport-level case of the spike.
type Case struct {
	ID      string
	Source  string // vector id or "spike"
	Rule    string // SPEC rule the case exercises
	Clients string // which Appendix B client depends on it ("none observed" if none)
	Req     vector.Request
}

// Obs is what one server configuration did with one case.
type Obs struct {
	StatusLine string
	Reached    bool // the handler ran
	BodySeen   int
	Interim    int
	Writes     int64
	Headers    []vector.Header
	Body       string
	Transport  []string
	Err        string
}

func (o Obs) cell() string {
	if o.Err != "" && o.StatusLine == "" {
		return "no response: " + o.Err
	}
	s := o.StatusLine
	if !o.Reached {
		s += "; handler not reached"
	}
	if loc := hdr(o.Headers, "Location"); loc != "" {
		s += "; Location: " + loc
	}
	if o.Interim > 0 {
		s += fmt.Sprintf("; %d interim 100", o.Interim)
	}
	if len(o.Transport) == 0 {
		return "pass (" + s + ")"
	}
	return "FAIL (" + s + "): " + strings.Join(shorten(o.Transport), "; ")
}

func shorten(msgs []string) []string {
	out := make([]string, 0, len(msgs))
	seen := map[string]bool{}
	for _, m := range msgs {
		switch {
		case strings.HasPrefix(m, "T4/T15: forbidden header"):
			m = "T15 " + strings.TrimPrefix(m, "T4/T15: forbidden header ")
		case strings.HasPrefix(m, "T5: server did not close"):
			m = "T5 no close"
		case strings.HasPrefix(m, "T5"):
			m = "T5 no Connection: close"
		case strings.HasPrefix(m, "T4: no Content-Length"):
			m = "T4 no Content-Length"
		default:
			if i := strings.Index(m, ":"); i > 0 && i < 6 {
				m = m[:i]
			}
		}
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

func hdr(h []vector.Header, name string) string {
	for _, x := range h {
		if strings.EqualFold(x.Name, name) {
			return x.Value
		}
	}
	return ""
}

// server is one configuration under test.
type server struct {
	name   string
	proto  *Proto
	addr   string
	writes sync.Map // remote addr -> *int64
	srv    *http.Server
}

type countConn struct {
	net.Conn
	n *int64
}

func (c countConn) Write(p []byte) (int, error) {
	atomic.AddInt64(c.n, 1)
	return c.Conn.Write(p)
}

type countListener struct {
	net.Listener
	s *server
}

func (l countListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	n := new(int64)
	l.s.writes.Store(c.RemoteAddr().String(), n)
	return countConn{Conn: c, n: n}, nil
}

type config struct {
	name                        string
	mux, repair, keep10, hijack bool
}

func start(t *testing.T, cfg config) *server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	s := &server{name: cfg.name, proto: &Proto{Hijack: cfg.hijack}, addr: ln.Addr().String()}
	h := PrefixDispatch(s.proto)
	if cfg.mux {
		m := http.NewServeMux()
		m.Handle("/api/v2/", s.proto)
		h = m
	}
	var l net.Listener = countListener{Listener: ln, s: s}
	if cfg.repair {
		l = RepairListener{Listener: l, KeepHTTP10: cfg.keep10}
	}
	s.srv = &http.Server{Handler: h, ReadHeaderTimeout: 60 * time.Second, ReadTimeout: 60 * time.Second,
		ErrorLog: nil}
	go func() { _ = s.srv.Serve(l) }()
	t.Cleanup(func() { _ = s.srv.Shutdown(context.Background()) })
	return s
}

// withMarker returns a copy of r carrying the header X-S1-Case so that the
// handler observations of concurrently running cases can be told apart.
func withMarker(r vector.Request, id string) vector.Request {
	m := "X-S1-Case: " + id
	if r.Raw != "" {
		eol := "\r\n"
		if !strings.Contains(r.Raw, eol) {
			eol = "\n"
		}
		line, rest, _ := strings.Cut(r.Raw, eol)
		r.Raw = line + eol + m + eol + rest
		return r
	}
	r.Headers = append(append([]string(nil), r.Headers...), m)
	return r
}

func (s *server) run(c Case) Obs {
	req := withMarker(c.Req, c.ID)
	conn, err := net.Dial("tcp", s.addr)
	if err != nil {
		return Obs{Err: err.Error()}
	}
	defer func() { _ = conn.Close() }()
	timeout := 5 * time.Second
	if *longPause {
		timeout = 20 * time.Second
	}
	resp, err := vector.Exchange(conn, &req, timeout)
	o := Obs{}
	if err != nil {
		o.Err = err.Error()
	}
	if resp != nil {
		o.StatusLine, o.Headers, o.Body = resp.StatusLine, resp.Headers, string(resp.Body)
		for _, l := range resp.Interim {
			if strings.Contains(l, " 100 ") {
				o.Interim++
			}
		}
		if resp.StatusLine != "" {
			o.Transport = vector.CheckTransport(resp)
		}
	}
	seen := s.proto.SeenCase(c.ID)
	o.Reached = len(seen) > 0
	if o.Reached {
		o.BodySeen = seen[0].BodyLen
	}
	if v, ok := s.writes.Load(conn.LocalAddr().String()); ok {
		o.Writes = atomic.LoadInt64(v.(*int64))
	}
	return o
}

func loadTransportVectors(t *testing.T) []Case {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	vs, err := vector.LoadDir(filepath.Join(filepath.Dir(file), "..", "..", "vectors"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []Case
	for _, v := range vs {
		if !v.HasTag("transport") {
			continue
		}
		cases = append(cases, Case{ID: v.ID, Source: "vector", Rule: strings.Join(v.Spec, " "),
			Clients: vectorClients[v.ID], Req: v.Steps[0].Request})
	}
	return cases
}

// vectorClients records, per transport vector, the Appendix B client that
// depends on the behaviour (SPEC Appendix B.1 rows).
var vectorClients = map[string]string{
	"c01-arduino-send":         "B.1 official Arduino library v0.0.3..v1.0.5 (group A)",
	"c02-host-ip-literal":      "B.1 Arduino <= v0.0.2, Node 0.1.x, Node-RED node, Java client (group B)",
	"c02-host-with-port":       "none observed in B.1 (T2 lists the form)",
	"c02-http10-no-host":       "B.1 webhook-style senders: \"HTTP/1.0 and odd header casing occur\"",
	"c02-http10-with-host":     "B.1 webhook-style senders: \"HTTP/1.0 and odd header casing occur\"",
	"c02-http11-no-host":       "none observed (B.1 reports missing Host only with HTTP/1.0)",
	"c02-lowercase-headers":    "B.1 webhook-style senders (odd header casing)",
	"c02-bare-lf":              "none observed",
	"c02-absolute-form-target": "none observed",
	"c02-slow-segmented-body":  "B.1 Arduino library (30 ms pauses), LTE/modem ports (slower)",
	"c02-expect-100-continue":  "B.1 webhook-style senders using shell + curl (generic tools only)",
	"c02-chunked-request-body": "none observed",
	"c21-raw-space-in-target":  "B.1 official Python/MicroPython module, start/end reads (inferred, T12a)",
}

func spikeCases() []Case {
	pause := int64(1500)
	if *longPause {
		pause = 10000
	}
	body := `{"writeKey":"a1b2c3d4e5f60718","d1":"1"}`
	post := func(target string, extra ...string) vector.Request {
		return vector.Request{Line: "POST " + target + " HTTP/1.1",
			Headers: append([]string{"Host: ambidata.io", "Content-Length: {len}", "Content-Type: application/json"}, extra...), Body: body}
	}
	get := func(target string, extra ...string) vector.Request {
		return vector.Request{Line: "GET " + target + " HTTP/1.1", Headers: append([]string{"Host: ambidata.io"}, extra...)}
	}
	return []Case{
		{ID: "s1-options-preflight", Rule: "T10", Clients: "B.1 JS library 1.0.x in browsers (preflight; browsers do not need Content-Length on 204)",
			Req: vector.Request{Line: "OPTIONS /api/v2/channels/70001/data HTTP/1.1", Headers: []string{"Host: ambidata.io", "Origin: http://example.invalid", "Access-Control-Request-Method: POST"}}},
		{ID: "s1-read-3000-rows", Rule: "T4", Clients: "B.1 Arduino read() n=3000; parsers read to LF, no client needs a single write",
			Req: get("/api/v2/channels/70001/data?readKey=f0e1d2c3b4a59687&n=3000")},
		{ID: "s1-servemux-double-slash", Rule: "T1", Clients: "none observed (plausible after a user-edited base URL ending in /, B.2 source-level options)",
			Req: post("//api/v2/channels/70001/data")},
		{ID: "s1-servemux-dot-segment", Rule: "T1", Clients: "none observed",
			Req: post("/api/v2/channels/70001/./data")},
		{ID: "s1-servemux-bare-prefix", Rule: "T1 T16", Clients: "none observed",
			Req: get("/api/v2")},
		{ID: "s1-post-without-content-length", Rule: "T17", Clients: "none observed",
			Req: vector.Request{Line: "POST /api/v2/channels/70001/data HTTP/1.1", Headers: []string{"Host: ambidata.io", "Content-Type: application/json"}}},
		{ID: "s1-mid-body-pause", Rule: "T17 C.15", Clients: "B.1 LTE / modem ports (slow senders)",
			Req: func() vector.Request {
				r := post("/api/v2/channels/70001/data")
				r.Writes = []vector.Write{{Len: "head", PauseAfterMs: 30}, {Len: "10", PauseAfterMs: pause}, {Len: "rest"}}
				return r
			}()},
		{ID: "s1-expect-100-http10", Rule: "T18", Clients: "none observed",
			Req: vector.Request{Line: "POST /api/v2/channels/70001/data HTTP/1.0", Headers: []string{"Content-Length: {len}", "Expect: 100-continue"}, Body: body, WaitForContinue: true}},
		{ID: "s1-trailing-bytes-after-body", Rule: "DESIGN 8.3 lingering close", Clients: "none observed",
			Req: vector.Request{Raw: "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: ambidata.io\r\nContent-Length: 41\r\n\r\n" + body + "\r\n\r\n"}},
		{ID: "s1-raw-percent-plus-colon-query", Rule: "T12", Clients: "B.1 Arduino getchannel (device keys inserted unencoded)",
			Req: get("/api/v2/channels/?userKey=0a1b2c3d4e5f607182&devKey=ab+c%d:EE&level=1")},
		{ID: "s1-accept-encoding-gzip", Rule: "T4", Clients: "B.1 JS library 1.0.x / browsers send Accept-Encoding",
			Req: get("/api/v2/channels/70001/data?readKey=f0e1d2c3b4a59687&n=100", "Accept-Encoding: gzip, deflate, br")},
		{ID: "s1-absolute-form-without-host", Rule: "T2", Clients: "none observed",
			Req: vector.Request{Line: "POST http://ambidata.io/api/v2/channels/70001/data HTTP/1.1", Headers: []string{"Content-Length: {len}"}, Body: body}},
	}
}

func TestS1(t *testing.T) {
	if testing.Short() {
		t.Skip("spike measurement skipped in -short mode")
	}
	cases := append(loadTransportVectors(t), spikeCases()...)
	servers := []*server{
		start(t, config{name: "A", mux: true}),
		start(t, config{name: "B"}),
		start(t, config{name: "C", repair: true}),
		start(t, config{name: "D", repair: true, keep10: true, hijack: true}),
	}
	results := make([][]Obs, len(cases))
	for i := range cases {
		results[i] = make([]Obs, len(servers))
	}
	var wg sync.WaitGroup
	for j, s := range servers {
		for i := range cases {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i][j] = s.run(cases[i])
			}()
		}
	}
	wg.Wait()

	var b strings.Builder
	fmt.Fprintf(&b, "Measured with %s on %s/%s. Cell = result of the transport invariants of SPEC 1.1 (status line HTTP/1.1, Content-Length framing, no forbidden header, Connection: close, ACAO *, server close).\n\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	b.WriteString("Configurations: A = stock http.Server, /api/v2/ mounted on an http.ServeMux; B = stock http.Server, /api/v2 dispatched by path prefix before any mux; C = B behind the head-repair listener prototype (RepairListener); D = C without the HTTP/1.0 version rewrite, the handler hijacking the connection and writing the response bytes itself.\n\n")
	b.WriteString("| Case | Rule | A: stock + ServeMux | B: stock, prefix dispatch | C: B + head repair | D: C + hijacked writer | Client that depends on it (Appendix B) |\n|---|---|---|---|---|---|---|\n")
	for i, c := range cases {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", c.ID, c.Rule,
			esc(results[i][0].cell()), esc(results[i][1].cell()), esc(results[i][2].cell()), esc(results[i][3].cell()), esc(c.Clients))
	}
	b.WriteString("\nDetails (configuration B unless noted):\n\n")
	for i, c := range cases {
		o := results[i][1]
		names := make([]string, 0, len(o.Headers))
		for _, h := range o.Headers {
			names = append(names, h.Name)
		}
		body := o.Body
		if len(body) > 60 {
			body = body[:60] + "..."
		}
		fmt.Fprintf(&b, "- %s: handler reached=%v, body bytes seen by handler=%d, server writes=%d (D: %d), header order=[%s], body=%q", c.ID, o.Reached, o.BodySeen, o.Writes, results[i][3].Writes, strings.Join(names, ", "), body)
		if c.ID == "s1-servemux-double-slash" || c.ID == "s1-servemux-dot-segment" || c.ID == "s1-servemux-bare-prefix" {
			fmt.Fprintf(&b, "; A: %s", results[i][0].StatusLine)
		}
		b.WriteString("\n")
	}
	t.Log("\n" + b.String())
	if *outFile != "" {
		if err := os.WriteFile(*outFile, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	checkKnown(t, cases, results)
}

func esc(s string) string { return strings.ReplaceAll(s, "|", "\\|") }

// knownFailures lists, per case, the configurations (A-D) in which the
// transport invariants failed when ADR 0001 was written. Any change means
// net/http or the prototypes behave differently: re-run the spike and update
// the ADR before changing this table.
var knownFailures = map[string]string{
	"c02-http10-no-host":            "AB",
	"c02-http10-with-host":          "AB",
	"s1-expect-100-http10":          "AB",
	"c02-http11-no-host":            "AB",
	"c21-raw-space-in-target":       "AB",
	"s1-absolute-form-without-host": "AB",
	"s1-options-preflight":          "D", // SPEC T10 amended in M1: a 204 carries no Content-Length; D sends one
	"s1-servemux-double-slash":      "ABCD",
	"s1-servemux-dot-segment":       "A",
	"s1-servemux-bare-prefix":       "A",
}

func checkKnown(t *testing.T, cases []Case, results [][]Obs) {
	t.Helper()
	for i, c := range cases {
		var got strings.Builder
		for j, o := range results[i] {
			if len(o.Transport) > 0 || o.StatusLine == "" {
				got.WriteByte(byte('A' + j))
			}
		}
		if want := knownFailures[c.ID]; got.String() != want {
			t.Errorf("%s: failing configurations %q, ADR 0001 recorded %q", c.ID, got.String(), want)
		}
	}
}
