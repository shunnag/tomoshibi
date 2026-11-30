// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestServeTLSFlagErrors(t *testing.T) {
	for _, args := range [][]string{
		{"serve", "--tls-mode", "on"},
		{"serve", "--tls-mode", "acme"},
		{"serve", "--tls-mode", "acme", "--tls-domain", ""},
		{"serve", "--tls-mode", "acme", "--tls-domain", "192.0.2.1"},
		{"serve", "--tls-mode", "acme", "--tls-domain", "tomoshibi.example.org", "--acme-directory", "ftp://x"},
		{"serve", "--tls-mode", "files", "--tls-cert", "cert.pem"},
		{"serve", "--tls-mode", "selfsigned", "--tls-domain", "a b"},
	} {
		var out, errb bytes.Buffer
		if code := run(t.Context(), append(args, "--data", t.TempDir()), nil, &out, &errb); code != 2 {
			t.Errorf("%v: exit %d, want 2 (%s)", args, code, errb.String())
		}
	}
}

var tlsListenRE = regexp.MustCompile(`msg="HTTPS listener started" tls_listen=(\S+)`)

// TestServeSelfSigned starts serve with a plain and a self-signed HTTPS
// listener: HTTPS answers, plain HTTP redirects the UI but serves /api/v2
// and /healthz as before.
func TestServeSelfSigned(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	_ = probe.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out, errb syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--listen", "127.0.0.1:0", "--data", t.TempDir(),
			"--tls-mode", "selfsigned", "--tls-listen", "127.0.0.1:0", "--tls-domain", "localhost"}, nil, &out, &errb)
	}()
	var plain, secure string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && (plain == "" || secure == ""); time.Sleep(20 * time.Millisecond) {
		if m := listenRE.FindStringSubmatch(errb.String()); m != nil {
			plain = m[1]
		}
		if m := tlsListenRE.FindStringSubmatch(errb.String()); m != nil {
			secure = m[1]
		}
		select {
		case code := <-done:
			t.Fatalf("serve exited early with %d: %s", code, errb.String())
		default:
		}
	}
	if plain == "" || secure == "" {
		t.Fatalf("listen addresses not logged: %s", errb.String())
	}
	client := &http.Client{
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // self-signed test listener
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       10 * time.Second,
	}
	defer client.CloseIdleConnections()
	for url, want := range map[string]int{"https://" + secure + "/healthz": 200, "http://" + plain + "/healthz": 200, "http://" + plain + "/": 308} {
		resp, err := client.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s: %d, want %d", url, resp.StatusCode, want)
		}
	}
	c, err := net.Dial("tcp", plain)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(c, "GET /api/v2/channels/70001/data?n=1 HTTP/1.0\r\n\r\n")
	raw, _ := io.ReadAll(c)
	_ = c.Close()
	if !bytes.HasPrefix(raw, []byte("HTTP/1.1 404 ")) || bytes.Contains(raw, []byte("Location")) {
		t.Errorf("plain /api/v2: %q", raw)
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
	if !strings.Contains(errb.String(), "self-signed TLS certificate generated") {
		t.Errorf("no certificate log line: %s", errb.String())
	}
}
