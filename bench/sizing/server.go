// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// server is one run of the server binary on the seeded data directory.
type server struct {
	cmd   *exec.Cmd
	base  string
	log   *os.File
	ready time.Duration // from the start of the process to the first 200 of /healthz
	done  chan struct{}
	err   error // of cmd.Wait, valid after done
}

// serverEnv is the environment of the server: the caller's without any
// TOMOSHIBI_ setting, with automatic backups off (a scheduled backup must
// not run into a measurement).
func serverEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TOMOSHIBI_") {
			env = append(env, kv)
		}
	}
	return append(env, "TOMOSHIBI_BACKUP_SCHEDULE=off")
}

func freePort() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := ln.Addr().String()
	return addr, ln.Close()
}

// startServer starts bin serve on dataDir, appending its output to
// logPath, and waits until GET /healthz answers 200.
func startServer(ctx context.Context, bin, dataDir, logPath string) (*server, error) {
	addr, err := freePort()
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, "serve", "--data", dataDir, "--listen", addr)
	cmd.Env = serverEnv()
	cmd.Stdout, cmd.Stderr = f, f
	s := &server{cmd: cmd, base: "http://" + addr, log: f, done: make(chan struct{})}
	probe := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	t0 := time.Now()
	if err := cmd.Start(); err != nil {
		_ = f.Close()
		return nil, err
	}
	go func() {
		s.err = cmd.Wait()
		close(s.done)
	}()
	for {
		resp, err := probe.Get(s.base + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				s.ready = time.Since(t0)
				return s, nil
			}
		}
		select {
		case <-s.done:
			_ = f.Close()
			return nil, fmt.Errorf("server exited during start (%v); see %s", s.err, logPath)
		case <-ctx.Done():
			s.stop()
			return nil, context.Cause(ctx)
		case <-time.After(2 * time.Millisecond):
		}
		if time.Since(t0) > 5*time.Minute {
			s.stop()
			return nil, errors.New("server did not answer /healthz within 5 minutes")
		}
	}
}

// stop ends the server with SIGTERM (a kill after 60 s) and returns its
// peak resident memory in bytes (-1 when unknown).
func (s *server) stop() int64 {
	defer func() { _ = s.log.Close() }()
	_ = terminate(s.cmd.Process)
	select {
	case <-s.done:
	case <-time.After(60 * time.Second):
		_ = s.cmd.Process.Kill()
		<-s.done
	}
	if s.cmd.ProcessState == nil {
		return -1
	}
	return peakRSS(s.cmd.ProcessState)
}

// rss returns the current resident memory of the server in bytes.
func (s *server) rss() int64 { return currentRSS(s.cmd.Process.Pid) }

// version returns the output of bin version.
func binVersion(bin string) string {
	out, err := exec.Command(bin, "version").Output()
	if err != nil {
		return "unknown (" + err.Error() + ")"
	}
	return string(bytes.TrimSpace(out))
}
