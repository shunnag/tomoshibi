// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// writeFile writes a tomoshibi.toml into dir and returns its path.
func writeFile(t *testing.T, dir, body string) string {
	t.Helper()
	p := filepath.Join(dir, FileName)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func mustLoad(t *testing.T, o LoadOptions) *Loaded {
	t.Helper()
	l, err := Load(o)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return l
}

// loadErrors loads o and returns its errors (failing when there are none).
func loadErrors(t *testing.T, o LoadOptions) Errors {
	t.Helper()
	_, err := Load(o)
	var errs Errors
	if !errors.As(err, &errs) || len(errs) == 0 {
		t.Fatalf("Load: want Errors, got %v", err)
	}
	return errs
}

func TestLoadPrecedence(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "# comment\n[http]\nread_timeout_s = 40\nwrite_timeout_s = 41\nidle_timeout_s = 42\n")
	env := []string{"TOMOSHIBI_HTTP_READ_TIMEOUT_S=50", "TOMOSHIBI_HTTP_WRITE_TIMEOUT_S=51", "PATH=/bin"}
	flags := []FlagValue{{Key: "http.read_timeout_s", Flag: "--read-timeout-s", Values: []string{"70"}}}
	l := mustLoad(t, LoadOptions{File: path, Environ: env, Flags: flags})
	h := l.Bootstrap.HTTP
	if h.ReadTimeoutS != 70 || h.WriteTimeoutS != 51 || h.IdleTimeoutS != 42 || h.MaxConnections != 2048 {
		t.Fatalf("values: %+v", h)
	}
	for key, want := range map[string]string{
		"http.read_timeout_s":  "flag --read-timeout-s",
		"http.write_timeout_s": "environment variable TOMOSHIBI_HTTP_WRITE_TIMEOUT_S",
		"http.idle_timeout_s":  path + " line 5",
		"http.max_connections": "default",
	} {
		if got := l.Source(key).String(); got != want {
			t.Errorf("source of %s = %q, want %q", key, got, want)
		}
	}
	if !l.Explicit("http.idle_timeout_s") || l.Explicit("http.max_connections") {
		t.Error("Explicit")
	}
	if l.File != path || l.Searched != "" {
		t.Errorf("file %q searched %q", l.File, l.Searched)
	}
}

func TestLoadDefaultFileInDataDir(t *testing.T) {
	dir := t.TempDir()
	// No file: the defaults, and the path that was looked for.
	l := mustLoad(t, LoadOptions{Environ: []string{"TOMOSHIBI_STORAGE_DATA_DIR=" + dir}})
	if l.File != "" || l.Searched != filepath.Join(dir, FileName) || l.Bootstrap.Storage.DataDir != dir {
		t.Fatalf("file %q searched %q data %q", l.File, l.Searched, l.Bootstrap.Storage.DataDir)
	}
	// The file in the data directory named by a flag is read.
	writeFile(t, dir, "[server]\npublic_url = \"https://t.example.org\"\n[storage]\ndata_dir = \""+filepath.ToSlash(dir)+"\"\n")
	l = mustLoad(t, LoadOptions{Flags: []FlagValue{{Key: KeyStorageDataDir, Flag: "--data", Values: []string{dir}}}})
	if l.File != filepath.Join(dir, FileName) || l.Bootstrap.Server.PublicURL != "https://t.example.org" {
		t.Fatalf("file not read: %+v", l)
	}
	// It cannot move the data directory it was found in.
	writeFile(t, dir, "[storage]\ndata_dir = \"/somewhere/else\"\n")
	errs := loadErrors(t, LoadOptions{Environ: []string{"TOMOSHIBI_STORAGE_DATA_DIR=" + dir}})
	if errs[0].Key != KeyStorageDataDir || errs[0].Source.Line != 2 {
		t.Fatalf("errors: %v", errs)
	}
	// A file named with --config must exist.
	errs = loadErrors(t, LoadOptions{File: filepath.Join(dir, "missing.toml")})
	if errs[0].Source.String() != "flag --config" || !strings.Contains(errs[0].Ja, "設定ファイルを読めません") {
		t.Fatalf("errors: %v", errs)
	}
}

