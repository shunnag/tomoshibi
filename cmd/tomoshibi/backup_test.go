// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

func TestBackupRestoreCLI(t *testing.T) {
	src := t.TempDir()
	withStore(t, src, func(*sqlite.DB) {})
	data := filepath.Join(t.TempDir(), "restored")
	args := []string{"backup", "restore", "--from", src, "--data", data}
	out := mustCLI(t, "", args...)
	for _, want := range []string{data, "--data", "起動", "Start Tomoshibi"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q: %q", want, out)
		}
	}
	failCLI(t, 1, "", args, "--force")
	mustCLI(t, "", append(args, "--force")...)
	for _, args := range [][]string{
		{"backup"}, {"backup", "restore", "--from", src}, {"backup", "restore", "--data", data},
		{"backup", "restore", "--from", src, "--data", data, "extra"},
	} {
		failCLI(t, 2, "", args, "usage:")
	}
}
