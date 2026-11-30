// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notify

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
)

// seqResolver answers each lookup of a name with the next answer of its
// list (the last one repeats): a rebinding DNS server.
type seqResolver struct {
	mu      sync.Mutex
	answers map[string][][]string
	lookups int
}

func (s *seqResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lookups++
	list := s.answers[host]
	if len(list) == 0 {
		return nil, errors.New("no such host")
	}
	answer := list[0]
	if len(list) > 1 {
		s.answers[host] = list[1:]
	}
	var out []netip.Addr
	for _, a := range answer {
		out = append(out, netip.MustParseAddr(a))
	}
	return out, nil
}

type fakeResolver map[string][]string

func (f fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, s := range f[host] {
		out = append(out, netip.MustParseAddr(s))
	}
	if len(out) == 0 {
		return nil, errors.New("no such host")
	}
	return out, nil
}

func TestAddrAllowed(t *testing.T) {
	for _, tc := range []struct {
		addr                  string
		public, private, loop bool
	}{
		{"203.0.113.10", true, true, true},
		{"2001:db8::1", true, true, true},
		{"10.1.2.3", false, true, false},
		{"192.168.4.5", false, true, false},
		{"fd12::1", false, true, false},
		{"100.64.1.2", false, true, false},
		{"127.0.0.1", false, false, true},
		{"::1", false, false, true},
		{"::ffff:127.0.0.1", false, false, true},
		{"169.254.169.254", false, false, false},
		{"fe80::1", false, false, false},
		{"100.100.100.200", false, false, false},
		{"168.63.129.16", false, false, false},
		{"fd00:ec2::254", false, false, false},
		{"0.0.0.0", false, false, false},
		{"0.1.2.3", false, false, false},
		{"224.0.0.1", false, false, false},
		{"255.255.255.255", false, false, false},
		{"64:ff9b::7f00:1", false, false, true},
		{"64:ff9b::a01:203", false, true, false},
		{"::7f00:1", false, false, true},
		// IPv4-mapped IPv6: the embedded address decides.
		{"::ffff:203.0.113.10", true, true, true},
		{"::ffff:10.0.0.1", false, true, false},
		{"::ffff:100.64.1.2", false, true, false},
		{"::ffff:169.254.169.254", false, false, false},
		{"::ffff:100.100.100.200", false, false, false},
		{"::ffff:0.0.0.0", false, false, false},
		{"::ffff:224.0.0.1", false, false, false},
		{"ff02::1", false, false, false},
		{"::", false, false, false},
		{"172.31.255.255", false, true, false},
		{"172.32.0.1", true, true, true},
	} {
		ip := netip.MustParseAddr(tc.addr)
		if got := (URLPolicy{}).AddrAllowed(ip); got != tc.public {
			t.Errorf("%s public policy = %v", tc.addr, got)
		}
		// private: allowed with AllowPrivate (every public address is).
		if got := (URLPolicy{AllowPrivate: true}).AddrAllowed(ip); got != tc.private {
			t.Errorf("%s private policy = %v", tc.addr, got)
		}
		if got := (URLPolicy{AllowLoopback: true}).AddrAllowed(ip); got != (tc.loop || tc.public) {
			t.Errorf("%s loopback policy = %v", tc.addr, got)
		}
	}
	if (URLPolicy{AllowPrivate: true}).AddrAllowed(netip.MustParseAddr("127.0.0.1")) {
		t.Error("private policy admits loopback")
	}
	if _, err := (URLPolicy{AllowPrivate: true, AllowHTTP: true}).Parse("http://10.0.0.5:8080/hook"); err != nil {
		t.Errorf("private literal with AllowPrivate: %v", err)
	}
	if _, err := (URLPolicy{AllowPrivate: true}).Parse("https://169.254.169.254/"); err == nil {
		t.Error("metadata literal accepted")
	}
	// The refusal of a private literal says why, and stays an
	// ErrInvalidTarget; other refusals do not claim a private address.
	for _, tc := range []struct {
		url     string
		private bool
	}{
		{"http://10.0.0.5:1880/hook", true},
		{"http://[::ffff:192.168.1.2]/hook", true},
		{"http://[fd12::1]/hook", true},
		{"http://127.0.0.1/hook", false},
		{"http://169.254.169.254/latest/meta-data/", false},
		{"http://[::ffff:169.254.169.254]/", false},
		{"http://[fe80::1]/", false},
	} {
		_, err := (URLPolicy{AllowHTTP: true}).Parse(tc.url)
		if !errors.Is(err, ErrInvalidTarget) || errors.Is(err, ErrPrivateTarget) != tc.private {
			t.Errorf("%s: %v", tc.url, err)
		}
	}
}

