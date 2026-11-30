// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/importer"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// Synthetic identifiers only (CLEANROOM.md): keys from
// compat-tests/synthetic-allowlist.txt, addresses under example.invalid.
const (
	taro       = "taro@example.invalid"
	hanako     = "hanako@example.invalid"
	password   = "correct horse battery"
	writeKey1  = "a1b2c3d4e5f60718"
	readKey1   = "b2c3d4e5f6071829"
	writeKey2  = "c3d4e5f607182930"
	writeKey3  = "d2c3b4a596877869"
	readKey3   = "e1d2c3b4a5968778"
	userKey1   = "0a1b2c3d4e5f607182"
	userKey2   = "9f8e7d6c5b4a392817"
	lockedJa   = "動いている Tomoshibi サーバーが使っています"
	lockedEn   = "is in use by a running Tomoshibi server"
	lockedWeb  = "web admin pages will offer the same function"
	devKey1    = "AA:BB:CC:DD:EE:01"
	devKey2    = "AA:BB:CC:DD:EE:02"
	nativeBase = 1_000_000
)

// cli runs the command line with stdin and returns the exit status and
// both outputs.
func cli(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(t.Context(), args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

// mustCLI runs the command line and fails the test on a non-zero status.
func mustCLI(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	code, out, errOut := cli(t, stdin, args...)
	if code != 0 {
		t.Fatalf("%v: exit %d\nstdout: %s\nstderr: %s", args, code, out, errOut)
	}
	return out
}

// failCLI runs the command line and checks the status and that stderr
// contains every want.
func failCLI(t *testing.T, code int, stdin string, args []string, want ...string) string {
	t.Helper()
	got, out, errOut := cli(t, stdin, args...)
	if got != code {
		t.Fatalf("%v: exit %d, want %d\nstdout: %s\nstderr: %s", args, got, code, out, errOut)
	}
	for _, w := range want {
		if !strings.Contains(errOut, w) {
			t.Errorf("%v: stderr lacks %q:\n%s", args, w, errOut)
		}
	}
	return errOut
}

// newData returns a data directory with the users taro (admin, user key)
// and hanako.
func newData(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mustCLI(t, password+"\n", "user", "create", "--data", dir, "--email", taro, "--name", "Taro", "--password-stdin", "--admin", "--user-key", userKey1)
	mustCLI(t, password+"\n", "user", "create", "--data", dir, "--email", hanako, "--name", "Hanako", "--password-stdin")
	return dir
}

// withStore opens the data directory directly and closes it again before
// returning (the lock would otherwise keep the commands out).
func withStore(t *testing.T, dir string, fn func(db *sqlite.DB)) {
	t.Helper()
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	fn(db)
}

// verifyPHC checks password against an argon2id PHC string independently
// of hashPassword.
func verifyPHC(t *testing.T, phc, password string) bool {
	t.Helper()
	parts := strings.Split(phc, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		t.Fatalf("not an argon2id PHC string: %q", phc)
	}
	var m, it uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &it, &p); err != nil {
		t.Fatalf("parameters %q: %v", parts[3], err)
	}
	if m != 19*1024 || it != 2 || p != 1 {
		t.Errorf("parameters m=%d t=%d p=%d, want DESIGN 11.2 m=19456 t=2 p=1", m, it, p)
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(salt) < 16 || len(want) < 32 {
		t.Fatalf("salt or hash: %q", phc)
	}
	return bytes.Equal(argon2.IDKey([]byte(password), salt, it, m, p, uint32(len(want))), want)
}

func TestUserCreate(t *testing.T) {
	dir := t.TempDir()
	out := mustCLI(t, password+"\r\n", "user", "create", "--data", dir, "--email", taro, "--name", "太郎", "--password-stdin", "--admin", "--user-key", userKey1)
	for _, w := range []string{"user created", "role:    admin", "userKey: " + userKey1, "email:   " + taro} {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
	out = mustCLI(t, "another password", "user", "create", "--email", hanako, "--password-stdin", "--name", "Hanako", "--data", dir)
	if !strings.Contains(out, "role:    member") || !strings.Contains(out, "userKey: -") {
		t.Errorf("member without key:\n%s", out)
	}
	withStore(t, dir, func(db *sqlite.DB) {
		u, err := db.Users().ByEmail(t.Context(), taro)
		if err != nil {
			t.Fatal(err)
		}
		if u.Role != domain.RoleAdmin || u.State != domain.UserActive || u.UserKey != userKey1 || u.Name != "太郎" || u.ID < nativeBase {
			t.Errorf("stored user: %+v", u)
		}
		if !verifyPHC(t, u.PasswordHash, password) || verifyPHC(t, u.PasswordHash, password+"x") {
			t.Error("the stored hash does not verify the password (trailing CRLF must be dropped)")
		}
		h, err := db.Users().ByEmail(t.Context(), hanako)
		if err != nil || h.Role != domain.RoleMember || h.UserKey != "" || !verifyPHC(t, h.PasswordHash, "another password") {
			t.Errorf("hanako: %+v %v", h, err)
		}
		// The imported key is found through its lookup hash, which the
		// CLI filled like every other write path (devices use the key at
		// once, SPEC 1.8).
		if k, err := db.Users().ByUserKey(t.Context(), userKey1); err != nil || k.ID != u.ID {
			t.Errorf("ByUserKey after user create = %+v, %v", k, err)
		}
	})
	if fi, err := os.Stat(filepath.Join(dir, sqlite.SecretsName)); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Errorf("secrets.key after the first offline command: %v, %v", fi, err)
	}

	base := []string{"user", "create", "--data", dir, "--name", "X", "--password-stdin"}
	with := func(extra ...string) []string { return append(append([]string{}, base...), extra...) }
	failCLI(t, 1, password, with("--email", "TARO@example.invalid"), "already exists", "すでにいます")
	failCLI(t, 1, "short\n", with("--email", "a@example.invalid"), "at least 8 characters")
	failCLI(t, 1, "two\nlines here\n", with("--email", "a@example.invalid"), "one line")
	failCLI(t, 1, "a@example.invalid\n", with("--email", "a@example.invalid"), "cannot be the password")
	failCLI(t, 1, password, with("--email", "a@example.invalid", "--user-key", "bad key!"), "user key must have")
	failCLI(t, 1, password, with("--email", "a@example.invalid", "--user-key", userKey1), "belongs to another user")
	failCLI(t, 1, password, with("--email", "not-an-address"), "is not an e-mail address")
	failCLI(t, 1, password, []string{"user", "create", "--data", dir, "--email", "a@example.invalid", "--name", strings.Repeat("名", 33), "--password-stdin"}, "at most 32 characters")
	failCLI(t, 2, password, []string{"user", "create", "--data", dir, "--email", "a@example.invalid", "--name", "X"}, "--password-stdin is required")
	failCLI(t, 2, password, []string{"user", "create", "--data", dir, "--name", "X", "--password-stdin"}, "--email is required")
	failCLI(t, 2, "", []string{"user"}, "usage: tomoshibi user create")
	withStore(t, dir, func(db *sqlite.DB) {
		if n, err := db.Users().Count(t.Context()); err != nil || n != 2 {
			t.Errorf("users after the failures: %d %v, want 2", n, err)
		}
	})
}

var chRE = regexp.MustCompile(`(?m)^  ch:\s+(\d+)$`)

func TestChannelCreateAndList(t *testing.T) {
	dir := newData(t)
	out := mustCLI(t, "", "channel", "create", "--data", dir, "--owner", taro, "--name", "温室", "--field", "d1=温度", "--field", "d2=湿度")
	m := chRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no ch in the output:\n%s", out)
	}
	native, _ := strconv.ParseInt(m[1], 10, 64)
	if native < nativeBase || strings.Count(out, "(新しく作成 / generated)") != 2 {
		t.Errorf("native channel:\n%s", out)
	}
	out = mustCLI(t, "", "channel", "create", "--data", dir, "--owner", taro, "--id", "70001", "--write-key", writeKey1, "--read-key", readKey1, "--name", "imported")
	if !strings.Contains(out, "ch:       70001") || !strings.Contains(out, "writeKey: "+writeKey1+"\n") || strings.Contains(out, "generated") {
		t.Errorf("imported channel:\n%s", out)
	}
	// A key that is not 16 hex is legal with a warning; a missing read key is generated.
	_, out, errOut := cli(t, "", "channel", "create", "--data", dir, "--owner", hanako, "--id", "70003", "--write-key", "ABCDEF-12")
	if !strings.Contains(errOut, "warning: writeKey") || !strings.Contains(out, "ch:       70003") || !strings.Contains(out, "readKey:") {
		t.Errorf("non-hex key: %s %s", out, errOut)
	}

	failCLI(t, 1, "", []string{"channel", "create", "--data", dir, "--owner", taro, "--id", "70001", "--write-key", writeKey2}, "channel id 70001 is already in use")
	failCLI(t, 1, "", []string{"channel", "create", "--data", dir, "--owner", "nobody@example.invalid"}, "there is no user nobody@example.invalid")
	failCLI(t, 1, "", []string{"channel", "create", "--data", dir, "--owner", taro, "--id", "70004", "--write-key", "a b"}, "not allowed")
	failCLI(t, 1, "", []string{"channel", "create", "--data", dir, "--owner", taro, "--id", "70004", "--write-key", "a1b2c3d4e5f60718zz"}, "1 to 17 characters")
	failCLI(t, 1, "", []string{"channel", "create", "--data", dir, "--owner", taro, "--id", "2147483648", "--write-key", writeKey2}, "out of range")
	failCLI(t, 2, "", []string{"channel", "create", "--data", dir, "--owner", taro, "--id", "70004"}, "needs its write key")
	failCLI(t, 2, "", []string{"channel", "create", "--data", dir, "--owner", taro, "--field", "d9=x"})
	failCLI(t, 2, "", []string{"channel", "create", "--data", dir}, "--owner is required")
	failCLI(t, 2, "", []string{"channel"}, "usage:")

	withStore(t, dir, func(db *sqlite.DB) {
		c, err := db.Channels().Get(t.Context(), 70001)
		if err != nil || c.WriteKey != writeKey1 || c.ReadKey != readKey1 || c.Name != "imported" || c.DefaultBoard == 0 {
			t.Errorf("channel 70001: %+v %v", c, err)
		}
		n, err := db.Channels().Get(t.Context(), native)
		if err != nil || n.Fields[0].Name != "温度" || n.Fields[1].Name != "湿度" || n.Fields[2] != (domain.Field{Color: "3"}) ||
			!importer.IsLowerHex(n.WriteKey, 16) || !importer.IsLowerHex(n.ReadKey, 16) || n.DefaultBoard == 0 {
			t.Errorf("native channel: %+v %v", n, err)
		}
		if _, err := db.Channels().Get(t.Context(), 70004); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("a refused channel was created: %v", err)
		}
	})

	out = mustCLI(t, "", "channel", "list", "--data", dir)
	for _, w := range []string{"ch ", "writeKey", "70001", writeKey1, readKey1, strconv.FormatInt(native, 10), taro, hanako, "70003"} {
		if !strings.Contains(out, w) {
			t.Errorf("list lacks %q:\n%s", w, out)
		}
	}
	out = mustCLI(t, "", "channel", "list", "--data", dir, "--owner", hanako)
	if !strings.Contains(out, "70003") || strings.Contains(out, "70001") {
		t.Errorf("list --owner:\n%s", out)
	}
	failCLI(t, 1, "", []string{"channel", "list", "--data", dir, "--owner", "nobody@example.invalid"}, "there is no user")

	missing := filepath.Join(t.TempDir(), "nothing-here")
	failCLI(t, 1, "", []string{"channel", "list", "--data", missing}, "no Tomoshibi data in")
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("channel list created the data directory: %v", err)
	}
}

