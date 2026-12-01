// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Command notices generates THIRD_PARTY_NOTICES from the Go modules linked
// into cmd/tomoshibi and the production npm packages bundled into the web
// UI, and checks every licence against the allow-list of DESIGN 20 (MIT,
// BSD, Apache-2.0, ISC, zlib, Unlicense; anything else fails).
//
//	go run ./scripts/notices -o THIRD_PARTY_NOTICES   write the file
//	go run ./scripts/notices -check                   verify the file is current and licences allowed
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type component struct {
	Name, Version, License string
	Texts                  []string // licence and NOTICE texts
}

func main() {
	out := flag.String("o", "", "write the notices to this file")
	check := flag.Bool("check", false, "fail when THIRD_PARTY_NOTICES is stale or a licence is not allowed")
	flag.Parse()
	gomods, err := goModules()
	if err != nil {
		fatal(err)
	}
	npm, err := npmPackages()
	if err != nil {
		fatal(err)
	}
	all := append(gomods, npm...)
	var bad []string
	for _, c := range all {
		if !allowed(c.License) {
			bad = append(bad, fmt.Sprintf("%s %s: %s", c.Name, c.Version, c.License))
		}
	}
	text := render(gomods, npm)
	switch {
	case *check:
		cur, _ := os.ReadFile("THIRD_PARTY_NOTICES")
		if len(bad) > 0 {
			fatal(fmt.Errorf("licences not on the allow-list:\n  %s", strings.Join(bad, "\n  ")))
		}
		if !bytes.Equal(cur, []byte(text)) {
			fatal(fmt.Errorf("THIRD_PARTY_NOTICES is stale: run make notices"))
		}
		fmt.Printf("third-party licences: ok (%d Go modules, %d npm packages)\n", len(gomods), len(npm))
	case *out != "":
		if len(bad) > 0 {
			fatal(fmt.Errorf("licences not on the allow-list:\n  %s", strings.Join(bad, "\n  ")))
		}
		if err := os.WriteFile(*out, []byte(text), 0o644); err != nil {
			fatal(err)
		}
	default:
		fmt.Print(text)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "notices:", err)
	os.Exit(1)
}

// targets are the release platforms (Makefile CROSS_TARGETS); the notices
// cover the union of the modules linked for any of them.
var targets = [][3]string{{"linux", "amd64", ""}, {"linux", "arm64", ""}, {"linux", "arm", "7"}, {"windows", "amd64", ""}, {"darwin", "arm64", ""}}

// goModules lists the modules whose packages are linked into the binary on
// any release platform.
func goModules() ([]component, error) {
	var lines []string
	for _, t := range targets {
		cmd := exec.Command("go", "list", "-mod=mod", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}", "./cmd/tomoshibi")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+t[0], "GOARCH="+t[1], "GOARM="+t[2])
		b, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("go list (%s/%s): %w", t[0], t[1], err)
		}
		lines = append(lines, strings.Split(strings.TrimSpace(string(b)), "\n")...)
	}
	seen := map[string]bool{}
	var out []component
	for _, line := range lines {
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		path, version, _ := strings.Cut(line, " ")
		dirb, err := exec.Command("go", "list", "-mod=mod", "-m", "-f", "{{.Dir}}", path).Output()
		if err != nil {
			return nil, fmt.Errorf("go list -m %s: %w", path, err)
		}
		c := component{Name: path, Version: version}
		c.Texts, c.License = licenseTexts(strings.TrimSpace(string(dirb)))
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// npmPackages lists the non-dev packages of web/package-lock.json.
func npmPackages() ([]component, error) {
	b, err := os.ReadFile("web/package-lock.json")
	if err != nil {
		return nil, err
	}
	var lock struct {
		Packages map[string]struct {
			Version string `json:"version"`
			License string `json:"license"`
			Dev     bool   `json:"dev"`
			DevOpt  bool   `json:"devOptional"`
			Peer    bool   `json:"peer"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		return nil, err
	}
	var out []component
	for key, p := range lock.Packages {
		if key == "" || p.Dev || p.DevOpt {
			continue
		}
		name := key[strings.LastIndex(key, "node_modules/")+len("node_modules/"):]
		c := component{Name: name, Version: p.Version, License: p.License}
		texts, detected := licenseTexts(filepath.Join("web", key))
		c.Texts = texts
		if c.License == "" {
			c.License = detected
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

var licenseFile = regexp.MustCompile(`(?i)^(LICEN[CS]E|COPYING|NOTICE)(\.(md|txt|markdown))?$`)

func licenseTexts(dir string) ([]string, string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, "UNKNOWN"
	}
	var texts []string
	kind := "UNKNOWN"
	for _, e := range entries {
		if e.IsDir() || !licenseFile.MatchString(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		texts = append(texts, strings.TrimSpace(string(b)))
		if k := classify(string(b)); k != "UNKNOWN" && kind == "UNKNOWN" {
			kind = k
		}
	}
	return texts, kind
}

func classify(t string) string {
	switch {
	case strings.Contains(t, "Apache License") && strings.Contains(t, "Version 2.0"):
		return "Apache-2.0"
	case strings.Contains(t, "Permission is hereby granted, free of charge"):
		return "MIT"
	case strings.Contains(t, "Redistribution and use in source and binary forms"):
		if strings.Contains(t, "Neither the name") || strings.Contains(t, "names of its contributors") {
			return "BSD-3-Clause"
		}
		return "BSD-2-Clause"
	case strings.Contains(t, "Permission to use, copy, modify, and/or distribute this software"):
		return "ISC"
	case strings.Contains(t, "This software is provided 'as-is'"):
		return "Zlib"
	case strings.Contains(t, "This is free and unencumbered software"):
		return "Unlicense"
	}
	return "UNKNOWN"
}

var allowedIDs = map[string]bool{"MIT": true, "Apache-2.0": true, "BSD-2-Clause": true, "BSD-3-Clause": true,
	"ISC": true, "Zlib": true, "Unlicense": true, "0BSD": true}

func allowed(expr string) bool {
	// An "A OR B" expression is allowed when one alternative is.
	for _, alt := range strings.Split(strings.Trim(expr, "()"), " OR ") {
		if allowedIDs[strings.TrimSpace(alt)] {
			return true
		}
	}
	return false
}

func render(gomods, npm []component) string {
	var b strings.Builder
	b.WriteString("THIRD-PARTY NOTICES\n\nTomoshibi (Copyright (c) 2026 shunnag, MIT OR Apache-2.0) includes the following\n")
	b.WriteString("third-party components. This file is generated by \"make notices\" (scripts/notices).\n\n")
	section := func(title string, cs []component) {
		fmt.Fprintf(&b, "==== %s ====\n\n", title)
		for _, c := range cs {
			fmt.Fprintf(&b, "- %s %s (%s)\n", c.Name, c.Version, c.License)
		}
		b.WriteString("\n")
	}
	section("Go modules linked into the tomoshibi binary", gomods)
	section("npm packages bundled into the web UI", npm)
	b.WriteString("==== Licence and notice texts ====\n")
	for _, c := range append(append([]component{}, gomods...), npm...) {
		for _, t := range c.Texts {
			fmt.Fprintf(&b, "\n---- %s %s ----\n\n%s\n", c.Name, c.Version, t)
		}
	}
	return b.String()
}
