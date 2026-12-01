// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/app"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/backup"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// The restore proof (docs/ja/operations.md section 2, "make restore-proof").
// An instance with an administrator, a member with a user key, a channel
// imported with its id, keys and a device key, points sent by a device and
// imported from a CSV file, a board with charts and a notification target
// whose secret is sealed with secrets.key is backed up through the admin
// API and the archive is downloaded. The documented restore command,
// "tomoshibi backup restore --from <archive> --data <dir>", run through the
// command line of this binary, puts it into an empty data directory: the
// files must be private (0700/0600), and a server started on the directory
// must accept the old logins, write and read keys, user key and device key,
// still hold the import batch, render the board and still open the
// notification target. Over a populated directory the command refuses
// without --force, refuses while a server uses the directory, and with
// --force keeps the previous data aside and carries the backups over into
// the restored directory, as it promises.
// internal/app/restore_test.go proves the manual steps (tar xzf).

// Synthetic values of the proof. The keys are not hex on purpose (imported
// keys keep any printable form).
const (
	proofAdminEmail  = "akari@example.invalid"
	proofAdminPass   = "correct horse battery"
	proofMemberEmail = "hanako@example.invalid"
	proofMemberPass  = "hanako password 1"
	proofChannel     = 70001
	proofWriteKey    = "Restore-WK-70001"
	proofReadKey     = "Restore-RK-70001"
	proofUserKey     = "restore_user_key_1"
	proofDeviceKey   = "AA:BB:CC:DD:EE:01"
	proofHook        = "https://hooks.example.invalid/tomoshibi/restore"
	// proofCSV is imported into the channel through the web API (UTC).
	proofCSV = "created,d1,d2\r\n2026-11-01T00:00:00.000Z,11.25,30\r\n2026-11-01T00:10:00.000Z,12.5,31\r\n"
)

// proofPasswords are cheap argon2id parameters; the hashes carry them, so
// the restored server verifies the old passwords with them too.
var proofPasswords = auth.Params{MemoryKiB: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

// proofServer is an instance serving a data directory on a real TCP
// listener through the wire layer, as "tomoshibi serve" does.
type proofServer struct {
	t    *testing.T
	a    *app.App
	base string
	errc chan error
}

func startProofServer(t *testing.T, dir string) *proofServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := app.New(t.Context(), app.Options{DataDir: dir, Logger: quiet, Version: "test", PasswordParams: proofPasswords,
		PublicURL: base, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second})
	if err != nil {
		_ = ln.Close()
		t.Fatalf("start on %s: %v", dir, err)
	}
	s := &proofServer{t: t, a: a, base: base, errc: make(chan error, 1)}
	go func() { s.errc <- a.Serve(ln) }()
	t.Cleanup(s.stop)
	return s
}

// stop shuts the server down and closes the store (and the lock of the
// data directory), as on SIGTERM. Safe to call twice.
func (s *proofServer) stop() {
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

// proofClient is a client of the web API with its own cookies.
type proofClient struct {
	base string
	hc   *http.Client
}

type proofReply struct {
	status int
	header http.Header
	body   []byte
}

func (r proofReply) json(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

func (s *proofServer) browser() *proofClient {
	jar, _ := cookiejar.New(nil)
	return &proofClient{base: s.base, hc: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
}

// login returns a client logged in with email and password.
func (s *proofServer) login(t *testing.T, email, password string) *proofClient {
	t.Helper()
	c := s.browser()
	c.expect(t, "POST", "/api/t1/session", map[string]any{"email": email, "password": password}, 200)
	return c
}

// send sends a request as the web UI does: state-changing requests carry
// the CSRF header and a same-origin Origin.
func (c *proofClient) send(t *testing.T, method, path, ctype string, body []byte) proofReply {
	t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if method != "GET" {
		req.Header.Set("X-Tomoshibi-Request", "1")
		req.Header.Set("Origin", c.base)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return proofReply{status: resp.StatusCode, header: resp.Header, body: b}
}

// expect sends body as JSON (nil: no body) and checks the status.
func (c *proofClient) expect(t *testing.T, method, path string, body any, status int) proofReply {
	t.Helper()
	var raw []byte
	ctype := ""
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			t.Fatal(err)
		}
		ctype = "application/json"
	}
	r := c.send(t, method, path, ctype, raw)
	if r.status != status {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, r.status, status, r.body)
	}
	return r
}

// upload posts a CSV file as the import dialog does (multipart, zone UTC).
func (c *proofClient) upload(t *testing.T, path, filename, content string, status int) proofReply {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("zone", "UTC")
	fw, _ := mw.CreateFormFile("file", filename)
	_, _ = io.WriteString(fw, content)
	_ = mw.Close()
	r := c.send(t, "POST", path, mw.FormDataContentType(), buf.Bytes())
	if r.status != status {
		t.Fatalf("upload %s = %d, want %d: %s", path, r.status, status, r.body)
	}
	return r
}

// device sends a request as a device does: no cookies, no browser headers.
func (s *proofServer) device(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, s.base+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(b))
}