func TestChannelListEmpty(t *testing.T) {
	dir := newData(t)
	if out := mustCLI(t, "", "channel", "list", "--data", dir); !strings.Contains(out, "no channels yet") {
		t.Errorf("empty list: %q", out)
	}
}

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestChannelImport(t *testing.T) {
	dir := newData(t)
	manifest := writeFile(t, "channels.csv", "\xef\xbb\xbfch,Owner,writeKey,readKey,name,d1,devkeys\r\n"+
		"70001,"+taro+","+writeKey1+","+readKey1+",\"温室, 東\",温度,"+devKey1+";"+devKey2+"\r\n"+
		"70002,"+hanako+","+writeKey2+",,倉庫,,\r\n")

	out := mustCLI(t, "", "channel", "import", "--data", dir, "--file", manifest, "--dry-run")
	if !strings.Contains(out, "dry run: 2 channel(s) can be imported") || !strings.Contains(out, "(generated)") {
		t.Errorf("dry run:\n%s", out)
	}
	withStore(t, dir, func(db *sqlite.DB) {
		if _, err := db.Channels().Get(t.Context(), 70001); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("the dry run wrote: %v", err)
		}
	})

	out = mustCLI(t, "", "channel", "import", "--data", dir, "--file", manifest)
	if !strings.Contains(out, "2 channel(s) imported") {
		t.Errorf("import:\n%s", out)
	}
	withStore(t, dir, func(db *sqlite.DB) {
		c, err := db.Channels().Get(t.Context(), 70001)
		if err != nil || c.Name != "温室, 東" || c.Fields[0].Name != "温度" || c.WriteKey != writeKey1 || c.ReadKey != readKey1 ||
			strings.Join(c.DevKeys, " ") != devKey1+" "+devKey2 || c.DefaultBoard == 0 {
			t.Errorf("70001: %+v %v", c, err)
		}
		d, err := db.Channels().Get(t.Context(), 70002)
		if err != nil || !importer.IsLowerHex(d.ReadKey, 16) || d.WriteKey != writeKey2 || len(d.DevKeys) != 0 {
			t.Errorf("70002: %+v %v", d, err)
		}
		if u, _ := db.Users().ByEmail(t.Context(), hanako); u.ID != d.UserID {
			t.Errorf("70002 owner %d, want %d", d.UserID, u.ID)
		}
	})

	// Every problem is reported at once and nothing is written.
	bad := writeFile(t, "bad.csv", "ch,owner,writeKey,devkeys\n"+
		"70010,"+taro+","+writeKey3+",\n"+
		"70011,nobody@example.invalid,"+writeKey3+",\n"+
		"70010,"+taro+","+writeKey3+",\n"+
		"70012,"+taro+",bad key,\n"+
		"70013,"+taro+","+writeKey3+","+devKey1+"\n"+
		"70001,"+hanako+","+writeKey3+",\n"+
		"x,"+taro+","+writeKey3+",\n"+
		"70014,"+taro+",,\n")
	failCLI(t, 1, "", []string{"channel", "import", "--data", dir, "--file", bad},
		"line 3: there is no user nobody@example.invalid", "line 4: channel id 70010 appears twice", "line 5: writeKey contains",
		"line 6: device key \""+devKey1+"\" is already used by channel 70001", "line 7: channel id 70001 is already in use",
		"line 8: channel id \"x\"", "line 9: writeKey is missing", "nothing was imported", "3 行目")
	withStore(t, dir, func(db *sqlite.DB) {
		if _, err := db.Channels().Get(t.Context(), 70010); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("a manifest with errors imported channel 70010: %v", err)
		}
	})

	// Device keys are unique per owner within the manifest too.
	dup := writeFile(t, "dup.csv", "ch,owner,writeKey,devkeys\n70020,"+hanako+","+writeKey3+",k1\n70021,"+hanako+","+writeKey3+",k1\n")
	failCLI(t, 1, "", []string{"channel", "import", "--data", dir, "--file", dup}, "line 3: device key \"k1\" is also used by the channel of line 2")

	failCLI(t, 1, "", []string{"channel", "import", "--data", dir, "--file", writeFile(t, "c.csv", "ch,owner,writekey,colour\n")}, "unknown column \"colour\"")
	failCLI(t, 1, "", []string{"channel", "import", "--data", dir, "--file", writeFile(t, "c.csv", "ch,owner\n70030,"+taro+"\n")}, "the header needs a writeKey column")
	failCLI(t, 1, "", []string{"channel", "import", "--data", dir, "--file", writeFile(t, "c.csv", "ch,owner,writeKey\n")}, "lists no channels")
	failCLI(t, 1, "", []string{"channel", "import", "--data", dir, "--file", writeFile(t, "c.json", `{"ch":1}`)}, "array of objects")
	failCLI(t, 1, "", []string{"channel", "import", "--data", dir, "--file", writeFile(t, "c.json", `[{"ch":70030,"owner":"`+taro+`","writeKey":"`+writeKey3+`","colour":"red"}]`)}, "unknown field")
	failCLI(t, 1, "", []string{"channel", "import", "--data", dir, "--file", filepath.Join(dir, "missing.csv")}, "cannot open")
	failCLI(t, 2, "", []string{"channel", "import", "--data", dir}, "--file is required")

	// A JSON manifest on standard input; ch may be a number or a string.
	js := `[{"ch":70040,"owner":"` + taro + `","writeKey":"` + writeKey3 + `","readKey":"` + readKey3 + `","d2":"湿度","devkeys":["k2"]},
	        {"ch":"70041","owner":"` + hanako + `","writeKey":"` + writeKey3 + `"}]`
	out = mustCLI(t, js, "channel", "import", "--data", dir, "--file", "-")
	if !strings.Contains(out, "2 channel(s) imported") {
		t.Errorf("JSON import:\n%s", out)
	}
	withStore(t, dir, func(db *sqlite.DB) {
		c, err := db.Channels().Get(t.Context(), 70040)
		if err != nil || c.Fields[1].Name != "湿度" || c.ReadKey != readKey3 || len(c.DevKeys) != 1 {
			t.Errorf("70040: %+v %v", c, err)
		}
		if _, err := db.Channels().Get(t.Context(), 70041); err != nil {
			t.Errorf("70041: %v", err)
		}
	})
}

