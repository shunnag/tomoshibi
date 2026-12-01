// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shunnag/tomoshibi/internal/config"
)

// TestPinnedSettings: runtime settings given in tomoshibi.toml or the
// environment apply over stored values, cannot be changed in the admin
// settings page, and are shown with their source; bootstrap values show
// theirs.
func TestPinnedSettings(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, config.FileName)
	if err := os.WriteFile(file, []byte("[smtp]\npassword = \"from-the-file\"\n[ids]\nnative_start = 5000000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(config.LoadOptions{File: file,
		Environ: []string{"TOMOSHIBI_READ_MAX_ROWS=5000", "TOMOSHIBI_HTTP_READ_TIMEOUT_S=45", "TOMOSHIBI_NOTIFY_ALLOW_PRIVATE=true"}})
	if err != nil {
		t.Fatal(err)
	}
	e := newAdminEnvWith(t, func(o *Options) {
		o.Pinned, o.Sources = cfg.Pinned, cfg.Sources
	})
	ctx := t.Context()
	// ids.native_start applies from the start: the owner made by the setup
	// has the first native id.
	if e.me.ID != 5_000_000 {
		t.Fatalf("owner id %d", e.me.ID)
	}
	s := e.a.Settings()
	if s.Int(config.KeyReadMaxRows) != 5000 || !s.Bool(config.KeyNotifyAllowPrivate) || s.String(config.KeySMTPPassword) != "from-the-file" {
		t.Fatalf("pins not applied: %v %v", s.Int(config.KeyReadMaxRows), s.Bool(config.KeyNotifyAllowPrivate))
	}
	// A stored value does not beat a pin.
	if err := e.a.Store.Settings().Set(ctx, config.KeyReadMaxRows, "100", 0, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.a.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if e.a.Settings().Int(config.KeyReadMaxRows) != 5000 {
		t.Fatal("stored value beat the pin")
	}
	// Read-only in the admin settings page.
	e.owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{config.KeyReadMaxRows: 10}, nil, 409)
	e.owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{config.KeySMTPPassword: nil}, nil, 409)
	e.owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"quota.max_ch": 5}, nil, 200)
	type source struct {
		Kind string
		Name string
		Line int
	}
	var list []struct {
		Key    string
		Tier   string
		Value  any
		Pinned bool
		Stored bool
		Source source
	}
	e.owner.expect("GET", "/api/t1/admin/settings", nil, nil, 200).json(t, &list)
	got := map[string]int{}
	for i, v := range list {
		got[v.Key] = i
	}
	check := func(key string, pinned bool, value any, src source) {
		t.Helper()
		i, ok := got[key]
		if !ok {
			t.Fatalf("%s missing", key)
		}
		v := list[i]
		if v.Pinned != pinned || v.Value != value || v.Source != src {
			t.Errorf("%s: %+v", key, v)
		}
	}
	check(config.KeyReadMaxRows, true, float64(5000), source{Kind: "env", Name: "TOMOSHIBI_READ_MAX_ROWS"})
	check(config.KeySMTPPassword, true, "", source{Kind: "file", Name: file, Line: 2})
	check(config.KeyIDsNativeStart, true, float64(5_000_000), source{Kind: "file", Name: file, Line: 4})
	check("quota.max_ch", false, float64(5), source{Kind: "database"})
	check("quota.max_bd", false, float64(100), source{Kind: "default"})
	check("http.read_timeout_s", true, float64(0), source{Kind: "env", Name: "TOMOSHIBI_HTTP_READ_TIMEOUT_S"})
	check("storage.min_free_bytes", true, float64(0), source{Kind: "default"})
}
