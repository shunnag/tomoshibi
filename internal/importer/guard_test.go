// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package importer_test

import (
	"errors"
	"math"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/importer"
	"github.com/shunnag/tomoshibi/internal/store"
)

// stored counts the rows of the fixture's channel.
func (f *fixture) stored() int {
	f.t.Helper()
	rows, err := f.st.Points().Query(f.t.Context(), store.PointQuery{Channel: f.ch, From: math.MinInt64, To: math.MaxInt64})
	if err != nil {
		f.t.Fatal(err)
	}
	return len(rows)
}

// TestImportCommitHonoursMinFree: committing an import is subject to
// storage.min_free_bytes like device ingest and uploads (review: CSV
// import commit ignores the disk guard). Short of space before the first
// chunk, nothing is stored and the preview stays; short of space between
// chunks, the rows stored so far are rolled back. Both are a *SpaceError
// (507).
func TestImportCommitHonoursMinFree(t *testing.T) {
	const minFree = 1 << 30
	f := newFixture(t)
	var commit atomic.Bool  // the commit is running
	var checks atomic.Int32 // free-space checks during the commit
	var lowAfter atomic.Int32
	f.imp.MinFreeBytes = minFree
	f.imp.FreeBytes = func(string) (uint64, error) {
		if commit.Load() && checks.Add(1) > lowAfter.Load() {
			return minFree - 1, nil
		}
		return 4 << 30, nil
	}
	var se *importer.SpaceError

	// Short of space from the start: nothing stored, the preview stays.
	p, err := f.upload(csvRows(30, "small"))
	if err != nil {
		t.Fatal(err)
	}
	commit.Store(true)
	if _, err := f.imp.Commit(t.Context(), f.member, p.Batch.ID, false); !errors.As(err, &se) {
		t.Fatalf("commit short of space: %v", err)
	}
	if n := f.stored(); n != 0 {
		t.Fatalf("%d rows stored short of space", n)
	}
	if g, err := f.imp.Get(t.Context(), f.member, p.Batch.ID); err != nil || g.Batch.State != domain.ImportPreview {
		t.Fatalf("preview after a refused commit: %+v %v", g.Batch, err)
	}
	// With space back, the same preview commits.
	commit.Store(false)
	if c, err := f.imp.Commit(t.Context(), f.member, p.Batch.ID, false); err != nil || c.Batch.Rows != 30 {
		t.Fatalf("commit with space: %+v %v", c.Batch, err)
	}

	// Space runs out after the first chunk: the stored rows are rolled back.
	before := f.stored()
	p, err = f.upload(csvRows(12_000, "large"))
	if err != nil {
		t.Fatal(err)
	}
	checks.Store(0)
	lowAfter.Store(1)
	commit.Store(true)
	if _, err := f.imp.Commit(t.Context(), f.member, p.Batch.ID, false); !errors.As(err, &se) {
		t.Fatalf("commit running out of space: %v", err)
	}
	if checks.Load() < 2 {
		t.Fatalf("free space checked %d times during a commit of three chunks", checks.Load())
	}
	if n := f.stored(); n != before {
		t.Fatalf("%d rows left after running out of space, want %d", n, before)
	}
}

// TestImportPreviewWarnsBeyondRetention: the preview counts the rows that
// are older than the channel's effective retention (its own value, else
// retention.days), which the next nightly run would delete, and warns
// about them in both languages; rows before 2000 (pruned by arrival) and
// channels kept forever give no warning (review: imported history deleted
// by the next retention run).
func TestImportPreviewWarnsBeyondRetention(t *testing.T) {
	f := newFixture(t) // now 2026-11-30
	csv := "created,d1\r\n" +
		"1999-12-31T00:00:00Z,0\r\n" + // before 2000: by arrival
		"2024-01-15T00:00:00Z,1\r\n" +
		"2024-06-15T00:00:00Z,2\r\n" +
		"2026-11-01T00:00:00Z,3\r\n" +
		"2026-11-29T00:00:00Z,4\r\n"
	retention := func(days int64) {
		t.Helper()
		s, err := config.Defaults().With(config.KeyRetentionDays, days)
		if err != nil {
			t.Fatal(err)
		}
		f.imp.Settings = func() config.Snapshot { return s }
	}
	override := func(days *int64) {
		t.Helper()
		if _, err := f.st.Channels().Update(t.Context(), f.ch, store.ChannelPatch{RetentionDays: days, Now: t0}); err != nil {
			t.Fatal(err)
		}
	}
	warnings := func(tag string) []string {
		t.Helper()
		p, err := f.upload([]byte(csv + "2026-11-30T00:00:00Z,5," + tag + "\r\n"))
		if err != nil {
			t.Fatal(err)
		}
		g, err := f.imp.Get(t.Context(), f.member, p.Batch.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(g.Warnings) != len(p.Warnings) {
			t.Fatalf("stored preview warnings %v, upload %v", g.Warnings, p.Warnings)
		}
		var out []string
		for _, w := range p.Warnings {
			out = append(out, w.En, w.Ja)
		}
		return out
	}
	retention(365)
	if w := warnings("a"); len(w) != 2 || !strings.Contains(w[0], "2 rows") || !strings.Contains(w[0], "365 days") ||
		!strings.Contains(w[1], "2 行") || !strings.Contains(w[1], "365 日") {
		t.Fatalf("retention 365: %q", w)
	}
	twenty := int64(20)
	override(&twenty)
	if w := warnings("b"); len(w) != 2 || !strings.Contains(w[0], "3 rows") || !strings.Contains(w[0], "20 days") {
		t.Fatalf("channel retention 20: %q", w)
	}
	zero := int64(0)
	override(&zero)
	if w := warnings("c"); len(w) != 0 {
		t.Fatalf("channel kept forever: %q", w)
	}
	override(nil)
	retention(0)
	if w := warnings("d"); len(w) != 0 {
		t.Fatalf("no retention: %q", w)
	}
}
