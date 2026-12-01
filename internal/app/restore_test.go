// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/backup"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// The backup and restore proof (docs/ja/operations.md, "make restore-proof")
// for the manual steps; cmd/tomoshibi/restore_proof_test.go proves the
// restore command, "tomoshibi backup restore". An instance with accounts,
// imported channels with their original ids and keys, a user key, a device
// key, a board with a chart and a notification target is backed up through
// the admin API; the archive is restored into an empty data directory with
// the documented manual steps (unpack the archive into the directory:
// "tar xzf <archive> -C <data>") and a server started on it must accept the
// old logins, the old device keys and still open the notification target,
// which is sealed with secrets.key.

// Synthetic values of the proof. The keys are not hex on purpose (imported
// keys keep any printable form).
const (
	restoreAdminEmail  = "akari@example.invalid"
	restoreAdminPass   = "correct horse battery"
	restoreMemberEmail = "hanako@example.invalid"
	restoreMemberPass  = "hanako password 1"
	restoreChannel     = 70001
	restoreWriteKey    = "Restore-WK-70001"
	restoreReadKey     = "Restore-RK-70001"
	restoreUserKey     = "restore_user_key_1"
	restoreDeviceKey   = "AA:BB:CC:DD:EE:01"
	restoreHook        = "https://hooks.example.invalid/tomoshibi/restore"
)

// restoreServer is an instance serving a data directory on a real TCP
// listener through the wire layer, as "tomoshibi serve" does.
type restoreServer struct {
	t    *testing.T
	a    *App
	base string
	errc chan error
}

func startRestoreServer(t *testing.T, dir string) *restoreServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := New(t.Context(), Options{DataDir: dir, Logger: quiet, Version: "test", PasswordParams: cheap,
		PublicURL: base, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second})
	if err != nil {
		_ = ln.Close()
		t.Fatalf("start on %s: %v", dir, err)
	}
	s := &restoreServer{t: t, a: a, base: base, errc: make(chan error, 1)}
	go func() { s.errc <- a.Serve(ln) }()
	t.Cleanup(s.stop)
	return s
}

// stop shuts the server down and closes the store, as on SIGTERM. Safe to
// call twice.
func (s *restoreServer) stop() {
	if s.a == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.a.Shutdown(ctx); err != nil {
		s.t.Errorf("shutdown: %v", err)
	}
	if err := <-s.errc; err != nil {
		s.t.Errorf("serve: %v", err)
	}
	if err := s.a.Close(); err != nil {
		s.t.Errorf("close: %v", err)
	}
	s.a = nil
}

// browser is a logged-out client of the web API with its own cookies.
func (s *restoreServer) browser() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: s.t, base: s.base, hc: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
}

// login returns a client logged in with email and password.
func (s *restoreServer) login(email, password string) *client {
	s.t.Helper()
	c := s.browser()
	c.expect("POST", "/api/t1/session", map[string]any{"email": email, "password": password}, nil, 200)
	return c
}

// device sends a request as a device does: no cookies, no browser headers.
func (s *restoreServer) device(method, path, body string) (int, string) {
	s.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, s.base+path, rd)
	if err != nil {
		s.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(b))
}

