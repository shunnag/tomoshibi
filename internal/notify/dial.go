// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notify

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"time"
)

// Resolver looks up the addresses of a host name (*net.Resolver
// implements it).
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// PinnedTransport is the http.RoundTripper of notification deliveries
// (DESIGN 13.3, S-12). For every request it resolves the host once,
// keeps only the addresses that Policy.AddrAllowed admits and connects to
// one of those checked addresses, never to a name: a second DNS answer
// (rebinding) cannot change the destination. It uses no proxy, keeps no
// idle connections and follows no redirects (RoundTrip never does; a
// client that follows them sends every hop through RoundTrip, which checks
// the new host again). TLS still verifies the certificate against the host
// name of the URL.
type PinnedTransport struct {
	Policy URLPolicy
	// Resolver defaults to net.DefaultResolver.
	Resolver Resolver
	// Dial connects to a checked "ip:port" address; nil = net.Dialer.
	// Tests replace it.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// TLSConfig is cloned for each request; nil = system roots.
	TLSConfig *tls.Config
}

// RoundTrip implements http.RoundTripper.
func (p PinnedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL == nil || req.URL.Host == "" {
		return nil, ErrInvalidTarget
	}
	port := req.URL.Port()
	if port == "" {
		port = "443"
		if req.URL.Scheme == "http" {
			port = "80"
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return nil, ErrInvalidTarget
	}
	addrs, err := p.resolve(req.Context(), req.URL.Hostname())
	if err != nil {
		return nil, err
	}
	var allowed []netip.AddrPort
	for _, a := range addrs {
		if p.Policy.AddrAllowed(a) {
			allowed = append(allowed, netip.AddrPortFrom(a.Unmap(), uint16(n)))
		}
	}
	if len(allowed) == 0 {
		return nil, p.Policy.refusal(addrs)
	}
	dial := p.Dial
	if dial == nil {
		d := &net.Dialer{Timeout: 10 * time.Second}
		dial = d.DialContext
	}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var last error
			for _, a := range allowed {
				c, err := dial(ctx, "tcp", a.String())
				if err == nil {
					return c, nil
				}
				last = err
			}
			return nil, last
		},
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  10 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		DisableKeepAlives:      true,
	}
	if p.TLSConfig != nil {
		tr.TLSClientConfig = p.TLSConfig.Clone()
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		tr.CloseIdleConnections()
		return nil, err
	}
	resp.Body = &closingBody{ReadCloser: resp.Body, tr: tr}
	return resp, nil
}

// resolve returns the addresses of host: a literal address as it is, a
// name through the resolver (one lookup per request).
func (p PinnedTransport) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}, nil
	}
	r := p.Resolver
	if r == nil {
		r = net.DefaultResolver
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addrs, err := r.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	return addrs, nil
}

// closingBody releases the per-request transport with the body.
type closingBody struct {
	io.ReadCloser
	tr *http.Transport
}

func (b *closingBody) Close() error {
	err := b.ReadCloser.Close()
	b.tr.CloseIdleConnections()
	return err
}
