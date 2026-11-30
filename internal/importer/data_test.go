// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package importer_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/importer"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"

	_ "time/tzdata"
)

var t0 = time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC)

// fixture is a store with one member and a channel of that member.
type fixture struct {
	t      *testing.T
	st     *sqlite.DB
	imp    *importer.DataImports
	now    time.Time
	member domain.Actor
	ch     int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := sqlite.Open(t.Context(), sqlite.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := &fixture{t: t, st: st, now: t0}
	u, err := st.Users().Create(t.Context(), store.UserCreate{Email: "m@example.invalid", Role: domain.RoleMember, Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	f.member = domain.Actor{UserID: u.ID, Role: u.Role, Session: domain.SessionFull}
	f.ch = f.channel()
	f.imp = &importer.DataImports{Store: st, Settings: config.Defaults, Dir: filepath.Join(t.TempDir(), "imports"),
		Now: func() time.Time { return f.now }}
	return f
}

func (f *fixture) channel() int64 {
	f.t.Helper()
	c, _, err := f.st.Channels().Create(f.t.Context(), store.ChannelCreate{UserID: f.member.UserID, WriteKey: "a1b2c3d4e5f60718",
		ReadKey: "f0e1d2c3b4a59687", Now: t0})
	if err != nil {
		f.t.Fatal(err)
	}
	return c.ID
}

// csvRows is an Ambient export of n rows, one minute apart, with tag in
// the first comment (distinct files for distinct tags).
func csvRows(n int, tag string) []byte {
	var b bytes.Buffer
	b.WriteString("created,d1,d2,cmnt\r\n")
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range n {
		cmnt := ""
		if i == 0 {
			cmnt = tag
		}
		fmt.Fprintf(&b, "%s,%d.5,%d,%s\r\n", at.Add(time.Duration(i)*time.Minute).Format("2006-01-02T15:04:05.000Z"), i, i%7, cmnt)
	}
	return b.Bytes()
}

func (f *fixture) upload(data []byte) (importer.Preview, error) {
	f.t.Helper()
	s, err := f.imp.Stage(bytes.NewReader(data))
	if err != nil {
		f.t.Fatal(err)
	}
	return f.imp.Upload(f.t.Context(), f.member, f.ch, "data.csv", s, "UTC")
}

// peakHeap runs fn while sampling the heap and returns how far it rose
// above the level before fn. A low GC percentage keeps garbage from
// counting as much as live data.
func peakHeap(fn func()) uint64 {
	defer debug.SetGCPercent(debug.SetGCPercent(10))
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	base := ms.HeapAlloc
	var peak atomic.Uint64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			if m.HeapAlloc > peak.Load() {
				peak.Store(m.HeapAlloc)
			}
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	})
	fn()
	close(stop)
	wg.Wait()
	if p := peak.Load(); p > base {
		return p - base
	}
	return 0
}

// TestImportStreams: the preview and the commit of a large file read it
// as a stream: the live heap stays far below the size of the parsed rows
// (security review: CSV import resource exhaustion; before, both held
// every row of the file).
func TestImportStreams(t *testing.T) {
	f := newFixture(t)
	rows := 300_000
	if raceDetector {
		rows = 50_000
	}
	// Before streaming, a preview of 300,000 rows raised the live heap by
	// about 70 MiB and the commit by about 130 MiB.
	limit := max(uint64(24<<20)*uint64(rows)/300_000, 8<<20)
	data := csvRows(rows, "big")
	var p importer.Preview
	var err error
	up := peakHeap(func() { p, err = f.upload(data) })
	if err != nil {
		t.Fatal(err)
	}
	if p.Parsed != rows || len(p.First) != importer.PreviewRows || p.ErrorCount != 0 {
		t.Fatalf("preview: parsed %d, first %d, errors %d", p.Parsed, len(p.First), p.ErrorCount)
	}
	t.Logf("upload: live heap rose by %d MiB", up>>20)
	if up > limit {
		t.Errorf("upload: live heap rose by %d MiB for a %d MiB file", up>>20, len(data)>>20)
	}
	var c importer.Preview
	cm := peakHeap(func() { c, err = f.imp.Commit(t.Context(), f.member, p.Batch.ID, false) })
	if err != nil {
		t.Fatal(err)
	}
	if c.Batch.Rows != int64(rows) || c.Skipped != 0 {
		t.Fatalf("commit: %d rows, %d skipped", c.Batch.Rows, c.Skipped)
	}
	t.Logf("commit: live heap rose by %d MiB", cm>>20)
	if cm > limit {
		t.Errorf("commit: live heap rose by %d MiB for a %d MiB file", cm>>20, len(data)>>20)
	}
}

// TestImportGetUsesStoredPreview: GET /imports/{id} answers the preview
// stored at upload and never parses the file again.
func TestImportGetUsesStoredPreview(t *testing.T) {
	f := newFixture(t)
	data := append(csvRows(25, "x"), "not a timestamp,1,2,\r\n"...)
	p, err := f.upload(data)
	if err != nil {
		t.Fatal(err)
	}
	// Replace the waiting file: a parse would now see something else.
	if err := os.WriteFile(filepath.Join(f.imp.Dir, fmt.Sprint(p.Batch.ID)+".upload"), []byte("created,d1\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	g, err := f.imp.Get(t.Context(), f.member, p.Batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if g.Parsed != 25 || g.Dialect != p.Dialect || g.Zone != "UTC" || len(g.First) != importer.PreviewRows ||
		g.ErrorCount != 1 || len(g.Errors) != 1 || strings.Join(g.Fields, ",") != "d1,d2" || g.First[0].Cmnt != "x" {
		t.Fatalf("stored preview %+v", g)
	}
}

// TestImportPreviewsPerUser: a member has at most three previews waiting;
// a fourth upload discards the oldest one with its file.
func TestImportPreviewsPerUser(t *testing.T) {
	f := newFixture(t)
	var ids []int64
	for i := range 4 {
		p, err := f.upload(csvRows(3, fmt.Sprint("file", i)))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.Batch.ID)
		f.now = f.now.Add(time.Minute)
	}
	if _, err := f.imp.Get(t.Context(), f.member, ids[0]); !errors.Is(err, importer.ErrNotFound) {
		t.Fatalf("oldest preview: %v", err)
	}
	for _, id := range ids[1:] {
		if _, err := f.imp.Get(t.Context(), f.member, id); err != nil {
			t.Fatalf("preview %d: %v", id, err)
		}
	}
	entries, _ := os.ReadDir(f.imp.Dir)
	if len(entries) != 6 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("import directory holds %v", names)
	}
}
