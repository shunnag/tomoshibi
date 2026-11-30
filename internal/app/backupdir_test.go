// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shunnag/tomoshibi/internal/config"
)

// TestBackupDirConfined: through the admin API backup.dir can only name a
// directory within the data directory, and a stored value that escapes it
// (as earlier versions accepted) is not used; a value pinned in
// tomoshibi.toml or the environment is the operator's choice and applies.
func TestBackupDirConfined(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside-backup-dir")
	e := newAdminEnv(t)
	dataDir := e.a.native.dataDir
	for _, v := range []string{outside, "../escaped", "backups/../../escaped"} {
		e.owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"backup.dir": v}, nil, 400)
	}
	e.owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"backup.dir": "snapshots"}, nil, 200)
	var b struct{ Name string }
	e.owner.expect("POST", "/api/t1/admin/backups", nil, nil, 201).json(t, &b)
	if _, err := os.Stat(filepath.Join(dataDir, "snapshots", b.Name)); err != nil {
		t.Fatalf("backup below the data directory: %v", err)
	}

	// A stored value outside the data directory is not used.
	if err := e.a.Store.Settings().Set(t.Context(), config.KeyBackupDir, `"`+filepath.ToSlash(outside)+`"`, 0, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.a.ReloadSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.owner.expect("POST", "/api/t1/admin/backups", nil, nil, 201)
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("a stored backup.dir outside the data directory was used: %v", err)
	}
	var sys struct{ BackupDir string }
	e.owner.expect("GET", "/api/t1/admin/system", nil, nil, 200).json(t, &sys)
	if sys.BackupDir != filepath.Join(dataDir, "backups") {
		t.Fatalf("system page backup directory %q", sys.BackupDir)
	}

	// A pinned value applies wherever it points.
	pinned := newAdminEnvWith(t, func(o *Options) {
		o.Pinned = map[string]config.Pin{config.KeyBackupDir: {Value: outside, Source: config.Source{Kind: config.SourceEnv, Name: "TOMOSHIBI_BACKUP_DIR"}}}
	})
	pinned.owner.expect("POST", "/api/t1/admin/backups", nil, nil, 201).json(t, &b)
	if _, err := os.Stat(filepath.Join(outside, b.Name)); err != nil {
		t.Fatalf("pinned backup.dir not used: %v", err)
	}
}

// --- last-data: reserved folders ---

// TestBackupDirReserved: backup.dir cannot name the import area or the
// certificate folders of the data directory, whose contents other parts
// of the server delete or replace (the import purge removed every backup
// written to <data>/imports): the admin API refuses such values, and a
// stored or pinned one is not used (the default <data>/backups applies).
func TestBackupDirReserved(t *testing.T) {
	e := newAdminEnv(t)
	dataDir := e.a.native.dataDir
	for _, v := range []string{"imports", "imports/backups", "Imports", "acme", "tls/old", filepath.Join(dataDir, "imports")} {
		e.owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"backup.dir": v}, nil, 400)
	}
	check := func(e *adminEnv, dataDir string) {
		t.Helper()
		var b struct{ Name string }
		e.owner.expect("POST", "/api/t1/admin/backups", nil, nil, 201).json(t, &b)
		if _, err := os.Stat(filepath.Join(dataDir, "backups", b.Name)); err != nil {
			t.Fatalf("backup not in the default directory: %v", err)
		}
		if entries, _ := os.ReadDir(filepath.Join(dataDir, "imports")); len(entries) != 0 {
			t.Fatalf("backup written to the import area: %v", entries)
		}
		var sys struct{ BackupDir string }
		e.owner.expect("GET", "/api/t1/admin/system", nil, nil, 200).json(t, &sys)
		if sys.BackupDir != filepath.Join(dataDir, "backups") {
			t.Fatalf("system page backup directory %q", sys.BackupDir)
		}
	}
	// A stored value (written before this check existed).
	if err := e.a.Store.Settings().Set(t.Context(), config.KeyBackupDir, `"imports"`, 0, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.a.ReloadSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(e, dataDir)
	// A pinned value.
	pinned := newAdminEnvWith(t, func(o *Options) {
		o.Pinned = map[string]config.Pin{config.KeyBackupDir: {Value: "imports", Source: config.Source{Kind: config.SourceEnv, Name: "TOMOSHIBI_BACKUP_DIR"}}}
	})
	check(pinned, pinned.a.native.dataDir)
}

// --- end last-data ---
