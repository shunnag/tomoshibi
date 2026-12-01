// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Command binsmoke is a smoke test of a built tomoshibi binary run as a
// separate process, as an operator runs it (CI jobs "test" and "windows"):
//
//	go run ./scripts/binsmoke -bin bin/tomoshibi        # Linux, macOS
//	go run ./scripts/binsmoke -bin bin/tomoshibi.exe    # Windows
//
// In a temporary directory it creates an administrator and channel 70001
// with the offline commands, starts "tomoshibi serve" on a free loopback
// port, checks /healthz, posts one point through /api/v2 and reads it back,
// makes a backup through the admin API and downloads it, stops the server,
// then runs "tomoshibi backup restore" into an empty directory and, with
// --force, over the original data directory (without --force that must
// fail), and reads the point back from a server started on each restored
// directory. Only the standard library is used; the server is stopped with
// an interrupt where the platform has one and is killed otherwise
// (Windows; -kill does the same elsewhere), so --force also replaces a data
// directory left by a killed server. Ids, keys and addresses are synthetic
// (CLEANROOM.md rule 3).
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	email    = "smoke@example.invalid"
	password = "binsmoke-only-Kq7v2"
	channel  = "70001"
	writeKey = "a1b2c3d4e5f60718"
	readKey  = "b2c3d4e5f6071829"
	value    = 23.5
)

func main() {
	bin := flag.String("bin", "", "tomoshibi binary to test (required)")
	keep := flag.Bool("keep", false, "keep the temporary directory (data directories, archive, server logs)")
	kill := flag.Bool("kill", false, "always kill the server instead of interrupting it (as on Windows)")
	flag.Parse()
	if *bin == "" || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: binsmoke -bin PATH [-keep] [-kill]")
		os.Exit(2)
	}
	exe, err := filepath.Abs(*bin)
	if err == nil {
		_, err = os.Stat(exe)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "binsmoke:", err)
		os.Exit(2)
	}
	work, err := os.MkdirTemp("", "tomoshibi-binsmoke-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "binsmoke:", err)
		os.Exit(1)
	}
	s := &smoke{exe: exe, work: work, kill: *kill}
	err = s.run()
	if *keep || err != nil {
		fmt.Printf("binsmoke: files kept in %s\n", work)
	} else {
		_ = os.RemoveAll(work)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "binsmoke: FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("binsmoke: PASS (healthz, ingest and read, backup, restore into an empty directory, restore --force)")
}

type smoke struct {
	exe  string
	work string
	kill bool // never interrupt, always kill
	logs int  // server starts so far, for the log file names
}

func (s *smoke) run() error {
	data := filepath.Join(s.work, "data")
	restored := filepath.Join(s.work, "restored")
	archive := filepath.Join(s.work, "backup.tar.gz")

	step("offline: administrator and channel " + channel)
	if _, err := s.cli(password+"\n", "user", "create", "--email", email, "--name", "Smoke", "--password-stdin", "--admin", "--data", data); err != nil {
		return err
	}
	if _, err := s.cli("", "channel", "create", "--owner", email, "--id", channel, "--write-key", writeKey, "--read-key", readKey, "--data", data); err != nil {
		return err
	}

	srv, err := s.start(data)
	if err != nil {
		return err
	}
	if err := srv.ingest(); err != nil {
		return srv.fail(err)
	}
	if err := srv.readBack(); err != nil {
		return srv.fail(err)
	}
	if err := srv.backup(archive); err != nil {
		return srv.fail(err)
	}
	if err := srv.stop(); err != nil {
		return err
	}

	step("restore into an empty directory")
	if _, err := s.cli("", "backup", "restore", "--from", archive, "--data", restored); err != nil {
		return err
	}
	if err := s.check(restored); err != nil {
		return err
	}

	step("restore into the populated data directory without --force (must fail)")
	if out, err := s.cli("", "backup", "restore", "--from", archive, "--data", data); err == nil {
		return fmt.Errorf("restore over a populated directory without --force succeeded:\n%s", out)
	}

	step("restore --force over the original data directory")
	if _, err := s.cli("", "backup", "restore", "--from", archive, "--data", data, "--force"); err != nil {
		return err
	}
	return s.check(data)
}

// check starts a server on dir, reads the point back and stops it.
func (s *smoke) check(dir string) error {
	srv, err := s.start(dir)
	if err != nil {
		return err
	}
	if err := srv.readBack(); err != nil {
		return srv.fail(err)
	}
	return srv.stop()
}

func step(msg string) { fmt.Println("== " + msg) }

