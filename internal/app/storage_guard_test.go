// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/shunnag/tomoshibi/internal/config"
)

// The free-space and retention guards over the full stack (review: CSV
// import commit and backups ignore storage.min_free_bytes; imported
// history deleted by the next retention run), validated against
// api/openapi.yaml.

// TestImportCommitStorageGuard: the preview of a file with rows older
// than the channel's retention warns about them; a commit while the data
// volume is short of storage.min_free_bytes is answered 507
// insufficient_storage and stores nothing; with space back it commits.
func TestImportCommitStorageGuard(t *testing.T) {
	e := newAdminEnv(t) // 2026-11-30
	setSetting(t, e.a, config.KeyRetentionDays, 365)
	var low atomic.Bool
	imp := e.a.jobs.imports
	imp.MinFreeBytes = 1 << 30
	imp.FreeBytes = func(string) (uint64, error) {
		if low.Load() {
			return 1 << 20, nil
		}
		return 8 << 30, nil
	}
	var ch struct{ ID int64 }
	e.owner.expect("POST", "/api/t1/channels", nil, nil, 201).json(t, &ch)
	csv := "created,d1\r\n2024-01-15T00:00:00Z,1\r\n2024-06-15T00:00:00Z,2\r\n2026-11-29T00:00:00Z,3\r\n"
	var b struct {
		ID       int64
		Rows     int64
		State    string
		Warnings []string
	}
	e.owner.expectUpload(fmt.Sprintf("/api/t1/channels/%d/imports", ch.ID), "old.csv", csv, "UTC", nil, 201).json(t, &b)
	if len(b.Warnings) != 1 || !strings.Contains(b.Warnings[0], "2 ") || !strings.Contains(b.Warnings[0], "365") {
		t.Fatalf("preview warnings %q", b.Warnings)
	}
	commit := fmt.Sprintf("/api/t1/imports/%d/commit", b.ID)
	low.Store(true)
	var problem struct{ Code string }
	e.owner.expect("POST", commit, nil, nil, 507).json(t, &problem)
	if problem.Code != "insufficient_storage" {
		t.Fatalf("problem code %q", problem.Code)
	}
	if n, _ := e.a.Store.Points().Count(t.Context(), ch.ID); n != 0 {
		t.Fatalf("%d rows stored short of space", n)
	}
	low.Store(false)
	e.owner.expect("POST", commit, nil, nil, 200).json(t, &b)
	if b.State != "committed" || b.Rows != 3 {
		t.Fatalf("commit with space %+v", b)
	}
}