func TestLoadLists(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "[http]\nlisten = \":8080\"\ntrusted_proxies = [\"10.0.0.0/8\", \" 192.0.2.1 \"]\n[tls]\ndomains = [\"file.example\"]\n")
	l := mustLoad(t, LoadOptions{File: path, Environ: []string{"TOMOSHIBI_TLS_DOMAINS= a.example, b.example,,"}})
	if !reflect.DeepEqual(l.Bootstrap.HTTP.Listen, []string{":8080"}) ||
		!reflect.DeepEqual(l.Bootstrap.HTTP.TrustedProxies, []string{"10.0.0.0/8", "192.0.2.1"}) ||
		!reflect.DeepEqual(l.Bootstrap.TLS.Domains, []string{"a.example", "b.example"}) {
		t.Fatalf("lists: %+v %+v", l.Bootstrap.HTTP, l.Bootstrap.TLS)
	}
	// Repeated flags replace the list of the environment and the file.
	l = mustLoad(t, LoadOptions{File: path, Environ: []string{"TOMOSHIBI_HTTP_LISTEN=:1,:2"},
		Flags: []FlagValue{{Key: KeyHTTPListen, Flag: "--listen", Values: []string{"127.0.0.1:0", "127.0.0.1:0"}}}})
	if !reflect.DeepEqual(l.Bootstrap.HTTP.Listen, []string{"127.0.0.1:0", "127.0.0.1:0"}) {
		t.Fatalf("flag list: %v", l.Bootstrap.HTTP.Listen)
	}
	l = mustLoad(t, LoadOptions{File: path, Environ: []string{"TOMOSHIBI_HTTP_LISTEN=:1,:2"}})
	if !reflect.DeepEqual(l.Bootstrap.HTTP.Listen, []string{":1", ":2"}) {
		t.Fatalf("env list: %v", l.Bootstrap.HTTP.Listen)
	}
	// A list of anything but strings is an error with its line.
	path = writeFile(t, dir, "[http]\n\ntrusted_proxies = [1, 2]\n")
	errs := loadErrors(t, LoadOptions{File: path})
	if errs[0].Key != "http.trusted_proxies" || errs[0].Source.Line != 3 || !strings.Contains(errs[0].En, "list of strings") {
		t.Fatalf("errors: %v", errs)
	}
}

func TestLoadEmptyEnvIsUnset(t *testing.T) {
	l := mustLoad(t, LoadOptions{Environ: []string{"TOMOSHIBI_HTTP_READ_TIMEOUT_S=", "TOMOSHIBI_TLS_DOMAINS=", "TOMOSHIBI_READ_MAX_ROWS="}})
	if l.Bootstrap.HTTP.ReadTimeoutS != 60 || l.Explicit("http.read_timeout_s") || l.Explicit("tls.domains") || len(l.Pinned) != 0 {
		t.Fatalf("empty variables applied: %+v %v", l.Sources, l.Pinned)
	}
}