// cli runs the binary with args (stdin when not empty) and returns its
// combined output; a non-zero exit is an error that carries the output.
func (s *smoke) cli(stdin string, args ...string) (string, error) {
	cmd := exec.Command(s.exe, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	fmt.Printf("$ tomoshibi %s\n%s", strings.Join(args, " "), out)
	if err != nil {
		return string(out), fmt.Errorf("tomoshibi %s: %v", args[0], err)
	}
	return string(out), nil
}

type server struct {
	kill    bool
	cmd     *exec.Cmd
	log     string
	base    string
	web     *http.Client
	done    chan error
	stopped bool
}

// start runs "tomoshibi serve" on dir and waits for /healthz.
func (s *smoke) start(dir string) (*server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	s.logs++
	log := filepath.Join(s.work, fmt.Sprintf("server-%d.log", s.logs))
	f, err := os.Create(log)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	step("serve --data " + dir + " on " + addr)
	cmd := exec.Command(s.exe, "serve", "--listen", addr, "--data", dir)
	cmd.Stdout, cmd.Stderr = f, f
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	jar, _ := cookiejar.New(nil)
	srv := &server{kill: s.kill, cmd: cmd, log: log, base: "http://" + addr, web: &http.Client{Jar: jar, Timeout: 30 * time.Second},
		done: make(chan error, 1)}
	go func() { srv.done <- cmd.Wait() }()
	deadline := time.Now().Add(30 * time.Second)
	for {
		status, body, err := srv.do("GET", "/healthz", nil)
		if err == nil && status == http.StatusOK && strings.TrimSpace(string(body)) == "ok" {
			return srv, nil
		}
		select {
		case werr := <-srv.done:
			srv.done <- werr
			return nil, srv.fail(fmt.Errorf("server exited before answering /healthz: %v", werr))
		case <-time.After(200 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return nil, srv.fail(errors.New("no answer on /healthz within 30 s"))
		}
	}
}

// do sends a request; a body is sent as JSON. Requests to the native API
// carry the header the web UI sends.
func (srv *server) do(method, path string, body any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, srv.base+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.HasPrefix(path, "/api/t1/") {
		req.Header.Set("X-Tomoshibi-Request", "1")
	}
	resp, err := srv.web.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, b, err
}

func (srv *server) expect(method, path string, body any, want int) ([]byte, error) {
	status, b, err := srv.do(method, path, body)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %v", method, path, err)
	}
	if status != want {
		return nil, fmt.Errorf("%s %s = %d, want %d: %s", method, path, status, want, b)
	}
	return b, nil
}

func (srv *server) ingest() error {
	step("POST /api/v2/channels/" + channel + "/data")
	b, err := srv.expect("POST", "/api/v2/channels/"+channel+"/data", map[string]any{"writeKey": writeKey, "d1": value}, http.StatusOK)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(b)) != "OK" {
		return fmt.Errorf("ingest answered %q", b)
	}
	return nil
}

func (srv *server) readBack() error {
	step("GET /api/v2/channels/" + channel + "/data?n=1")
	b, err := srv.expect("GET", "/api/v2/channels/"+channel+"/data?readKey="+readKey+"&n=1", nil, http.StatusOK)
	if err != nil {
		return err
	}
	var rows []map[string]any
	if err := json.Unmarshal(b, &rows); err != nil {
		return fmt.Errorf("read: %v: %s", err, b)
	}
	if len(rows) != 1 || rows[0]["d1"] != value {
		return fmt.Errorf("read back %s, want one row with d1 %v", b, value)
	}
	return nil
}

// backup logs in as the administrator, makes a backup through the admin
// API and saves the downloaded archive outside the data directory.
func (srv *server) backup(archive string) error {
	step("backup through the admin API")
	if _, err := srv.expect("POST", "/api/t1/session", map[string]any{"email": email, "password": password}, http.StatusOK); err != nil {
		return err
	}
	b, err := srv.expect("POST", "/api/t1/admin/backups", nil, http.StatusCreated)
	if err != nil {
		return err
	}
	var made struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(b, &made); err != nil || made.Name == "" {
		return fmt.Errorf("backup answer %s: %v", b, err)
	}
	b, err = srv.expect("GET", "/api/t1/admin/backups/"+url.PathEscape(made.Name), nil, http.StatusOK)
	if err != nil {
		return err
	}
	fmt.Printf("backup %s, %d bytes\n", made.Name, len(b))
	return os.WriteFile(archive, b, 0o600)
}

// stop interrupts the server, or kills it where an interrupt cannot be
// sent (Windows) or is not obeyed within 15 s, and waits for its exit, so
// that the lock of its data directory is released. Safe to call twice.
func (srv *server) stop() error {
	if srv.stopped {
		return nil
	}
	srv.stopped = true
	if srv.kill || srv.cmd.Process.Signal(os.Interrupt) != nil {
		_ = srv.cmd.Process.Kill()
	}
	var exit error // the exit status of a stopped server is not checked
	select {
	case exit = <-srv.done:
	case <-time.After(15 * time.Second):
		_ = srv.cmd.Process.Kill()
		exit = <-srv.done
	}
	_ = exit
	return nil
}

// fail stops the server and returns err with the end of its log.
func (srv *server) fail(err error) error {
	_ = srv.stop()
	b, _ := os.ReadFile(srv.log)
	if len(b) > 4000 {
		b = b[len(b)-4000:]
	}
	return fmt.Errorf("%v\n--- end of %s ---\n%s", err, srv.log, b)
}
