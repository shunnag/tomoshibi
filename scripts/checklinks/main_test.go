// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	for heading, want := range map[string]string{
		"HTTPS (TLS)": "https-tls",
		"LAN の中で HTTPS を使う（自己署名証明書）":                     "lan-の中で-https-を使う自己署名証明書",
		"方法 2: LAN の DNS で ambidata.io を Tomoshibi に向ける": "方法-2-lan-の-dns-で-ambidataio-を-tomoshibi-に向ける",
		"3. デバイスの送信先を Tomoshibi に向ける":                    "3-デバイスの送信先を-tomoshibi-に向ける",
		"復元（バックアップから戻す）":                                 "復元バックアップから戻す",
		"`storage.data_dir` と [設定](x.md)":                "storagedata_dir-と-設定",
		"ポート 80・8080 ＋ ファイアウォール":                         "ポート-808080--ファイアウォール",
		"**太字** の見出し":                                    "太字-の見出し",
	} {
		if got := Slug(heading); got != want {
			t.Errorf("Slug(%q) = %q, want %q", heading, got, want)
		}
	}
}

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("img/shot.png", "png")
	write("b.md", "# B\n\n## 使い方（基本）\n\n## 使い方（基本）\n\n<a id=\"extra\"></a>\n")
	a := write("a.md", strings.Join([]string{
		"# A",
		"[ok](b.md#使い方基本) [dup](b.md#使い方基本-1) [id](b.md#extra) ![img](img/shot.png)",
		"[self](#a) [ext](https://example.invalid/x) [mail](mailto:a@example.invalid)",
		"[escaped](b.md#%E4%BD%BF%E3%81%84%E6%96%B9%E5%9F%BA%E6%9C%AC)",
		"`[code](missing.md)`",
		"```",
		"[fenced](missing.md)",
		"```",
		"[gone](missing.md) [anchor](b.md#nope) <img src=\"img/none.png\">",
		"[ref]: b.md#nope2",
	}, "\n"))
	c := &checker{anchors: map[string]map[string]bool{}}
	broken, err := c.check(a)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"missing.md: no such file", "b.md#nope: no heading", "img/none.png: no such file", "b.md#nope2: no heading"}
	if len(broken) != len(want) {
		t.Fatalf("broken = %q, want %d entries", broken, len(want))
	}
	for i, w := range want {
		if !strings.Contains(broken[i], w) {
			t.Errorf("broken[%d] = %q, want it to contain %q", i, broken[i], w)
		}
	}
}