func TestPinnedTransport(t *testing.T) {
	var mu sync.Mutex
	var host string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		host = r.Host
		mu.Unlock()
		w.WriteHeader(204)
	}))
	defer srv.Close()
	var dialed []string
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dialed = append(dialed, addr)
		mu.Unlock()
		if addr == "10.9.9.9:8080" {
			return nil, errors.New("unreachable")
		}
		var d net.Dialer
		return d.DialContext(ctx, network, srv.Listener.Addr().String())
	}
	res := fakeResolver{
		"hook.example.invalid":   {"10.9.9.9", "203.0.113.7"},
		"inside.example.invalid": {"127.0.0.1", "169.254.169.254"},
		"lan.example.invalid":    {"192.168.1.20"},
	}
	send := func(p URLPolicy, url string) (int, error) {
		req, err := http.NewRequest("POST", url, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		pt := PinnedTransport{Policy: p, Resolver: res, Dial: dial}
		return Send(pt, p, req)
	}
	public := URLPolicy{AllowHTTP: true}
	private := URLPolicy{AllowHTTP: true, AllowPrivate: true}

	// The private address is skipped; the request goes to the public one,
	// with the name of the URL in the Host header.
	if status, err := send(public, "http://hook.example.invalid:8080/x"); status != 204 || err != nil {
		t.Fatalf("public: %d %v", status, err)
	}
	if len(dialed) != 1 || dialed[0] != "203.0.113.7:8080" || host != "hook.example.invalid:8080" {
		t.Fatalf("dialed %v host %q", dialed, host)
	}
	// With private targets allowed, the first (failing) address is tried first.
	dialed = nil
	if status, err := send(private, "http://hook.example.invalid:8080/x"); status != 204 || err != nil {
		t.Fatalf("private: %d %v", status, err)
	}
	if len(dialed) != 2 || dialed[0] != "10.9.9.9:8080" {
		t.Fatalf("dialed %v", dialed)
	}
	// Names that resolve only to refused addresses are never dialed.
	dialed = nil
	for _, tc := range []struct {
		p   URLPolicy
		url string
	}{
		{private, "http://inside.example.invalid/"},
		{public, "http://lan.example.invalid/"},
		{public, "http://unknown.example.invalid/"},
	} {
		if _, err := send(tc.p, tc.url); err == nil {
			t.Errorf("%s: delivered", tc.url)
		}
	}
	if len(dialed) != 0 {
		t.Fatalf("refused targets dialed: %v", dialed)
	}
	if _, err := send(private, "http://lan.example.invalid/"); err != nil {
		t.Errorf("LAN target with private targets allowed: %v", err)
	}
}

// dialRecorder dials the test server for every address and records the
// addresses asked for.
type dialRecorder struct {
	mu     sync.Mutex
	target string
	dialed []string
}

func (d *dialRecorder) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	d.mu.Lock()
	d.dialed = append(d.dialed, addr)
	d.mu.Unlock()
	var nd net.Dialer
	return nd.DialContext(ctx, network, d.target)
}

func (d *dialRecorder) list() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.dialed...)
}

// TestDNSRebinding: the name is resolved once per request and only the
// checked address is dialed; a later answer pointing at a private,
// loopback or metadata address is refused before any connection.
func TestDNSRebinding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer srv.Close()
	res := &seqResolver{answers: map[string][][]string{
		"rebind.example.invalid": {{"203.0.113.7"}, {"10.0.0.5"}, {"169.254.169.254"}, {"::ffff:127.0.0.1"}, {"::ffff:10.0.0.5"}},
		"mixed.example.invalid":  {{"127.0.0.1", "169.254.169.254", "fd00:ec2::254", "203.0.113.8"}},
	}}
	d := &dialRecorder{target: srv.Listener.Addr().String()}
	send := func(p URLPolicy, url string) (int, error) {
		req, err := http.NewRequest("POST", url, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		return Send(PinnedTransport{Policy: p, Resolver: res, Dial: d.dial}, p, req)
	}
	public := URLPolicy{AllowHTTP: true}
	if status, err := send(public, "http://rebind.example.invalid/hook"); status != 204 || err != nil {
		t.Fatalf("first answer (public): %d %v", status, err)
	}
	if got := d.list(); len(got) != 1 || got[0] != "203.0.113.7:80" {
		t.Fatalf("dialed %v", got)
	}
	// The name now resolves to a private address: refused, and the error
	// says so.
	if _, err := send(public, "http://rebind.example.invalid/hook"); !errors.Is(err, ErrPrivateTarget) {
		t.Fatalf("rebinding to a private address: %v", err)
	}
	// Metadata and loopback (also IPv4-mapped) are refused under any policy.
	lan := URLPolicy{AllowHTTP: true, AllowPrivate: true}
	for i := 0; i < 2; i++ {
		_, err := send(lan, "http://rebind.example.invalid/hook")
		if !errors.Is(err, ErrInvalidTarget) || errors.Is(err, ErrPrivateTarget) {
			t.Fatalf("rebinding %d: %v", i, err)
		}
	}
	if got := d.list(); len(got) != 1 {
		t.Fatalf("refused addresses dialed: %v", got)
	}
	// An IPv4-mapped private answer is dialed as the plain IPv4 address
	// when private targets are allowed.
	if status, err := send(lan, "http://rebind.example.invalid/hook"); status != 204 || err != nil {
		t.Fatalf("mapped private answer: %d %v", status, err)
	}
	if got := d.list(); len(got) != 2 || got[1] != "10.0.0.5:80" {
		t.Fatalf("dialed %v", got)
	}
	// Of a mixed answer only the public address is dialed.
	if status, err := send(lan, "http://mixed.example.invalid:8080/hook"); status != 204 || err != nil {
		t.Fatalf("mixed answer: %d %v", status, err)
	}
	if got := d.list(); len(got) != 3 || got[2] != "203.0.113.8:8080" {
		t.Fatalf("dialed %v", got)
	}
}