// failingStore makes the n-th Channels().Create fail.
type failingStore struct {
	store.Store
	calls  *int
	failAt int
}

func (f failingStore) Channels() store.Channels {
	return failingChannels{Channels: f.Store.Channels(), calls: f.calls, failAt: f.failAt}
}

type failingChannels struct {
	store.Channels
	calls  *int
	failAt int
}

func (f failingChannels) Create(ctx context.Context, c store.ChannelCreate) (domain.Channel, *domain.Board, error) {
	*f.calls++
	if *f.calls == f.failAt {
		return domain.Channel{}, nil, errors.New("injected failure")
	}
	return f.Channels.Create(ctx, c)
}

// TestImportRollback: when a create fails after validation, the channels
// created before it and their default boards are removed again.
func TestImportRollback(t *testing.T) {
	dir := newData(t)
	withStore(t, dir, func(db *sqlite.DB) {
		ctx := t.Context()
		owner, err := db.Users().ByEmail(ctx, taro)
		if err != nil {
			t.Fatal(err)
		}
		settings, err := loadSettings(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		st := failingStore{Store: db, calls: &calls, failAt: 3}
		p := importer.NewPlanner(st, settings, time.Now())
		var plans []importer.PlannedChannel
		for i, id := range []int64{70001, 70002, 70003} {
			pc, _, errs := p.Plan(ctx, importer.ChannelSpec{ID: id, Owner: taro, WriteKey: writeKey1, DevKeys: []string{fmt.Sprint("k", i)}})
			if len(errs) > 0 {
				t.Fatal(errs)
			}
			plans = append(plans, pc)
		}
		_, err = importer.CreateAll(ctx, st, plans)
		var pr *problem
		if !errors.As(err, &pr) || !strings.Contains(pr.En, "injected failure") || !strings.Contains(pr.En, "removed again") {
			t.Fatalf("createAll: %v", err)
		}
		for _, id := range []int64{70001, 70002, 70003} {
			if _, err := db.Channels().Get(ctx, id); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("channel %d survived the rollback: %v", id, err)
			}
		}
		if bs, err := db.Boards().ListByUser(ctx, owner.ID); err != nil || len(bs) != 0 {
			t.Errorf("default boards survived the rollback: %d %v", len(bs), err)
		}
		if keys, err := db.Channels().DeviceKeys(ctx, owner.ID); err != nil || len(keys) != 0 {
			t.Errorf("device keys survived the rollback: %v %v", keys, err)
		}
	})
}