func TestLoadPinnedRuntime(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "[ingest]\nmax_body_bytes = 4096\n[read]\nmax_rows = 100\n[compat]\ndaily_cap_status = 413\n")
	env := []string{"TOMOSHIBI_READ_MAX_ROWS=5000", "TOMOSHIBI_NOTIFY_ALLOW_PRIVATE=on", "TOMOSHIBI_INSTANCE_TIMEZONE=Europe/Berlin"}
	l := mustLoad(t, LoadOptions{File: path, Environ: env})
	want := map[string]any{KeyIngestMaxBodyBytes: int64(4096), KeyReadMaxRows: int64(5000), KeyCompatDailyCapStatus: "413",
		KeyNotifyAllowPrivate: true, KeyInstanceTimezone: "Europe/Berlin"}
	if len(l.Pinned) != len(want) {
		t.Fatalf("pinned: %v", l.Pinned)
	}
	for k, v := range want {
		if l.Pinned[k].Value != v || l.Value(k) != v {
			t.Errorf("%s = %#v, want %#v", k, l.Pinned[k].Value, v)
		}
	}
	if s := l.Pinned[KeyIngestMaxBodyBytes].Source; s.Kind != SourceFile || s.Line != 2 {
		t.Errorf("source %+v", s)
	}
	if s := l.Pinned[KeyReadMaxRows].Source; s.Kind != SourceEnv || s.Name != "TOMOSHIBI_READ_MAX_ROWS" {
		t.Errorf("env does not outrank the file: %+v", s)
	}
	if l.Value(KeyQuotaMaxCh) != int64(100) || l.Explicit(KeyQuotaMaxCh) {
		t.Error("an unpinned runtime setting is not its default")
	}
	// The pins make a valid snapshot.
	m := map[string]any{}
	for k, p := range l.Pinned {
		m[k] = p.Value
	}
	if _, err := NewSnapshot(m); err != nil {
		t.Fatal(err)
	}
	// Invalid pins are errors naming their source, in both languages.
	for _, tc := range []struct {
		env, key, en, ja string
	}{
		{"TOMOSHIBI_READ_MAX_ROWS=0", KeyReadMaxRows, "must be at least 1", "1 以上"},
		{"TOMOSHIBI_READ_MAX_ROWS=many", KeyReadMaxRows, "an integer", "整数"},
		{"TOMOSHIBI_COMPAT_ZONELESS_T=jst", KeyCompatZonelessT, "one of utc, local", "のどれか"},
		{"TOMOSHIBI_PUBLIC_BOARDS=maybe", KeyPublicBoards, "true or false", "true か false"},
		{"TOMOSHIBI_INSTANCE_TIMEZONE=Mars/Base", KeyInstanceTimezone, "IANA", "IANA"},
		{"TOMOSHIBI_MAP_MAX_ZOOM=23", KeyMapMaxZoom, "at most 22", "22 以下"},
	} {
		errs := loadErrors(t, LoadOptions{Environ: []string{tc.env}})
		e := errs[0]
		name, _, _ := strings.Cut(tc.env, "=")
		if e.Key != tc.key || e.Source.Name != name || !strings.Contains(e.String(), tc.en) || !strings.Contains(e.Japanese(), tc.ja) ||
			!strings.Contains(e.Japanese(), "環境変数 "+name) || !strings.Contains(e.String(), "environment variable "+name) {
			t.Errorf("%s: %q / %q", tc.env, e.String(), e.Japanese())
		}
	}
}

func TestLoadErrorsNameTheirSource(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "[http]\nread_timeout_s = 10\n\n[tls]\nmode = \"on\"\n[log]\nlevel = \"loud\"\n")
	errs := loadErrors(t, LoadOptions{File: path, Environ: []string{"TOMOSHIBI_HTTP_WRITE_TIMEOUT_S=5"},
		Flags: []FlagValue{{Key: "http.max_connections", Flag: "--max-connections", Values: []string{"0"}}}})
	text := errs.Error()
	for _, want := range []string{
		"http.read_timeout_s = \"10\" (" + path + " line 2): must be at least 30",
		"http.read_timeout_s = \"10\"（" + path + " の 2 行目）: 30 以上にしてください",
		"http.write_timeout_s = \"5\" (environment variable TOMOSHIBI_HTTP_WRITE_TIMEOUT_S): must be at least 10",
		"http.max_connections = \"0\" (flag --max-connections): must be at least 1",
		"tls.mode = \"on\" (" + path + " line 5): one of off, acme, files, selfsigned",
		"log.level = \"loud\" (" + path + " line 7)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("errors lack %q:\n%s", want, text)
		}
	}
	// Wrong types and TOML syntax.
	path = writeFile(t, dir, "[http]\nmax_connections = \"many\"\n")
	if e := loadErrors(t, LoadOptions{File: path})[0]; e.Key != "http.max_connections" || e.En != wantInt || e.Source.Line != 2 {
		t.Errorf("type error: %+v", e)
	}
	path = writeFile(t, dir, "[http]\nmax_connections = 5\nidle_timeout_s = = 3\n")
	if e := loadErrors(t, LoadOptions{File: path})[0]; e.Key != "" || e.Source.Line != 3 || !strings.Contains(e.En, "not valid TOML") {
		t.Errorf("syntax error: %+v", e)
	}
	for _, env := range []string{"TOMOSHIBI_HTTP_LISTEN=8080", "TOMOSHIBI_HTTP_TRUSTED_PROXIES=10.0.0.0/33",
		"TOMOSHIBI_SERVER_PUBLIC_URL=tomoshibi.example.org", "TOMOSHIBI_STORAGE_ENGINE=postgres", "TOMOSHIBI_TLS_REDIRECT_UI=sometimes"} {
		name, _, _ := strings.Cut(env, "=")
		if e := loadErrors(t, LoadOptions{Environ: []string{env}})[0]; e.Source.Name != name {
			t.Errorf("%s: %+v", env, e)
		}
	}
}

