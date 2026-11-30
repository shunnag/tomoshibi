// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build unix

package main

import (
	"context"
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/tlsx"
)

// TestServeFilesReloadOnSIGHUP: in files mode, SIGHUP makes serve re-read
// the certificate and key files; new connections get the new certificate.
func TestServeFilesReloadOnSIGHUP(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	_ = probe.Close()
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	put := func(name string) {
		c, k, err := tlsx.GenerateSelfSigned([]string{name}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(certPath, c, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyPath, k, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("first.example.org")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out, errb syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--listen", "127.0.0.1:0", "--data", t.TempDir(),
			"--tls-mode", "files", "--tls-cert", certPath, "--tls-key", keyPath, "--tls-listen", "127.0.0.1:0"}, nil, &out, &errb)
	}()
	secure := ""
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && secure == ""; time.Sleep(20 * time.Millisecond) {
		if m := tlsListenRE.FindStringSubmatch(errb.String()); m != nil {
			secure = m[1]
		}
		select {
		case code := <-done:
			t.Fatalf("serve exited early with %d: %s", code, errb.String())
		default:
		}
	}
	if secure == "" {
		t.Fatalf("HTTPS listener not logged: %s", errb.String())
	}
	served := func() string {
		c, err := tls.Dial("tcp", secure, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // inspects the served certificate
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		return c.ConnectionState().PeerCertificates[0].DNSNames[0]
	}
	if got := served(); got != "first.example.org" {
		t.Fatalf("served %s", got)
	}
	put("second.example.org")
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	got := ""
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if got = served(); got == "second.example.org" {
			break
		}
	}
	if got != "second.example.org" {
		t.Errorf("after SIGHUP: served %s\n%s", got, errb.String())
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("serve exit %d: %s", code, errb.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop after the context ended")
	}
}
