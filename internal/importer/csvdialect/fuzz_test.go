// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package csvdialect_test

import (
	"math"
	"strings"
	"testing"

	"github.com/shunnag/tomoshibi/internal/importer/csvdialect"
)

func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"", "\ufeff時刻,温度\r\n1970/01/01 00:00:00,0", "created,d1\n1,2",
		"0,0,,,\n1,,0,0,raw,\"text\",", "2,,1,2,\"two\nlines\"",
		"0,NaN,1,,\xff", "0,1,,,\",", strings.Repeat("bad\n", 17),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		// Both arbitrary headers and arbitrary records under a valid header
		// should exercise the parser, even when mutation breaks a seed's header.
		const limit = 16
		for _, header := range []string{"", "created,d1,lat,lng,cmnt\n"} {
			got, err := csvdialect.Parse(strings.NewReader(header+input), csvdialect.Options{MaxRows: limit})
			if err != nil {
				if got != nil {
					t.Fatal("partial result after fatal error")
				}
				continue
			}
			if got.Dialect == "" || len(got.Fields) > 8 || len(got.Rows)+len(got.Errors) > limit {
				t.Fatalf("invalid result dimensions: %+v", got)
			}
			line := 1
			for _, e := range got.Errors {
				if e.Line <= line || e.Msg == "" {
					t.Fatalf("invalid row error after line %d: %+v", line, e)
				}
				line = e.Line
			}
			for _, row := range got.Rows {
				if row.Has>>len(got.Fields) != 0 {
					t.Fatalf("mask %08b exceeds %d fields", row.Has, len(got.Fields))
				}
				for i, v := range row.D {
					if math.IsNaN(v) || math.IsInf(v, 0) || (row.Has&(1<<i) == 0 && v != 0) {
						t.Fatalf("invalid d%d in %+v", i+1, row)
					}
				}
			}
		}
	})
}
