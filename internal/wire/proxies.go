// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// Proxies is the set of trusted reverse proxies (http.trusted_proxies,
// docs/dev/reverse-proxy.md). A connection from a trusted proxy carries
// forwarded traffic: its first request head gets no raw-space repair (SPEC
// T12a is for the direct listener only), it does not count against the
// per-source connection limit (all clients of the proxy share its
// address), and its requests name the client in X-Forwarded-For. A nil
// *Proxies trusts nobody.
type Proxies struct {
	nets []netip.Prefix
}

// ParseProxies parses CIDR prefixes ("10.0.0.0/8", "fd00::/8") or single
// addresses ("192.0.2.10").
func ParseProxies(list []string) (*Proxies, error) {
	p := &Proxies{}
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if pfx, err := netip.ParsePrefix(s); err == nil {
			p.nets = append(p.nets, pfx.Masked())
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("trusted proxy %q: not an address or CIDR prefix", s)
		}
		a = a.Unmap()
		p.nets = append(p.nets, netip.PrefixFrom(a, a.BitLen()))
	}
	return p, nil
}

// Contains reports whether a is a trusted proxy.
func (p *Proxies) Contains(a netip.Addr) bool {
	if p == nil || !a.IsValid() {
		return false
	}
	a = a.Unmap()
	for _, n := range p.nets {
		if n.Contains(a) {
			return true
		}
	}
	return false
}

// Len returns the number of trusted prefixes.
func (p *Proxies) Len() int {
	if p == nil {
		return 0
	}
	return len(p.nets)
}

// peerAddr returns the IP address of a connection's remote end (invalid
// for pipes and other non-IP connections).
func peerAddr(a net.Addr) netip.Addr {
	switch x := a.(type) {
	case *net.TCPAddr:
		ip, _ := netip.AddrFromSlice(x.IP)
		return ip.Unmap()
	case nil:
		return netip.Addr{}
	}
	ap, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr().Unmap()
}

// ClientAddr returns the address of the client that sent r, the key of
// every per-source limit: the peer's IP address, or, when the peer is a
// trusted proxy, the right-most hop of X-Forwarded-For that is not a
// trusted proxy itself (hops to the left of it can be forged by the
// client). A header that is missing, or an entry that is not an address,
// leaves the last trusted hop (the peer when there is no header). For a
// connection without an IP peer (in-process pipes) it is RemoteAddr.
func (p *Proxies) ClientAddr(r *http.Request) string {
	peer := peerFromString(r.RemoteAddr)
	if !peer.IsValid() {
		return r.RemoteAddr
	}
	if !p.Contains(peer) {
		return peer.String()
	}
	client := peer
	hops := r.Header.Values("X-Forwarded-For")
	for i := len(hops) - 1; i >= 0; i-- {
		entries := strings.Split(hops[i], ",")
		for j := len(entries) - 1; j >= 0; j-- {
			a := parseHop(entries[j])
			if !a.IsValid() {
				return client.String()
			}
			client = a
			if !p.Contains(a) {
				return a.String()
			}
		}
	}
	return client.String()
}

func peerFromString(s string) netip.Addr {
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap()
	}
	a, _ := netip.ParseAddr(s)
	return a.Unmap()
}

// parseHop reads one X-Forwarded-For entry: an address, possibly with a
// port or in brackets.
func parseHop(s string) netip.Addr {
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap()
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap()
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		if a, err := netip.ParseAddr(s[1 : len(s)-1]); err == nil {
			return a.Unmap()
		}
	}
	return netip.Addr{}
}
