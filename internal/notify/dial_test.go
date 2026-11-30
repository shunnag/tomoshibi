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
	} {
		ip := netip.MustParseAddr(tc.addr)
		if got := (URLPolicy{}).AddrAllowed(ip); got != tc.public {
			t.Errorf("%s public policy = %v", tc.addr, got)
		}
		if got := (URLPolicy{AllowPrivate: true}).AddrAllowed(ip); got != tc.private && got != tc.public {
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