func TestLoadUnknownKeysWarn(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "top = 1\n[http]\nlisten = [\":8080\"]\nlisten_typo = 3\n[nosuch]\nx = 1\n[http.deeper]\ny = 2\n")
	env := []string{"TOMOSHIBI_NOPE=1", "TOMOSHIBI_TEST_LOOPBACK_TARGETS=1", "TOMOSHIBI_DOMAIN=x", "TOMOSHIBI_PERF=1", "OTHER=1"}
	l := mustLoad(t, LoadOptions{File: path, Environ: env})
	var got []string
	for _, w := range l.Warnings {
		got = append(got, w.String())
	}
	want := []string{
		"top (" + path + " line 1): unknown setting; ignored",
		"http.listen_typo (" + path + " line 4): unknown setting; ignored",
		"nosuch.x (" + path + " line 6): unknown setting; ignored",
		"http.deeper (" + path + " line 7): unknown setting; ignored",
		"environment variable TOMOSHIBI_NOPE: not a Tomoshibi setting; ignored",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("warnings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !reflect.DeepEqual(l.Bootstrap.HTTP.Listen, []string{":8080"}) {
		t.Error("known keys next to unknown ones are not applied")
	}
	// Settings without effect in this version warn too.
	l = mustLoad(t, LoadOptions{Environ: []string{"TOMOSHIBI_ADMIN_LISTEN=:9090", "TOMOSHIBI_LOG_ACCESS=false"}})
	if len(l.Warnings) != 2 || l.Warnings[0].Key != "admin.listen" || l.Warnings[1].Key != "log.access" {
		t.Fatalf("no-effect warnings: %v", l.Warnings)
	}
}

func TestLoadSecretsNeverShown(t *testing.T) {
	l := mustLoad(t, LoadOptions{Environ: []string{"TOMOSHIBI_SMTP_PASSWORD=hunter2", "TOMOSHIBI_SMTP_HOST=mail.example.org"}})
	if l.Pinned[KeySMTPPassword].Value != "hunter2" {
		t.Fatal("secret not pinned")
	}
	var b strings.Builder
	if err := WriteEffective(&b, l); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if strings.Contains(out, "hunter2") || !strings.Contains(out, "password = \"(redacted)\" # environment variable TOMOSHIBI_SMTP_PASSWORD (pinned)") {
		t.Fatalf("secret not redacted:\n%s", out)
	}
	if !strings.Contains(out, "host = \"mail.example.org\" # environment variable TOMOSHIBI_SMTP_HOST (pinned)") {
		t.Fatal("pinned setting not shown")
	}
	// A secret of the wrong type is an error that does not quote it.
	dir := t.TempDir()
	path := writeFile(t, dir, "[smtp]\npassword = 12345678\n")
	e := loadErrors(t, LoadOptions{File: path})[0]
	if e.Value != "" || strings.Contains(e.String(), "12345678") || strings.Contains(e.Japanese(), "12345678") {
		t.Fatalf("secret quoted: %q", e.String())
	}
	if l.Invalid(KeySMTPPassword, "x", "x").Value != "" {
		t.Fatal("Invalid quotes a secret")
	}
}

