// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReportExitStatus(t *testing.T) {
	const plan = `@@LAB {"client":"py","version":"1","plan":["a","b"]}` + "\n"
	cases := []struct {
		name     string
		in       string
		allow501 bool
		expect   string
		status   int
		contains string
	}{
		{"all pass", plan + `@@LAB {"client":"py","scenario":"a","result":"PASS","http":200}
@@LAB {"client":"py","scenario":"b","result":"SKIP"}`, false, "", 0, "PASS 1"},
		{"501 tolerated", plan + `@@LAB {"client":"py","scenario":"a","result":"FAIL","http":501}
@@LAB {"client":"py","scenario":"b","result":"PASS","http":200}`, true, "", 0, "tolerated"},
		{"501 strict", plan + `@@LAB {"client":"py","scenario":"a","result":"FAIL","http":501}
@@LAB {"client":"py","scenario":"b","result":"PASS","http":200}`, false, "", 1, "HTTP 501: 1"},
		{"other failure", plan + `@@LAB {"client":"py","scenario":"a","result":"FAIL","http":200}
@@LAB {"client":"py","scenario":"b","result":"PASS","http":200}`, true, "", 1, "other: 1"},
		{"missing result", plan + `@@LAB {"client":"py","scenario":"a","result":"PASS","http":200}`, true, "", 1, "planned but no result"},
		{"missing client", plan + `@@LAB {"client":"py","scenario":"a","result":"PASS"}
@@LAB {"client":"py","scenario":"b","result":"PASS"}`, true, "py,node", 1, "no result lines"},
		{"error row", "noise\n" + `prefix @@LAB {"client":"py","scenario":"a","result":"ERROR","detail":"dns"}`, true, "", 1, "ERROR 1"},
		{"bad json", `@@LAB {"client":`, true, "", 1, "unreadable"},
		{"optional failure", plan + `@@LAB {"client":"py","scenario":"a","result":"FAIL","http":400,"optional":true}
@@LAB {"client":"py","scenario":"b","result":"PASS","http":200}`, false, "", 0, "XFAIL 1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var exp []string
			if c.expect != "" {
				exp = strings.Split(c.expect, ",")
			}
			rows, err := collect(strings.NewReader(c.in), exp)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if got := printReport(&out, rows, c.allow501); got != c.status {
				t.Errorf("status = %d, want %d\n%s", got, c.status, out.String())
			}
			if !strings.Contains(out.String(), c.contains) {
				t.Errorf("output lacks %q:\n%s", c.contains, out.String())
			}
		})
	}
}

func TestCheckBinary(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	if err := checkBinary(exe, "riscv"); err == nil {
		t.Error("unsupported arch accepted")
	}
	self := filepath.Join(t.TempDir(), "not-elf")
	if err := os.WriteFile(self, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := checkBinary(self, "amd64"); err == nil || !strings.Contains(err.Error(), "not an ELF") {
		t.Errorf("script accepted: %v", err)
	}
}

func TestSeed(t *testing.T) {
	dir := t.TempDir()
	env, err := seed(context.Background(), dir, time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, kv := range env {
		if strings.ContainsAny(kv[1], "\n\"'") && kv[0] != "LAB_POINTS" {
			t.Errorf("%s has characters an env file cannot carry: %q", kv[0], kv[1])
		}
		m[kv[0]] = kv[1]
	}
	want := map[string]string{
		"PY_W_CH":            "71101",
		"A105_G_CH":          "71505",
		"A105_G_DEVKEY":      "02:00:00:00:05:05",
		"MPY_R_CH":           "71702",
		"LAB_USER_KEY":       labUserKey,
		"LAB_Q_N_EXPECT":     "2026-11-30T15:00:00.000Z,2026-11-30T14:59:59.000Z",
		"LAB_Q_DATE_EXPECT":  "2026-11-30T14:59:59.000Z,2026-11-30T03:00:00.000Z,2026-11-29T15:00:00.000Z",
		"LAB_Q_RANGE_EXPECT": "2026-11-30T14:59:59.000Z,2026-11-30T03:00:00.000Z",
		"LAB_NEWEST_D1":      "13",
		"LAB_NEWEST_D2":      "23",
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s = %q, want %q", k, m[k], v)
		}
	}
	if m["LAB_SEEDED"] != "0" && m["LAB_SEEDED"] != "1" {
		t.Errorf("LAB_SEEDED = %q", m["LAB_SEEDED"])
	}
	if _, err := seed(context.Background(), dir, time.Now(), io.Discard); err == nil {
		t.Error("seeding the same directory twice succeeded; ids must be rejected as in use")
	}
}