func TestDeviceKeyAdd(t *testing.T) {
	dir := newData(t)
	mustCLI(t, "", "channel", "create", "--data", dir, "--owner", taro, "--id", "70001", "--write-key", writeKey1)
	mustCLI(t, "", "channel", "create", "--data", dir, "--owner", taro, "--id", "70002", "--write-key", writeKey2)
	mustCLI(t, "", "channel", "create", "--data", dir, "--owner", hanako, "--id", "70003", "--write-key", writeKey3)
	out := mustCLI(t, "", "device-key", "add", "--data", dir, "--channel", "70001", devKey1)
	if !strings.Contains(out, "devkeys: "+devKey1) {
		t.Errorf("add:\n%s", out)
	}
	failCLI(t, 1, "", []string{"device-key", "add", "--data", dir, "--channel", "70001", devKey1}, "already registered on channel 70001")
	failCLI(t, 1, "", []string{"device-key", "add", "--data", dir, "--channel", "70002", devKey1}, "used by channel 70001 of the same user")
	// Another owner may use the same key; flags may follow the key.
	mustCLI(t, "", "device-key", "add", devKey1, "--data", dir, "--channel", "70003")
	for _, k := range []string{"k2", "k3", "k+4%"} {
		mustCLI(t, "", "device-key", "add", "--data", dir, "--channel", "70001", k)
	}
	failCLI(t, 1, "", []string{"device-key", "add", "--data", dir, "--channel", "70001", "k5"}, "already has 4 device keys")
	failCLI(t, 1, "", []string{"device-key", "add", "--data", dir, "--channel", "70002", strings.Repeat("x", 21)}, "1 to 20 bytes")
	failCLI(t, 1, "", []string{"device-key", "add", "--data", dir, "--channel", "70009", "k"}, "there is no channel 70009")
	failCLI(t, 2, "", []string{"device-key", "add", "--data", dir, "--channel", "70001"}, "exactly one device key")
	failCLI(t, 2, "", []string{"device-key", "add", "--data", dir, "k"}, "--channel is required")
	withStore(t, dir, func(db *sqlite.DB) {
		c, err := db.Channels().Get(t.Context(), 70001)
		if err != nil || strings.Join(c.DevKeys, " ") != devKey1+" k2 k3 k+4%" {
			t.Errorf("70001 device keys: %v %v", c.DevKeys, err)
		}
	})
}

