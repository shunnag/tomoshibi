// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/wire"
)

func TestMain(m *testing.M) {
	// The tests must not depend on TOMOSHIBI_ variables of the shell.
	base := environ
	environ = func() []string {
		var out []string
		for _, kv := range base() {
			if !strings.HasPrefix(kv, config.EnvPrefix) {
				out = append(out, kv)
			}
		}
		return out
	}
	os.Exit(m.Run())
}

// withEnv makes the configuration read exactly the variables kv.
func withEnv(t *testing.T, kv ...string) {
	old := environ
	environ = func() []string { return kv }
	t.Cleanup(func() { environ = old })
}

func TestMinTimeoutsMatchTheWireLayer(t *testing.T) {
	if time.Duration(config.MinReadTimeoutS)*time.Second != wire.MinReadTimeout ||
		time.Duration(config.MinWriteTimeoutS)*time.Second != wire.MinWriteTimeout {
		t.Fatal("config and wire disagree on the minimum timeouts")
	}
}

func TestConfigShow(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte("[http]\nmax_connections = 99\n[auth]\nsignup = \"invite\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	withEnv(t, "TOMOSHIBI_HTTP_IDLE_TIMEOUT_S=40", "TOMOSHIBI_SMTP_PASSWORD=pw-secret", "TOMOSHIBI_NOPE=1", "TOMOSHIBI_STORAGE_DATA_DIR="+dir)
	code, out, errOut := cli(t, "", "config", "show", "--listen", ":9000")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	file := filepath.Join(dir, config.FileName)
	for _, want := range []string{
		"# Configuration file: " + file,
		// A TOML basic string, as the command quotes it: the backslashes of
		// a Windows path are escaped.
		"data_dir = " + strconv.Quote(dir) + " # environment variable TOMOSHIBI_STORAGE_DATA_DIR",
		"listen = [\":9000\"] # flag --listen",
		"max_connections = 99 # " + file + " line 2",
		"idle_timeout_s = 40 # environment variable TOMOSHIBI_HTTP_IDLE_TIMEOUT_S",
		"signup = \"invite\" # " + file + " line 4 (pinned)",
		"password = \"(redacted)\" # environment variable TOMOSHIBI_SMTP_PASSWORD (pinned)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "pw-secret") || strings.Contains(errOut, "pw-secret") {
		t.Fatal("secret printed")
	}
	// The output is a TOML document that reads the data directory back.
	var doc struct {
		Storage struct {
			DataDir string `toml:"data_dir"`
		} `toml:"storage"`
	}
	if err := toml.Unmarshal([]byte(out), &doc); err != nil {
		t.Errorf("the output is not a TOML document: %v", err)
	} else if doc.Storage.DataDir != dir {
		t.Errorf("data_dir reads back as %q, want %q", doc.Storage.DataDir, dir)
	}
	if !strings.Contains(errOut, "TOMOSHIBI_NOPE") || !strings.Contains(errOut, "注意:") || !strings.Contains(errOut, "warning:") {
		t.Errorf("unknown variable not reported: %s", errOut)
	}
	// Errors stop "config show" too.
	withEnv(t, "TOMOSHIBI_HTTP_MAX_CONNECTIONS=none")
	failCLI(t, 2, "", []string{"config", "show", "--data", t.TempDir()}, "TOMOSHIBI_HTTP_MAX_CONNECTIONS", "整数", "an integer")
	failCLI(t, 2, "", []string{"config"}, "usage: tomoshibi config")
	failCLI(t, 2, "", []string{"config", "defaults", "x"}, "usage: tomoshibi config")
}

func TestServeConfigErrors(t *testing.T) {
	dir := t.TempDir()
	withEnv(t, "TOMOSHIBI_HTTP_READ_TIMEOUT_S=5")
	failCLI(t, 2, "", []string{"serve", "--data", dir},
		"http.read_timeout_s = \"5\"（環境変数 TOMOSHIBI_HTTP_READ_TIMEOUT_S）: 30 以上にしてください",
		"http.read_timeout_s = \"5\" (environment variable TOMOSHIBI_HTTP_READ_TIMEOUT_S): must be at least 30")
	// A flag outranks the variable.
	failCLI(t, 2, "", []string{"serve", "--data", dir, "--read-timeout-s", "20"}, "(flag --read-timeout-s): must be at least 30")
	withEnv(t)
	if err := os.WriteFile(filepath.Join(dir, "bad.toml"), []byte("[http]\nlisten = [\":1\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	failCLI(t, 2, "", []string{"serve", "--data", dir, "--config", filepath.Join(dir, "bad.toml")}, "bad.toml line 2", "TOML の書き方に誤りがあります")
	failCLI(t, 2, "", []string{"serve", "--data", dir, "--config", filepath.Join(dir, "missing.toml")}, "flag --config", "設定ファイルを読めません")
	withEnv(t, "TOMOSHIBI_TLS_MODE=acme", "TOMOSHIBI_TLS_DOMAINS=")
	failCLI(t, 2, "", []string{"serve", "--data", dir}, "needs at least one domain", "environment variable TOMOSHIBI_TLS_MODE", "TLS の設定が正しくありません")
}

var jsonListenRE = regexp.MustCompile(`"msg":"tomoshibi started".*"listen":"([^"]+)"`)

// TestServeFromEnvironment starts serve from environment variables only.
func TestServeFromEnvironment(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	_ = probe.Close()
	dir := t.TempDir()
	// As in the container image: http.tls_listen is set while tls.mode is
	// off, which must not warn.
	withEnv(t, "TOMOSHIBI_HTTP_LISTEN=127.0.0.1:0", "TOMOSHIBI_STORAGE_DATA_DIR="+dir, "TOMOSHIBI_LOG_FORMAT=json",
		"TOMOSHIBI_INSTANCE_NAME=Env instance", "TOMOSHIBI_HTTP_TLS_LISTEN=:8443")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out, errb syncBuffer
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve"}, nil, &out, &errb) }()
	var addr string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && addr == ""; time.Sleep(20 * time.Millisecond) {
		if m := jsonListenRE.FindStringSubmatch(errb.String()); m != nil {
			addr = m[1]
		}
		select {
		case code := <-done:
			t.Fatalf("serve exited early with %d: %s", code, errb.String())
		default:
		}
	}
	if addr == "" {
		t.Fatalf("no JSON start line: %s", errb.String())
	}
	resp, err := http.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "ok\n" {
		t.Fatalf("/healthz: %d %q", resp.StatusCode, body)
	}
	if _, err := os.Stat(filepath.Join(dir, "tomoshibi.db")); err != nil {
		t.Errorf("data directory of the environment not used: %v", err)
	}
	if !strings.Contains(errb.String(), `"key":"instance.name"`) {
		t.Errorf("pin not logged: %s", errb.String())
	}
	if strings.Contains(errb.String(), "TLS settings are ignored") {
		t.Errorf("TLS warning without TLS settings: %s", errb.String())
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errb.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop")
	}
}

// An address from the environment is explicit: when it cannot be bound,
// serve fails instead of falling back to :8080.
func TestServeEnvironmentListenIsExplicit(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	defer func() { _ = busy.Close() }()
	withEnv(t, "TOMOSHIBI_HTTP_LISTEN="+busy.Addr().String())
	code, _, errOut := cli(t, "", "serve", "--data", t.TempDir())
	if code != 1 || !strings.Contains(errOut, "cannot listen") || strings.Contains(errOut, "*** Cannot listen") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

// The offline commands find the data directory and the pins of the
// environment too.
func TestOfflineUsesEnvironment(t *testing.T) {
	dir := t.TempDir()
	withEnv(t, "TOMOSHIBI_STORAGE_DATA_DIR="+dir, "TOMOSHIBI_IDS_NATIVE_START=7000000")
	out := mustCLI(t, password+"\n", "user", "create", "--email", taro, "--name", "Taro", "--password-stdin")
	if !strings.Contains(out, "id:      7000000") || !strings.Contains(out, "data:    "+dir) {
		t.Fatalf("output: %s", out)
	}
	withEnv(t, "TOMOSHIBI_STORAGE_DATA_DIR="+dir, "TOMOSHIBI_IDS_NATIVE_START=0")
	failCLI(t, 1, "", []string{"channel", "list"}, "TOMOSHIBI_IDS_NATIVE_START")
}