// read returns the newest points of the proof channel, read with the read
// key as a device does.
func (s *proofServer) read(t *testing.T) string {
	t.Helper()
	status, reply := s.device(t, "GET", "/api/v2/channels/"+strconv.Itoa(proofChannel)+"/data?readKey="+proofReadKey+"&n=20", "")
	if status != 200 {
		t.Fatalf("read with the read key = %d %s", status, reply)
	}
	return reply
}

type proofTarget struct {
	ID          int64
	Name        string
	Usable      bool
	Problem     string
	ParamMasked string
}

// restoreLines are the lines the restore command prints on success.
const (
	restoredLine = "復元先 / Restored directory: "
	previousLine = "復元前のデータ / Previous data: "
)

// lineValue returns the rest of the line of out that starts with prefix.
func lineValue(t *testing.T, out, prefix string) string {
	t.Helper()
	for line := range strings.Lines(out) {
		if v, ok := strings.CutPrefix(line, prefix); ok {
			return strings.TrimRight(v, "\r\n")
		}
	}
	t.Fatalf("output lacks a line %q:\n%s", prefix, out)
	return ""
}

// checkRestored checks a data directory as the restore command leaves it:
// the database and secrets.key, the directory 0700 and the files 0600, and
// besides them only the folders carried over from the previous data by
// --force (carried; last-data). There is no lock file, except on Windows
// where --force replaced a populated directory (replaced): the restore holds
// the lock file of the data directory open, so it stays in place while the
// other entries are exchanged (internal/backup/install_windows.go), and it
// remains there, empty, as a stopped server leaves it.
func checkRestored(t *testing.T, dir string, replaced bool, carried ...string) {
	t.Helper()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		t.Fatalf("%s is not a directory", dir)
	}
	unix := runtime.GOOS != "windows" // Windows has no permission bits
	if unix && info.Mode().Perm() != 0o700 {
		t.Errorf("restored directory %s has mode %v, want 0700", dir, info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if slices.Contains(carried, e.Name()) { // last-data
			if !e.IsDir() {
				t.Errorf("carried %s is not a directory", e.Name())
			}
			continue
		}
		names = append(names, e.Name())
		fi, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		if !fi.Mode().IsRegular() {
			t.Errorf("restored %s is not a regular file (%v)", e.Name(), fi.Mode())
		} else if unix && fi.Mode().Perm() != 0o600 {
			t.Errorf("restored %s has mode %v, want 0600", e.Name(), fi.Mode().Perm())
		} else if e.Name() == sqlite.LockName && fi.Size() != 0 {
			t.Errorf("lock file %s holds %d bytes, want none", e.Name(), fi.Size())
		}
	}
	want := []string{backup.SecretsName, backup.DatabaseName}
	if replaced && !unix {
		want = append(want, sqlite.LockName)
	}
	if !slices.Equal(names, want) {
		t.Errorf("restored directory holds %v, want %v", names, want)
	}
}

// inTreeAfter is where a backup of the original directory is after
// --force carried the backups over (last-data).
func inTreeAfter(dir, name string) string { return filepath.Join(dir, "backups", name) }

// stages lists the staging and previous-data directories of the restore
// command beside dir.
func stages(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, prefix := range []string{".tomoshibi-restore-", ".tomoshibi-previous-"} {
		m, err := filepath.Glob(filepath.Join(filepath.Dir(dir), prefix+"*"))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, m...)
	}
	return out
}

