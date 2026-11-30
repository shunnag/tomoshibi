// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build ignore

// gen.go writes field.json, state.json and heat.json from the rules in
// generate.go. Run: go generate ./internal/palette
package main

import (
	"encoding/json"
	"log"
	"os"

	"github.com/shunnag/tomoshibi/internal/palette"
)

type file struct {
	Name   string   `json:"name"`
	Rule   string   `json:"rule"`
	Colors []string `json:"colors"`
}

func main() {
	field, state, heat := palette.Generate()
	for name, f := range map[string]file{
		"field.json": {"field", palette.FieldRule, field},
		"state.json": {"state", palette.StateRule, state},
		"heat.json":  {"heat", palette.HeatRule, heat},
	} {
		b, err := json.MarshalIndent(f, "", "  ")
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(name, append(b, '\n'), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