// ingest stores one point as a device post at its own time.
func ingest(t *testing.T, db *sqlite.DB, ch int64, p domain.Point) {
	t.Helper()
	day := time.UnixMilli(p.Created).UTC().Format("2006-01-02")
	if _, err := db.Points().Ingest(t.Context(), store.IngestBatch{Channel: ch, Points: []domain.Point{p}, Now: p.Created, Day: day}); err != nil {
		t.Fatal(err)
	}
}

func ms(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t.UnixMilli()
}

func csvRow(cells ...string) string { return strings.Join(cells, ",") + "\r\n" }

func TestExportCSV(t *testing.T) {
	dir := newData(t)
	mustCLI(t, "", "channel", "create", "--data", dir, "--owner", taro, "--id", "70001", "--write-key", writeKey1, "--field", "d1=温度", "--field", "d3=a,b")
	withStore(t, dir, func(db *sqlite.DB) {
		var p1, p2, p3 domain.Point
		p1.Created = ms("2026-11-29T15:00:00Z") // 2026-11-30 00:00 in Asia/Tokyo
		p1.SetValue(0, 23.5)
		p1.Cmnt = "hello, world"
		p2.Created = ms("2026-11-30T00:00:00.123Z")
		p2.SetValue(0, -1e-7)
		p2.SetValue(1, 1e21)
		p2.HasLoc, p2.Lat, p2.Lng = true, 35.6, 139.7
		p3.Created = ms("2026-11-30T15:30:00Z") // 2026-12-01 00:30 in Asia/Tokyo
		p3.SetValue(7, 0)
		p3.Cmnt = `say "hi"`
		for _, p := range []domain.Point{p1, p2, p3} {
			ingest(t, db, 70001, p)
		}
	})
	header := "\xef\xbb\xbf" + csvRow("created", "温度", "d2", `"a,b"`, "d4", "d5", "d6", "d7", "d8", "lat", "lng", "cmnt")
	row1 := func(ts string) string {
		return csvRow(ts, "23.5", "", "", "", "", "", "", "", "", "", `"hello, world"`)
	}
	row2 := func(ts string) string {
		return csvRow(ts, "-1e-7", "1e+21", "", "", "", "", "", "", "35.6", "139.7", "")
	}
	row3 := func(ts string) string { return csvRow(ts, "", "", "", "", "", "", "", "0", "", "", `"say ""hi"""`) }

	export := func(args ...string) string {
		return mustCLI(t, "", append([]string{"export", "csv", "--data", dir, "--channel", "70001"}, args...)...)
	}
	check := func(name, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s:\ngot  %q\nwant %q", name, got, want)
		}
	}
	check("utc", export("--time", "utc"),
		header+row1("2026-11-29T15:00:00.000Z")+row2("2026-11-30T00:00:00.123Z")+row3("2026-11-30T15:30:00.000Z"))
	check("local (default)", export(),
		header+row1("2026-11-30 00:00:00.000")+row2("2026-11-30 09:00:00.123")+row3("2026-12-01 00:30:00.000"))
	check("local day", export("--from", "2026-11-30", "--to", "2026-11-30"),
		header+row1("2026-11-30 00:00:00.000")+row2("2026-11-30 09:00:00.123"))
	check("utc from", export("--time", "utc", "--from", "2026-11-30"),
		header+row2("2026-11-30T00:00:00.123Z")+row3("2026-11-30T15:30:00.000Z"))
	check("zone-less bound in the instance zone", export("--from", "2026-11-30 09:00:00.123", "--to", "2026-12-01T00:30:00"),
		header+row2("2026-11-30 09:00:00.123")+row3("2026-12-01 00:30:00.000"))
	check("RFC 3339 bounds", export("--time", "utc", "--from", "2026-11-30T15:30:00Z", "--to", "2026-11-30T15:30:00Z"),
		"\xef\xbb\xbf"+csvRow("created", "温度", "d2", `"a,b"`, "d4", "d5", "d6", "d7", "d8", "cmnt")+
			csvRow("2026-11-30T15:30:00.000Z", "", "", "", "", "", "", "", "0", `"say ""hi"""`))
	check("empty range", export("--from", "2027-01-01"),
		"\xef\xbb\xbf"+csvRow("created", "温度", "d2", `"a,b"`, "d4", "d5", "d6", "d7", "d8", "cmnt"))

	file := filepath.Join(t.TempDir(), "data70001.csv")
	if out := export("--time", "utc", "--out", file); out != "" {
		t.Errorf("--out also wrote to stdout: %q", out)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != export("--time", "utc") {
		t.Errorf("--out file: %q %v", b, err)
	}

	failCLI(t, 2, "", []string{"export", "csv", "--data", dir, "--channel", "70001", "--time", "jst"}, "--time must be local or utc")
	failCLI(t, 1, "", []string{"export", "csv", "--data", dir, "--channel", "70001", "--from", "yesterday"}, "cannot read --from")
	failCLI(t, 1, "", []string{"export", "csv", "--data", dir, "--channel", "70001", "--from", "2026-12-02", "--to", "2026-12-01"}, "--from is after --to")
	failCLI(t, 1, "", []string{"export", "csv", "--data", dir, "--channel", "70002"}, "there is no channel 70002")
	failCLI(t, 2, "", []string{"export", "csv", "--data", dir}, "--channel is required")
	failCLI(t, 2, "", []string{"export"}, "usage: tomoshibi export csv")
}

