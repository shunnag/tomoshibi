// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package vector

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// LoadDir loads every *.yaml file under dir (recursively), sorted by path.
func LoadDir(dir string) ([]*Vector, error) {
	var paths []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && (strings.HasSuffix(p, ".yaml") || strings.HasSuffix(p, ".yml")) {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var out []*Vector
	seen := map[string]string{}
	for _, p := range paths {
		v, err := LoadFile(p)
		if err != nil {
			return nil, err
		}
		if prev, ok := seen[v.ID]; ok {
			return nil, fmt.Errorf("%s: duplicate vector id %q (also in %s)", p, v.ID, prev)
		}
		seen[v.ID] = p
		out = append(out, v)
	}
	return out, nil
}

// LoadFile parses and validates one vector file. Unknown members are errors
// so that a typo never silently disables an assertion.
func LoadFile(path string) (*Vector, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var v Vector
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	v.File = path
	if err := v.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &v, nil
}

// Validate checks the structural rules of the format.
func (v *Vector) Validate() error {
	if v.Format != Format {
		return fmt.Errorf("format = %q, want %q", v.Format, Format)
	}
	if v.ID == "" {
		return fmt.Errorf("missing id")
	}
	if len(v.Steps) == 0 {
		return fmt.Errorf("vector %s has no steps", v.ID)
	}
	for i, s := range v.Steps {
		r := s.Request
		if (r.Raw == "") == (r.Line == "") {
			return fmt.Errorf("step %d: exactly one of raw and line must be set", i+1)
		}
		if r.Raw != "" && (len(r.Headers) > 0 || r.Body != "" || r.BodyGen != nil) {
			return fmt.Errorf("step %d: raw excludes headers, body and body_gen", i+1)
		}
		if r.Body != "" && r.BodyGen != nil {
			return fmt.Errorf("step %d: body and body_gen are exclusive", i+1)
		}
		if r.EOL != "" && r.EOL != "crlf" && r.EOL != "lf" {
			return fmt.Errorf("step %d: eol must be crlf or lf", i+1)
		}
		for _, w := range r.Writes {
			if w.Len != "head" && w.Len != "rest" && strings.Trim(w.Len, "0123456789") != "" {
				return fmt.Errorf("step %d: write len %q must be head, rest or a number", i+1, w.Len)
			}
		}
	}
	return nil
}