// unpackArchive unpacks the members of a backup archive into dir (created
// 0700), leaving out skip: an unpacked backup as the restore command takes
// it with --from.
func unpackArchive(t *testing.T, archive []byte, dir, skip string) {
	t.Helper()
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag != tar.TypeReg || h.Name != filepath.Base(h.Name) || strings.Contains(h.Name, "..") {
			t.Fatalf("unexpected archive member %q (type %c)", h.Name, h.Typeflag)
		}
		if h.Name == skip {
			continue
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, h.Name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// secretsOf returns secrets.key from a backup archive.
func secretsOf(t *testing.T, archive []byte) []byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err != nil {
			t.Fatalf("archive without %s: %v", backup.SecretsName, err)
		}
		if h.Name == backup.SecretsName {
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
	}
}

func TestRestoreProof(t *testing.T) {
	// work holds the data directories side by side: the restore command
	// stages in, and keeps the previous data in, the parent of --data.
	work := t.TempDir()
	origDir := filepath.Join(work, "data")
	if err := os.Mkdir(origDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// --- the original instance, set up through the web API ---
	orig := startProofServer(t, origDir)
	code, needed, err := orig.a.SetupCode(t.Context())
	if err != nil || !needed {
		t.Fatalf("setup code: %v %v", needed, err)
	}
	admin := orig.browser()
	admin.expect(t, "POST", "/api/t1/setup", map[string]any{"code": code, "email": proofAdminEmail,
		"password": proofAdminPass, "name": "灯 管理者", "timezone": "Asia/Tokyo", "mapTiles": "none"}, 201)
	admin.expect(t, "POST", "/api/t1/admin/users", map[string]any{"email": proofMemberEmail, "name": "佐藤 花子",
		"password": proofMemberPass, "role": "member", "userKey": proofUserKey}, 201)

	// The channel keeps its number and keys (the admin import, "同じ番号とキーで取り込む").
	var report struct {
		Items []struct {
			Kind, Result, Message string
			ID                    int64
		}
	}
	admin.expect(t, "POST", "/api/t1/admin/import/channels", map[string]any{"channels": []map[string]any{{
		"id": proofChannel, "owner": proofMemberEmail, "writeKey": proofWriteKey, "readKey": proofReadKey,
		"name": "温室", "fields": []string{"温度", "湿度"}, "deviceKeys": []string{proofDeviceKey},
	}}}, 200).json(t, &report)
	for _, it := range report.Items {
		if it.Result == "rejected" {
			t.Fatalf("import rejected: %+v", report)
		}
	}

	member := orig.login(t, proofMemberEmail, proofMemberPass)
	ch := "/api/v2/channels/" + strconv.Itoa(proofChannel)
	for i, body := range []string{
		`{"writeKey":"` + proofWriteKey + `","d1":21.5,"d2":40}`,
		`{"writeKey":"` + proofWriteKey + `","d1":22,"d2":41}`,
	} {
		if status, reply := orig.device(t, "POST", ch+"/data", body); status != 200 {
			t.Fatalf("device post %d before the backup = %d %q", i, status, reply)
		}
	}

	// A CSV import batch, uploaded and committed through the web API.
	type batchJSON struct {
		ID    int64
		State string
		Rows  int64
	}
	var batch batchJSON
	member.upload(t, "/api/t1/channels/"+strconv.Itoa(proofChannel)+"/imports", "greenhouse.csv", proofCSV, 201).json(t, &batch)
	batchPath := "/api/t1/imports/" + strconv.FormatInt(batch.ID, 10)
	member.expect(t, "POST", batchPath+"/commit", map[string]any{}, 200).json(t, &batch)
	if batch.State != "committed" || batch.Rows != 2 {
		t.Fatalf("import batch after the commit: %+v", batch)
	}

	// A board with two charts.
	var board struct{ ID int64 }
	member.expect(t, "POST", "/api/t1/boards", map[string]any{"name": "復元の確認"}, 201).json(t, &board)
	boardPath := "/api/t1/boards/" + strconv.FormatInt(board.ID, 10)
	var line, gauge struct{ ID int64 }
	member.expect(t, "POST", boardPath+"/charts", map[string]any{"channel": proofChannel, "infotype": "data",
		"type": "line", "name": "温度", "left": 0, "top": 0, "width": 6,
		"options": map[string]any{"d1": "0", "d2": "1", "n": 10}}, 201).json(t, &line)
	member.expect(t, "POST", boardPath+"/charts", map[string]any{"channel": proofChannel, "type": "gauge", "name": "湿度",
		"options": map[string]any{"d2": "0", "GMin": 0, "GMax": 100}}, 201).json(t, &gauge)

	// A notification target: its webhook URL is sealed with secrets.key.
	var target proofTarget
	member.expect(t, "POST", "/api/t1/notify-targets", map[string]any{"name": "温室の通知", "service": "webhook",
		"preset": "generic", "param": proofHook}, 201).json(t, &target)
	if !target.Usable || target.ParamMasked == "" || target.ParamMasked == "…" {
		t.Fatalf("target before the backup: %+v", target)
	}

	// --- the backup, made and downloaded through the admin API ---
	var made struct{ Name string }
	admin.expect(t, "POST", "/api/t1/admin/backups", nil, 201).json(t, &made)
	if !backup.ValidName(made.Name) {
		t.Fatalf("backup name %q", made.Name)
	}
	dl := admin.expect(t, "GET", "/api/t1/admin/backups/"+url.PathEscape(made.Name), nil, 200)
	if ct := dl.header.Get("Content-Type"); ct != "application/gzip" {
		t.Fatalf("backup download Content-Type %q", ct)
	}
	archive := dl.body
	// Saved outside the data directory, as the guide has the operator do.
	archivePath := filepath.Join(work, "tomoshibi-backup.tar.gz")
	if err := os.WriteFile(archivePath, archive, 0o600); err != nil {
		t.Fatal(err)
	}

	// The command does nothing while a server uses the data directory.
	failCLI(t, 1, "", []string{"backup", "restore", "--from", archivePath, "--data", origDir, "--force"}, "使用中", "is in use")
	if left := stages(t, origDir); len(left) != 0 {
		t.Fatalf("a refused restore left %v", left)
	}

	// A point that arrives after the backup: the restored instance must not
	// have it, the data kept aside by --force must.
	if status, reply := orig.device(t, "POST", ch+"/data", `{"writeKey":"`+proofWriteKey+`","d1":99.5,"d2":99}`); status != 200 {
		t.Fatalf("device post after the backup = %d %q", status, reply)
	}
	orig.stop()

	// --- restore with the command into an empty data directory ---
	dir := filepath.Join(work, "restored")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	out := mustCLI(t, "", "backup", "restore", "--from", archivePath, "--data", dir)
	if got := lineValue(t, out, restoredLine); got != dir {
		t.Fatalf("restored directory %q, want %q", got, dir)
	}
	if strings.Contains(out, previousLine) {
		t.Fatalf("a restore into an empty directory reports previous data:\n%s", out)
	}
	checkRestored(t, dir, false)
	if left := stages(t, dir); len(left) != 0 {
		t.Fatalf("the restore left %v beside the data directory", left)
	}
	got := startProofServer(t, dir)

	t.Run("no first-run setup", func(t *testing.T) {
		var meta struct{ SetupNeeded bool }
		got.browser().expect(t, "GET", "/api/t1/meta", nil, 200).json(t, &meta)
		if meta.SetupNeeded {
			t.Fatal("the restored instance asks for the first-run setup")
		}
	})
	admin = got.login(t, proofAdminEmail, proofAdminPass)
	member = got.login(t, proofMemberEmail, proofMemberPass)

	t.Run("device keys of the original channel", func(t *testing.T) {
		if status, reply := got.device(t, "POST", ch+"/data", `{"writeKey":"`+proofWriteKey+`","d1":23.5,"d2":42}`); status != 200 || reply != "OK" {
			t.Fatalf("device post with the old write key = %d %q", status, reply)
		}
		if status, _ := got.device(t, "POST", ch+"/data", `{"writeKey":"Wrong-WK-0000001","d1":1}`); status != 403 {
			t.Fatalf("device post with a wrong write key = %d, want 403", status)
		}
		reply := got.read(t)
		// Newest first: the new point, the two of the device, the two imported.
		if strings.Count(reply, `"created"`) != 5 || strings.Contains(reply, "99.5") {
			t.Fatalf("read with the old read key: %s", reply)
		}
		last := -1
		for _, v := range []string{"23.5", "22", "21.5", "12.5", "11.25"} {
			i := strings.Index(reply, `"d1":`+v+",")
			if i <= last {
				t.Fatalf("read lacks d1=%s or has it out of order: %s", v, reply)
			}
			last = i
		}
	})

	t.Run("user key and device key", func(t *testing.T) {
		q := "userKey=" + url.QueryEscape(proofUserKey) + "&devKey=" + proofDeviceKey
		status, reply := got.device(t, "GET", "/api/v2/channels/?"+q+"&level=1", "")
		if want := `{"writeKey":"` + proofWriteKey + `","ch":"70001"}`; status != 200 || reply != want {
			t.Fatalf("device-key lookup (level=1) = %d %s, want %s", status, reply, want)
		}
		status, reply = got.device(t, "GET", "/api/v2/channels/?"+q, "")
		if status != 200 || !strings.HasPrefix(reply, `{"ch":"70001","readKey":"`+proofReadKey+`","writeKey":"`+proofWriteKey+`"`) {
			t.Fatalf("device-key lookup = %d %s", status, reply)
		}
		status, reply = got.device(t, "GET", ch+"?userKey="+url.QueryEscape(proofUserKey), "")
		if status != 200 || !strings.Contains(reply, `"writeKey":"`+proofWriteKey+`"`) {
			t.Fatalf("getchannel by user key = %d %s", status, reply)
		}
		status, reply = got.device(t, "GET", "/api/v2/channels/?userKey="+url.QueryEscape(proofUserKey), "")
		if status != 200 || !strings.Contains(reply, `"ch":"70001"`) {
			t.Fatalf("channel list by user key = %d %s", status, reply)
		}
	})

	t.Run("notification target still opens", func(t *testing.T) {
		var list []proofTarget
		member.expect(t, "GET", "/api/t1/notify-targets", nil, 200).json(t, &list)
		if len(list) != 1 || !list[0].Usable || list[0].Problem != "" || list[0].ParamMasked != target.ParamMasked {
			t.Fatalf("targets after the restore %+v, before %+v", list, target)
		}
	})

	t.Run("board and charts", func(t *testing.T) {
		var b struct {
			ID   int64
			Name string
		}
		member.expect(t, "GET", boardPath, nil, 200).json(t, &b)
		if b.Name != "復元の確認" {
			t.Fatalf("board %+v", b)
		}
		charts := member.expect(t, "GET", boardPath+"/charts", nil, 200)
		for _, name := range []string{`"name":"温度"`, `"name":"湿度"`} {
			if !bytes.Contains(charts.body, []byte(name)) {
				t.Fatalf("charts lack %s: %s", name, charts.body)
			}
		}
		data := member.expect(t, "GET", "/api/t1/charts/"+strconv.FormatInt(line.ID, 10)+"/data", nil, 200)
		for _, v := range []string{"21.5", "22", "23.5", "11.25", "12.5"} {
			if !bytes.Contains(data.body, []byte(v)) {
				t.Fatalf("line chart data lacks %s: %s", v, data.body)
			}
		}
		data = member.expect(t, "GET", "/api/t1/charts/"+strconv.FormatInt(gauge.ID, 10)+"/data", nil, 200)
		if !bytes.Contains(data.body, []byte(`"d2":42`)) {
			t.Fatalf("gauge data lacks the latest humidity 42: %s", data.body)
		}
	})

	t.Run("the backups of the old instance are not in the archive", func(t *testing.T) {
		var list []struct{ Name string }
		admin.expect(t, "GET", "/api/t1/admin/backups", nil, 200).json(t, &list)
		if len(list) != 0 {
			t.Fatalf("restored instance lists backups %+v", list)
		}
	})

	// Last, as it changes the data: the import batch came back with its
	// rows, so that rolling it back still removes exactly them.
	t.Run("import batch", func(t *testing.T) {
		var b batchJSON
		member.expect(t, "GET", batchPath, nil, 200).json(t, &b)
		if b.ID != batch.ID || b.State != "committed" || b.Rows != 2 {
			t.Fatalf("import batch after the restore %+v, before %+v", b, batch)
		}
		member.expect(t, "DELETE", batchPath, nil, 204)
		reply := got.read(t)
		if strings.Count(reply, `"created"`) != 3 || strings.Contains(reply, "11.25") || strings.Contains(reply, "12.5") {
			t.Fatalf("read after rolling the import back: %s", reply)
		}
	})
	got.stop()

	// --force over the populated original directory, from the archive in
	// its own backups folder: the previous data stays beside it.
	t.Run("--force keeps the previous data aside", func(t *testing.T) {
		inTree := filepath.Join(origDir, "backups", made.Name)
		args := []string{"backup", "restore", "--from", inTree, "--data", origDir}
		failCLI(t, 1, "", args, "not empty", "--force")
		if left := stages(t, origDir); len(left) != 0 {
			t.Fatalf("a refused restore left %v", left)
		}
		out := mustCLI(t, "", append(args, "--force")...)
		if got := lineValue(t, out, restoredLine); got != origDir {
			t.Fatalf("restored directory %q, want %q", got, origDir)
		}
		prev := lineValue(t, out, previousLine)
		prefix := ".tomoshibi-restore-"
		if runtime.GOOS == "windows" {
			prefix = ".tomoshibi-previous-"
		}
		if filepath.Dir(prev) != filepath.Dir(origDir) || !strings.HasPrefix(filepath.Base(prev), prefix) {
			t.Fatalf("previous data at %s, want %s* beside %s", prev, prefix, origDir)
		}
		for _, name := range []string{backup.DatabaseName, backup.SecretsName} {
			if fi, err := os.Stat(filepath.Join(prev, name)); err != nil || !fi.Mode().IsRegular() {
				t.Errorf("previous data lacks %s: %v", name, err)
			}
		}
		// --- last-data: the backups stay with the restored data, and the
		// command says so ---
		if got, err := os.ReadFile(inTreeAfter(origDir, made.Name)); err != nil || !bytes.Equal(got, archive) {
			t.Errorf("backups not carried into the restored directory: %v", err)
		}
		if !strings.Contains(out, "Moved from the previous data: "+filepath.Join(origDir, "backups")) {
			t.Errorf("the output does not name the carried backups:\n%s", out)
		}
		checkRestored(t, origDir, true, "backups")
		// --- end last-data ---

		s := startProofServer(t, origDir)
		s.login(t, proofMemberEmail, proofMemberPass)
		if reply := s.read(t); strings.Count(reply, `"created"`) != 4 || strings.Contains(reply, "99.5") || !strings.Contains(reply, "21.5") {
			t.Fatalf("data after --force: %s", reply)
		}
		s.stop()

		p := startProofServer(t, prev)
		p.login(t, proofMemberEmail, proofMemberPass)
		if reply := p.read(t); strings.Count(reply, `"created"`) != 5 || !strings.Contains(reply, "99.5") {
			t.Fatalf("data kept aside by --force: %s", reply)
		}
		p.stop()
	})

	// A backup without secrets.key would lose the sealed secrets (the
	// notification target's URL): the command refuses it and writes
	// nothing. (internal/app/restore_test.go shows what such a data
	// directory, unpacked by hand, looks like: the target is unreadable.)
	t.Run("a backup without secrets.key is refused", func(t *testing.T) {
		src := filepath.Join(work, "unpacked")
		unpackArchive(t, archive, src, backup.SecretsName)
		// A parent of its own: work holds the previous data of --force.
		lost := filepath.Join(t.TempDir(), "lost")
		failCLI(t, 1, "", []string{"backup", "restore", "--from", src, "--data", lost}, "requires secrets.key")
		if _, err := os.Lstat(lost); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a refused restore created %s: %v", lost, err)
		}
		if left := stages(t, lost); len(left) != 0 {
			t.Fatalf("a refused restore left %v", left)
		}
		// With the key beside the database, the same unpacked backup restores.
		if err := os.WriteFile(filepath.Join(src, backup.SecretsName), secretsOf(t, archive), 0o600); err != nil {
			t.Fatal(err)
		}
		mustCLI(t, "", "backup", "restore", "--from", src, "--data", lost)
		checkRestored(t, lost, false)
		s := startProofServer(t, lost)
		m := s.login(t, proofMemberEmail, proofMemberPass)
		var list []proofTarget
		m.expect(t, "GET", "/api/t1/notify-targets", nil, 200).json(t, &list)
		if len(list) != 1 || !list[0].Usable || list[0].ParamMasked != target.ParamMasked {
			t.Fatalf("targets restored from the unpacked backup %+v", list)
		}
	})
}