// restoreArchive is the documented manual restore: the archive's files are
// unpacked into dir, which must be empty (the server is stopped). Members
// named in skip are left out (to show what a lost file costs).
func restoreArchive(t *testing.T, archive []byte, dir string, skip ...string) []string {
	t.Helper()
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("restore target %s is not an empty directory (%v, %d entries)", dir, err, len(entries))
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var names []string
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
		if h.Typeflag != tar.TypeReg || h.Name != filepath.Base(h.Name) || strings.Contains(h.Name, "..") {
			t.Fatalf("unexpected archive member %q (type %c)", h.Name, h.Typeflag)
		}
		if slices.Contains(skip, h.Name) {
			continue
		}
		f, err := os.OpenFile(filepath.Join(dir, h.Name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, os.FileMode(h.Mode)&0o777)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(f, tr); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return names
}

type restoreTarget struct {
	ID          int64
	Name        string
	Usable      bool
	Problem     string
	ParamMasked string
}

func TestBackupRestore(t *testing.T) {
	// --- the original instance ---
	orig := startRestoreServer(t, t.TempDir())
	code, needed, err := orig.a.SetupCode(t.Context())
	if err != nil || !needed {
		t.Fatalf("setup code: %v %v", needed, err)
	}
	admin := orig.browser()
	admin.expect("POST", "/api/t1/setup", map[string]any{"code": code, "email": restoreAdminEmail,
		"password": restoreAdminPass, "name": "灯 管理者", "timezone": "Asia/Tokyo", "mapTiles": "none"}, nil, 201)
	admin.expect("POST", "/api/t1/admin/users", map[string]any{"email": restoreMemberEmail, "name": "佐藤 花子",
		"password": restoreMemberPass, "role": "member", "userKey": restoreUserKey}, nil, 201)

	// The channel keeps its number and keys (the web admin import, "同じ番号とキーで取り込む").
	var report struct {
		Items []struct {
			Kind, Result, Message string
			ID                    int64
		}
	}
	admin.expect("POST", "/api/t1/admin/import/channels", map[string]any{"channels": []map[string]any{{
		"id": restoreChannel, "owner": restoreMemberEmail, "writeKey": restoreWriteKey, "readKey": restoreReadKey,
		"name": "温室", "fields": []string{"温度", "湿度"}, "deviceKeys": []string{restoreDeviceKey},
	}}}, nil, 200).json(t, &report)
	for _, it := range report.Items {
		if it.Result == "rejected" {
			t.Fatalf("import rejected: %+v", report)
		}
	}

	member := orig.login(restoreMemberEmail, restoreMemberPass)
	ch := "/api/v2/channels/" + strconv.Itoa(restoreChannel)
	for i, body := range []string{
		`{"writeKey":"` + restoreWriteKey + `","d1":21.5,"d2":40}`,
		`{"writeKey":"` + restoreWriteKey + `","d1":22,"d2":41}`,
	} {
		if status, reply := orig.device("POST", ch+"/data", body); status != 200 {
			t.Fatalf("device post %d before the backup = %d %q", i, status, reply)
		}
	}
	var board struct{ ID int64 }
	member.expect("POST", "/api/t1/boards", map[string]any{"name": "復元の確認"}, nil, 201).json(t, &board)
	boardPath := "/api/t1/boards/" + strconv.FormatInt(board.ID, 10)
	var chart struct{ ID int64 }
	member.expect("POST", boardPath+"/charts", map[string]any{"channel": restoreChannel, "infotype": "data",
		"type": "line", "name": "温度", "left": 0, "top": 0, "width": 6,
		"options": map[string]any{"d1": "0", "d2": "1", "n": 10}}, nil, 201).json(t, &chart)
	var target restoreTarget
	member.expect("POST", "/api/t1/notify-targets", map[string]any{"name": "温室の通知", "service": "webhook",
		"preset": "generic", "param": restoreHook}, nil, 201).json(t, &target)
	if !target.Usable || target.ParamMasked == "" || target.ParamMasked == "…" {
		t.Fatalf("target before the backup: %+v", target)
	}

	// --- the backup, made and downloaded through the admin API ---
	var made struct{ Name string }
	admin.expect("POST", "/api/t1/admin/backups", nil, nil, 201).json(t, &made)
	if !backup.ValidName(made.Name) {
		t.Fatalf("backup name %q", made.Name)
	}
	dl := admin.expect("GET", "/api/t1/admin/backups/"+url.PathEscape(made.Name), nil, nil, 200)
	if ct := dl.header.Get("Content-Type"); ct != "application/gzip" {
		t.Fatalf("backup download Content-Type %q", ct)
	}
	archive := dl.body
	orig.stop()

	// --- restore into an empty data directory and start again ---
	dir := t.TempDir()
	names := restoreArchive(t, archive, dir)
	for _, want := range []string{sqlite.FileName, backup.SecretsName} {
		if !slices.Contains(names, want) {
			t.Fatalf("archive members %v lack %s", names, want)
		}
	}
	got := startRestoreServer(t, dir)

	t.Run("no first-run setup", func(t *testing.T) {
		var meta struct{ SetupNeeded bool }
		got.browser().expect("GET", "/api/t1/meta", nil, nil, 200).json(t, &meta)
		if meta.SetupNeeded {
			t.Fatal("the restored instance asks for the first-run setup")
		}
	})
	admin = got.login(restoreAdminEmail, restoreAdminPass)
	member = got.login(restoreMemberEmail, restoreMemberPass)

	t.Run("device keys of the original channel", func(t *testing.T) {
		if status, reply := got.device("POST", ch+"/data", `{"writeKey":"`+restoreWriteKey+`","d1":23.5,"d2":42}`); status != 200 || reply != "OK" {
			t.Fatalf("device post with the old write key = %d %q", status, reply)
		}
		if status, _ := got.device("POST", ch+"/data", `{"writeKey":"Wrong-WK-0000001","d1":1}`); status != 403 {
			t.Fatalf("device post with a wrong write key = %d, want 403", status)
		}
		status, reply := got.device("GET", ch+"/data?readKey="+restoreReadKey+"&n=5", "")
		if status != 200 || strings.Count(reply, `"created"`) != 3 || !strings.Contains(reply, "21.5") {
			t.Fatalf("read with the old read key = %d %s", status, reply)
		}
	})

	t.Run("user key and device key", func(t *testing.T) {
		q := "userKey=" + url.QueryEscape(restoreUserKey) + "&devKey=" + restoreDeviceKey
		status, reply := got.device("GET", "/api/v2/channels/?"+q+"&level=1", "")
		if want := `{"writeKey":"` + restoreWriteKey + `","ch":"70001"}`; status != 200 || reply != want {
			t.Fatalf("device-key lookup (level=1) = %d %s, want %s", status, reply, want)
		}
		status, reply = got.device("GET", "/api/v2/channels/?"+q, "")
		if status != 200 || !strings.HasPrefix(reply, `{"ch":"70001","readKey":"`+restoreReadKey+`","writeKey":"`+restoreWriteKey+`"`) {
			t.Fatalf("device-key lookup = %d %s", status, reply)
		}
		status, reply = got.device("GET", ch+"?userKey="+url.QueryEscape(restoreUserKey), "")
		if status != 200 || !strings.Contains(reply, `"writeKey":"`+restoreWriteKey+`"`) {
			t.Fatalf("getchannel by user key = %d %s", status, reply)
		}
		status, reply = got.device("GET", "/api/v2/channels/?userKey="+url.QueryEscape(restoreUserKey), "")
		if status != 200 || !strings.Contains(reply, `"ch":"70001"`) {
			t.Fatalf("channel list by user key = %d %s", status, reply)
		}
	})

	t.Run("notification target still opens", func(t *testing.T) {
		var list []restoreTarget
		member.expect("GET", "/api/t1/notify-targets", nil, nil, 200).json(t, &list)
		if len(list) != 1 || !list[0].Usable || list[0].Problem != "" || list[0].ParamMasked != target.ParamMasked {
			t.Fatalf("targets after the restore %+v, before %+v", list, target)
		}
	})

	t.Run("board and chart", func(t *testing.T) {
		var b struct {
			ID   int64
			Name string
		}
		member.expect("GET", boardPath, nil, nil, 200).json(t, &b)
		if b.Name != "復元の確認" {
			t.Fatalf("board %+v", b)
		}
		charts := member.expect("GET", boardPath+"/charts", nil, nil, 200)
		if !strings.Contains(string(charts.body), `"name":"温度"`) {
			t.Fatalf("charts %s", charts.body)
		}
		data := member.expect("GET", "/api/t1/charts/"+strconv.FormatInt(chart.ID, 10)+"/data", nil, nil, 200)
		for _, v := range []string{"21.5", "22", "23.5"} {
			if !bytes.Contains(data.body, []byte(v)) {
				t.Fatalf("chart data lacks %s: %s", v, data.body)
			}
		}
	})

	t.Run("the backups of the old instance are not in the archive", func(t *testing.T) {
		var list []struct{ Name string }
		admin.expect("GET", "/api/t1/admin/backups", nil, nil, 200).json(t, &list)
		if len(list) != 0 {
			t.Fatalf("restored instance lists backups %+v", list)
		}
	})
	got.stop()

	// Without secrets.key everything opens except the sealed secrets: the
	// notification target must be entered again. This shows that the check
	// above depends on the restored file.
	t.Run("without secrets.key the target cannot be opened", func(t *testing.T) {
		lost := t.TempDir()
		restoreArchive(t, archive, lost, backup.SecretsName)
		s := startRestoreServer(t, lost)
		m := s.login(restoreMemberEmail, restoreMemberPass)
		var list []restoreTarget
		m.expect("GET", "/api/t1/notify-targets", nil, nil, 200).json(t, &list)
		if len(list) != 1 || list[0].Usable || list[0].Problem != "unreadable" {
			t.Fatalf("targets without the old secrets.key %+v", list)
		}
		// The lookup hashes of user keys are rebuilt from the stored keys.
		status, reply := s.device("GET", "/api/v2/channels/?userKey="+url.QueryEscape(restoreUserKey)+"&devKey="+restoreDeviceKey+"&level=1", "")
		if status != 200 || !strings.Contains(reply, restoreWriteKey) {
			t.Fatalf("device-key lookup without the old secrets.key = %d %s", status, reply)
		}
	})
}
