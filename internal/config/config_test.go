// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package config

import (
	"strings"
	"testing"
)

func TestRegistryWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range Registry {
		if seen[s.Key] {
			t.Errorf("duplicate key %s", s.Key)
		}
		seen[s.Key] = true
		if s.Doc == "" || s.Spec == "" {
			t.Errorf("%s: missing doc or spec reference", s.Key)
		}
		if _, err := Normalize(s.Key, s.Default); err != nil {
			t.Errorf("%s: default does not validate: %v", s.Key, err)
		}
		if s.Strict != nil {
			if _, err := Normalize(s.Key, s.Strict); err != nil {
				t.Errorf("%s: strict value does not validate: %v", s.Key, err)
			}
		}
	}
}

// TestDeferredKeysAbsent guards the M0 scope (docs/ROADMAP.md "Deferred").
func TestDeferredKeysAbsent(t *testing.T) {
	for _, k := range []string{"compat.legacy_mgmt_api", "compat.userkey_in_query", "auth.legacy_kiosk_login",
		"migration.adopt", "migration.adopt_until", "migration.adopt_sources", "uploads.max_bytes"} {
		if _, ok := Lookup(k); ok {
			t.Errorf("deferred key %s is in the registry", k)
		}
	}
}

func TestSnapshot(t *testing.T) {
	d := Defaults()
	if !d.Bool(KeyCompatTrailingNewline) || d.Int(KeyReadMaxRows) != 3000 || d.String(KeyCompatZonelessT) != "utc" {
		t.Fatal("unexpected defaults")
	}
	s, err := NewSnapshot(StrictProfile())
	if err != nil {
		t.Fatal(err)
	}
	if s.Bool(KeyCompatTrailingNewline) || s.Int(KeyIngestMaxBodyBytes) != 102400 || s.Int(KeyIngestDailyCap) != 3000 {
		t.Fatal("strict profile not applied")
	}
	if _, err := NewSnapshot(map[string]any{KeyCompatZonelessT: "jst"}); err == nil {
		t.Fatal("invalid enum accepted")
	}
	if _, err := NewSnapshot(map[string]any{KeyCompatDailyCapStatus: 413}); err != nil {
		t.Fatalf("numeric enum value rejected: %v", err)
	}
	if _, err := NewSnapshot(map[string]any{"no.such": 1}); err == nil {
		t.Fatal("unknown key accepted")
	}
}

func TestWriteDefaults(t *testing.T) {
	var b strings.Builder
	if err := WriteDefaults(&b); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"[storage]", "data_dir = \"./tomoshibi-data\"", "listen = [\":80\"]", "[compat]", "trailing_newline = true", "max_body_bytes = 2097152",
		"min_free_bytes = 268435456", "max_points_per_request = 10000", "parse_budget_bytes = 33554432", "concurrent_large_reads = 4",
		"tls_listen = \":443\"", "[tls]", "mode = \"off\"", "domains = []", "redirect_ui = true", "hsts = false"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	// Bootstrap and runtime settings must not share a section: a TOML
	// table may appear only once.
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "[") {
			if seen[line] {
				t.Errorf("section %s appears twice", line)
			}
			seen[line] = true
		}
	}
}
