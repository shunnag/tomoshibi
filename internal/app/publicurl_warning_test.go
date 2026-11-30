// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"net"
	"sync"
	"testing"
	"time"
)

// idleListener is a listener that names an address and accepts nothing
// until it is closed.
type idleListener struct {
	addr net.Addr
	once sync.Once
	done chan struct{}
}

func newIdleListener(addr net.Addr) *idleListener {
	return &idleListener{addr: addr, done: make(chan struct{})}
}

func (l *idleListener) Accept() (net.Conn, error) {
	<-l.done
	return nil, net.ErrClosed
}

func (l *idleListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *idleListener) Addr() net.Addr { return l.addr }

// TestPublicURLWarning: while server.public_url is unset, the admin system
// page warns once the server listens on an address other hosts can reach
// (the origin rule then trusts the Host header); loopback listeners and a
// set public_url give no warning.
func TestPublicURLWarning(t *testing.T) {
	system := func(e *adminEnv) bool {
		t.Helper()
		var s struct{ PublicURLWarning bool }
		e.owner.expect("GET", "/api/t1/admin/system", nil, nil, 200).json(t, &s)
		return s.PublicURLWarning
	}
	serve := func(e *adminEnv, ip net.IP) {
		t.Helper()
		l := newIdleListener(&net.TCPAddr{IP: ip, Port: 8080})
		t.Cleanup(func() { _ = l.Close() })
		go func() { _ = e.a.Serve(l) }()
	}
	waitFor := func(e *adminEnv, want bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if system(e) == want {
				return
			}
		}
		t.Fatalf("publicUrlWarning never became %v", want)
	}

	unset := newAdminEnvWith(t, func(o *Options) { o.PublicURL = "" })
	if system(unset) {
		t.Fatal("warning without any listener")
	}
	serve(unset, net.IPv4(127, 0, 0, 1))
	time.Sleep(50 * time.Millisecond)
	if system(unset) {
		t.Fatal("warning for a loopback listener")
	}
	serve(unset, net.IPv4zero)
	waitFor(unset, true)

	set := newAdminEnv(t) // public_url set
	serve(set, net.IPv4zero)
	time.Sleep(50 * time.Millisecond)
	if system(set) {
		t.Fatal("warning although public_url is set")
	}
}