func TestWriteEffective(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "[http]\nmax_connections = 100\n")
	l := mustLoad(t, LoadOptions{File: path, Environ: []string{"TOMOSHIBI_TLS_DOMAINS=a.example,b.example", "TOMOSHIBI_UI_POLL_MIN_S=7"},
		Flags: []FlagValue{{Key: KeyHTTPListen, Flag: "--listen", Values: []string{":9000"}}}})
	var b strings.Builder
	if err := WriteEffective(&b, l); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"# Configuration file: " + path,
		"listen = [\":9000\"] # flag --listen",
		"max_connections = 100 # " + path + " line 2",
		"domains = [\"a.example\", \"b.example\"] # environment variable TOMOSHIBI_TLS_DOMAINS",
		"read_timeout_s = 60 # default",
		"poll_min_s = 7 # environment variable TOMOSHIBI_UI_POLL_MIN_S (pinned)",
		"poll_max_s = 300 # default",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	// Every section appears once (the output is a TOML document).
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "[") {
			if seen[line] {
				t.Errorf("section %s twice", line)
			}
			seen[line] = true
		}
	}
	l = mustLoad(t, LoadOptions{Environ: []string{"TOMOSHIBI_STORAGE_DATA_DIR=" + dir + "/none"}})
	b.Reset()
	_ = WriteEffective(&b, l)
	if !strings.Contains(b.String(), "# Configuration file: none (") {
		t.Error("missing default file not reported")
	}
	// A Windows path is printed as a TOML basic string with its backslashes
	// escaped, and the output reads it back unchanged.
	win := `C:\tomoshibi\data`
	l = mustLoad(t, LoadOptions{Environ: []string{"TOMOSHIBI_STORAGE_DATA_DIR=" + win}})
	b.Reset()
	if err := WriteEffective(&b, l); err != nil {
		t.Fatal(err)
	}
	if want := `data_dir = "C:\\tomoshibi\\data" # environment variable TOMOSHIBI_STORAGE_DATA_DIR`; !strings.Contains(b.String(), want) {
		t.Errorf("output lacks %q:\n%s", want, b.String())
	}
	var doc struct {
		Storage struct {
			DataDir string `toml:"data_dir"`
		} `toml:"storage"`
	}
	if err := toml.Unmarshal([]byte(b.String()), &doc); err != nil {
		t.Errorf("the output is not a TOML document: %v", err)
	} else if doc.Storage.DataDir != win {
		t.Errorf("data_dir reads back as %q, want %q", doc.Storage.DataDir, win)
	}
}

// TestEnvNames checks that every setting has its own environment variable
// and that the documented examples hold.
func TestEnvNames(t *testing.T) {
	seen := map[string]string{}
	keys := append(BootstrapKeys(), func() []string {
		var r []string
		for _, s := range Registry {
			r = append(r, s.Key)
		}
		return r
	}()...)
	for _, k := range keys {
		n := EnvName(k)
		if prev, ok := seen[n]; ok {
			t.Errorf("%s and %s share %s", prev, k, n)
		}
		seen[n] = k
		if nonSettingEnv[n] {
			t.Errorf("%s is listed as a non-setting variable", n)
		}
	}
	for key, want := range map[string]string{"server.public_url": "TOMOSHIBI_SERVER_PUBLIC_URL", "tls.mode": "TOMOSHIBI_TLS_MODE",
		"tls.domains": "TOMOSHIBI_TLS_DOMAINS", "http.listen": "TOMOSHIBI_HTTP_LISTEN", "notify.allow_private": "TOMOSHIBI_NOTIFY_ALLOW_PRIVATE"} {
		if EnvName(key) != want || envKeys[want] != key {
			t.Errorf("%s: %s", key, EnvName(key))
		}
	}
	if len(BootstrapKeys()) != 28 {
		t.Errorf("bootstrap keys: %v", BootstrapKeys())
	}
}
