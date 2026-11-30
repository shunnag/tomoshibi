// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrInvalidTarget identifies a permanent local request or policy error.
// Errors returned by the policy omit the URL, which can contain a secret.
var ErrInvalidTarget = errors.New("invalid or disallowed notification target")

// URLPolicy validates literal addresses without resolving hostnames. The
// supplied transport must resolve and pin DNS and apply its address policy
// (PinnedTransport applies AddrAllowed to every resolved address).
type URLPolicy struct {
	AllowHTTP bool
	// AllowPrivate admits private ranges (RFC 1918, unique local IPv6 and
	// the shared address space): on-premises hooks are legitimate
	// (notify.allow_private_targets, DESIGN 13.3). Loopback, link-local and
	// cloud metadata addresses stay refused.
	AllowPrivate bool
	// AllowLoopback admits loopback addresses. It exists only for tests of
	// the whole binary that run a mock receiver on the same machine; no
	// runtime setting turns it on.
	AllowLoopback bool
}

func (p URLPolicy) Parse(raw string) (*url.URL, error) {
	if len(raw) > 2048 {
		return nil, ErrInvalidTarget
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, ErrInvalidTarget
	}
	allowedScheme := u.Scheme == "https" || p.AllowHTTP && u.Scheme == "http"
	if !allowedScheme || u.User != nil || u.Host == "" || u.Fragment != "" || strings.HasSuffix(u.Host, ":") {
		return nil, ErrInvalidTarget
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return nil, ErrInvalidTarget
		}
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	ip, err := netip.ParseAddr(host)
	if err == nil {
		if strings.HasPrefix(u.Host, "[") != ip.Is6() || ip.Zone() != "" || !p.AddrAllowed(ip) {
			return nil, ErrInvalidTarget
		}
	} else if strings.HasPrefix(u.Host, "[") || !validHostname(host) {
		return nil, ErrInvalidTarget
	}
	return u, nil
}

var sharedRange = netip.MustParsePrefix("100.64.0.0/10")
var thisNetwork = netip.MustParsePrefix("0.0.0.0/8")
var azurePlatform = netip.MustParseAddr("168.63.129.16")
var ipv4Number = regexp.MustCompile(`^([0-9]+|0x[0-9a-f]+)$`)
var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Cloud metadata services outside the link-local range (169.254.169.254
// is link-local and refused as such): Alibaba's address in the shared
// range, Azure's platform address and the IPv6 endpoint of AWS.
var metadataAddrs = []netip.Addr{
	netip.MustParseAddr("100.100.100.200"), azurePlatform, netip.MustParseAddr("fd00:ec2::254"),
}

// IPv6 forms that embed an IPv4 address: NAT64 (RFC 6052) and the
// deprecated IPv4-compatible addresses. The embedded address decides.
var nat64 = netip.MustParsePrefix("64:ff9b::/96")
var v4Compatible = netip.MustParsePrefix("::/96")

// AddrAllowed reports whether a resolved or literal address may receive a
// notification under the policy: public unicast addresses always;
// private ranges only with AllowPrivate; loopback only with AllowLoopback;
// link-local, multicast, unspecified, "this network" and cloud metadata
// addresses never.
func (p URLPolicy) AddrAllowed(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" {
		return false
	}
	if ip.IsLoopback() {
		return p.AllowLoopback
	}
	if ip.Is6() && !ip.IsUnspecified() && (nat64.Contains(ip) || v4Compatible.Contains(ip)) {
		b := ip.As16()
		return p.AddrAllowed(netip.AddrFrom4([4]byte(b[12:])))
	}
	for _, m := range metadataAddrs {
		if ip == m {
			return false
		}
	}
	if publicIP(ip) {
		return true
	}
	return p.AllowPrivate && ip.IsGlobalUnicast() && (ip.IsPrivate() || sharedRange.Contains(ip))
}

func publicIP(ip netip.Addr) bool {
	// Includes link-local metadata endpoints and the shared carrier range
	// containing Alibaba's metadata service. Azure also has a virtual IP.
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !sharedRange.Contains(ip) &&
		!thisNetwork.Contains(ip) && ip != azurePlatform
}

func validHostname(host string) bool {
	if len(host) == 0 || len(host) > 253 || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		host == "metadata.google.internal" || host == "metadata.goog" {
		return false
	}
	// Reject alternative numeric IPv4 spellings that some resolvers accept.
	numeric := true
	for _, label := range strings.Split(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
		numeric = numeric && ipv4Number.MatchString(label)
	}
	return !numeric
}

// JSONRequest builds a POST shared by the HTTP transports.
func JSONRequest(ctx context.Context, policy URLPolicy, endpoint string, payload any) (*http.Request, error) {
	u, err := policy.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

// Send executes one request using only rt. RoundTrip does not follow redirects.
// A received HTTP status is authoritative even if draining its body fails.
func Send(rt http.RoundTripper, policy URLPolicy, req *http.Request) (int, error) {
	if rt == nil || req == nil || req.URL == nil || req.URL.Opaque != "" || (req.Host != "" && req.Host != req.URL.Host) {
		return 0, ErrInvalidTarget
	}
	if _, err := policy.Parse(req.URL.String()); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
	defer cancel()
	resp, err := rt.RoundTrip(req.WithContext(ctx))
	if err != nil || resp == nil {
		if errors.Is(err, ErrInvalidTarget) {
			return 0, ErrInvalidTarget
		}
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		// A transport error may quote the secret endpoint or request headers.
		return 0, errors.New("notification transport failed")
	}
	if resp.Body != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
	}
	return resp.StatusCode, nil
}
