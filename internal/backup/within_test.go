// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"path/filepath"
	"testing"
)

// TestWithin: backup.dir values the admin API accepts lie within the data
// directory, lexically, whatever their form.
func TestWithin(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	for dir, want := range map[string]bool{
		"":                                 true,
		"backups":                          true,
		"a/b":                              true,
		"backups/../snapshots":             true,
		filepath.Join(data, "backups"):     true,
		"..":                               false,
		"../data2":                         false,
		"backups/../../x":                  false,
		filepath.Dir(data):                 false,
		filepath.Join(data+"2", "backups"): false,
	} {
		if got := Within(data, dir); got != want {
			t.Errorf("Within(%q) = %v, want %v", dir, got, want)
		}
	}
}

// --- last-data: reserved folders ---

// TestReserved: backup.dir must not name a folder of the data directory
// whose contents another part of the server deletes or replaces (the
// import area, the ACME and self-signed certificates), in any spelling.
func TestReserved(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	for dir, want := range map[string]bool{
		"":                                   false,
		".":                                  false,
		"backups":                            false,
		"snapshots/imports":                  false,
		"importsx":                           false,
		"../imports":                         false,
		filepath.Join(data+"2", "imports"):   false,
		"imports":                            true,
		"imports/old":                        true,
		"IMPORTS":                            true,
		"./acme":                             true,
		"tls/x":                              true,
		"backups/../imports":                 true,
		filepath.Join(data, "imports"):       true,
		filepath.Join(data, "acme", "certs"): true,
		filepath.Join(data, "Tls"):           true,
	} {
		if got := Reserved(data, dir); got != want {
			t.Errorf("Reserved(%q) = %v, want %v", dir, got, want)
		}
	}
}

// --- end last-data ---