// TestRedirectsNotFollowed: a delivery is one request; a redirect, here
// to cloud metadata, a private address or a name of a private address, is
// reported and never followed. A client that follows redirects through
// PinnedTransport is refused at the next hop as well.
func TestRedirectsNotFollowed(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.Host+r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/metadata":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/iam/security-credentials/", http.StatusFound)
		case "/mapped":
			http.Redirect(w, r, "http://[::ffff:169.254.169.254]/latest/meta-data/", http.StatusTemporaryRedirect)
		case "/lan":
			http.Redirect(w, r, "http://10.0.0.5/admin", http.StatusPermanentRedirect)
		case "/name":
			http.Redirect(w, r, "http://inside.example.invalid/admin", http.StatusTemporaryRedirect)
		default:
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	res := fakeResolver{"hook.example.invalid": {"203.0.113.7"}, "inside.example.invalid": {"10.0.0.9"}}
	d := &dialRecorder{target: srv.Listener.Addr().String()}
	p := URLPolicy{AllowHTTP: true}
	rt := PinnedTransport{Policy: p, Resolver: res, Dial: d.dial}
	for _, tc := range []struct {
		path   string
		status int
	}{{"/metadata", 302}, {"/mapped", 307}, {"/lan", 308}, {"/name", 307}} {
		req, err := http.NewRequest("POST", "http://hook.example.invalid"+tc.path, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		status, err := Send(rt, p, req)
		if status != tc.status || err != nil {
			t.Fatalf("%s: %d %v", tc.path, status, err)
		}
		if txt := StatusText(status); !strings.Contains(txt, "redirects are not followed") {
			t.Errorf("status text %q", txt)
		}
	}
	if got := d.list(); len(got) != 4 {
		t.Fatalf("dialed %v: a redirect was followed", got)
	}
	for _, a := range d.list() {
		if a != "203.0.113.7:80" {
			t.Fatalf("dialed %s", a)
		}
	}
	// Defence in depth: a redirect-following client is refused at the
	// next hop by the transport, before any connection.
	lan := URLPolicy{AllowHTTP: true, AllowPrivate: true}
	client := &http.Client{Transport: PinnedTransport{Policy: lan, Resolver: res, Dial: d.dial}}
	for _, path := range []string{"/metadata", "/mapped"} {
		resp, err := client.Post("http://hook.example.invalid"+path, "application/json", strings.NewReader("{}"))
		if err == nil {
			_ = resp.Body.Close()
			t.Fatalf("%s: redirect to metadata followed (%d)", path, resp.StatusCode)
		}
		if !errors.Is(err, ErrInvalidTarget) {
			t.Fatalf("%s: %v", path, err)
		}
	}
	client.Transport = PinnedTransport{Policy: p, Resolver: res, Dial: d.dial}
	for _, path := range []string{"/lan", "/name"} {
		resp, err := client.Post("http://hook.example.invalid"+path, "application/json", strings.NewReader("{}"))
		if err == nil {
			_ = resp.Body.Close()
			t.Fatalf("%s: redirect to a private address followed", path)
		}
		if !errors.Is(err, ErrPrivateTarget) {
			t.Fatalf("%s: %v", path, err)
		}
	}
	for _, a := range d.list() {
		if a != "203.0.113.7:80" {
			t.Fatalf("dialed %s after a redirect", a)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(hits) != 4 {
		t.Fatalf("hits %v", hits)
	}
}
