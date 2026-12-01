// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package palette

import (
	_ "embed"
	"encoding/json"
)

//go:generate go run gen.go

var (
	//go:embed field.json
	fieldJSON []byte
	//go:embed state.json
	stateJSON []byte
	//go:embed heat.json
	heatJSON []byte
)

// Field returns the 12 field colours ("#RRGGBB"); index 0 is colour "1".
func Field() []string { return mustLoad(fieldJSON, 12) }

// State returns the 64 state colours; index 0 is state 1.
func State() []string { return mustLoad(stateJSON, 64) }

// Heat returns the 10 heat steps from cold (0) to hot (9).
func Heat() []string { return mustLoad(heatJSON, 10) }

type file struct {
	Name   string   `json:"name"`
	Rule   string   `json:"rule"`
	Colors []string `json:"colors"`
}

func mustLoad(b []byte, n int) []string {
	var f file
	if err := json.Unmarshal(b, &f); err != nil || len(f.Colors) != n {
		panic("palette: embedded table is malformed")
	}
	return f.Colors
}