// TestLockedDataDir: while another process (here: an open store) holds the
// data directory, every offline command refuses with the bilingual message
// and changes nothing.
func TestLockedDataDir(t *testing.T) {
	dir := newData(t)
	manifest := writeFile(t, "m.csv", "ch,owner,writeKey\n70001,"+taro+","+writeKey1+"\n")
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"user", "create", "--email", "c@example.invalid", "--name", "C", "--password-stdin"},
		{"channel", "create", "--owner", taro},
		{"channel", "import", "--file", manifest},
		{"channel", "list"},
		{"device-key", "add", "--channel", "70001", devKey1},
		{"export", "csv", "--channel", "70001"},
	} {
		errOut := failCLI(t, 1, password, append(args, "--data", dir), lockedJa, lockedEn, lockedWeb, "docker compose stop", dir)
		if !strings.HasPrefix(errOut, "エラー: ") || !strings.Contains(errOut, "\nerror: ") {
			t.Errorf("%v: not bilingual: %q", args, errOut)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if out := mustCLI(t, "", "channel", "list", "--data", dir); !strings.Contains(out, "no channels yet") {
		t.Errorf("after the server stopped: %q", out)
	}
}

// TestDataDirPermission: a data directory of another user (the systemd
// unit's state directory without sudo -u tomoshibi) gets the bilingual
// permission message.
func TestDataDirPermission(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions and a non-root user")
	}
	dir := newData(t)
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	failCLI(t, 1, "", []string{"channel", "list", "--data", dir}, "権限がありません", "no permission to use the data directory", "sudo -u tomoshibi")
	failCLI(t, 1, password, []string{"user", "create", "--data", filepath.Join(dir, "sub"), "--email", "c@example.invalid", "--name", "C", "--password-stdin"},
		"no permission to use the data directory")
}
