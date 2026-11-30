// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// Chart option objects (SPEC 2.7, 4.7). Clients may send "", null,
// numbers and numeric strings interchangeably; the service stores one
// canonical form: d1..d8 as "none" | "0" | "1", numeric options as numbers
// or "" when blank, opacity and zindex as strings (numeric text or ""),
// datepick and the log flags as booleans, calc as a token and calcrange as
// "none" or a number of minutes. Stored objects are supersets accumulated
// over edits: a type change keeps the options of the old type.

// fieldRule is the per-field selection a chart type needs.
type fieldRule int

const (
	fieldsFree fieldRule = iota // no requirement (list, boxplot, location and photo tiles)
	fieldsAny                   // at least one field shown
	fieldsXY                    // exactly one field "0" (x) and one field "1" (y)
)

// dataChartTypes maps every chart type of data tiles (SPEC 4.7 and the
// number tile) to its field rule.
var dataChartTypes = map[string]fieldRule{
	"line": fieldsAny, "smooth": fieldsAny, "column": fieldsAny, "stackedcolumn": fieldsAny,
	"scatter": fieldsXY, "map": fieldsAny, "timeline": fieldsAny, "gauge": fieldsAny, "bar": fieldsAny,
	"number": fieldsAny, "state": fieldsAny, "list": fieldsFree, "boxplot": fieldsFree,
}

// The option members by kind.
var (
	numberOptions = []string{"v0Min", "v0Max", "v1Min", "v1Max"}
	zoneOptions   = []string{"GMin", "GMax", "YMin", "YMax", "RMin", "RMax"}
	boolOptions   = []string{"datepick", "v0log", "v1log"}
	calcRanges    = map[float64]bool{10: true, 15: true, 20: true, 30: true, 60: true}
	decimalNumber = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)
)

// optionNumber reads a number, a numeric string, "" or null: blank reports
// "" or null; ok is false for anything else (including non-finite values).
func optionNumber(v any) (f float64, blank, ok bool) {
	switch x := numeric(v).(type) {
	case nil:
		return 0, true, true
	case float64:
		return x, false, !math.IsNaN(x) && !math.IsInf(x, 0)
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, true, true
		}
		if !decimalNumber.MatchString(s) {
			return 0, false, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, false, err == nil && !math.IsInf(f, 0)
	}
	return 0, false, false
}

// numeric turns the integer and json.Number values that Go callers may
// pass into float64, the type JSON decoding produces.
func numeric(v any) any {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f
		}
	}
	return v
}

// normalizeOption returns the canonical stored value of one option member,
// or a field error code and message.
func normalizeOption(key string, v any) (out any, code, msg string) {
	v = numeric(v)
	if n := fieldNumber(key); n != 0 {
		switch v {
		case nil, "", "none":
			return "none", "", ""
		case "0", 0.0:
			return "0", "", ""
		case "1", 1.0:
			return "1", "", ""
		}
		return nil, "invalid", `"none", "0" or "1"`
	}
	for _, k := range boolOptions {
		if key == k {
			switch v {
			case nil, "", false, "false":
				return false, "", ""
			case true, "true":
				return true, "", ""
			}
			return nil, "invalid", "true or false"
		}
	}
	for _, k := range numberOptions {
		if key == k {
			f, blank, ok := optionNumber(v)
			switch {
			case !ok:
				return nil, "invalid", "a number, or blank"
			case blank:
				return "", "", ""
			}
			return f, "", ""
		}
	}
	for _, k := range zoneOptions {
		if key == k {
			f, blank, ok := optionNumber(v)
			switch {
			case !ok || !blank && (f < 0 || f > 100):
				return nil, "invalid", "a percentage 0..100, or blank"
			case blank:
				return "", "", ""
			}
			return f, "", ""
		}
	}
	switch key {
	case "n":
		f, blank, ok := optionNumber(v)
		switch {
		case !ok || !blank && (f < 1 || f != math.Trunc(f) || f > math.MaxInt32):
			return nil, "invalid", "a whole number of at least 1, or blank"
		case blank:
			return "", "", ""
		}
		return f, "", ""
	case "calc":
		switch v {
		case nil, "", "none":
			return "none", "", ""
		case "average", "sum":
			return v, "", ""
		}
		return nil, "invalid", "none, average or sum"
	case "calcrange":
		if v == "none" {
			return "none", "", ""
		}
		f, blank, ok := optionNumber(v)
		switch {
		case ok && blank:
			return "none", "", ""
		case !ok || !calcRanges[f]:
			return nil, "invalid", "none, 10, 15, 20, 30 or 60"
		}
		return f, "", ""
	case "opacity":
		f, blank, ok := optionNumber(v)
		switch {
		case !ok || !blank && (f < 0 || f > 1):
			return nil, "invalid", "a number 0..1, or blank"
		case blank:
			return "", "", ""
		}
		return strconv.FormatFloat(f, 'f', -1, 64), "", ""
	case "zindex":
		f, blank, ok := optionNumber(v)
		switch {
		case !ok || !blank && (f < 0 || f > 99 || f != math.Trunc(f)):
			return nil, "invalid", "a whole number 0..99, or blank"
		case blank:
			return "", "", ""
		}
		return strconv.Itoa(int(f)), "", ""
	case "size":
		switch v {
		case nil, "":
			return "", "", ""
		case "m", "l":
			return v, "", ""
		}
		return nil, "invalid", "m or l"
	}
	return nil, "unknown", "unknown chart option"
}

// normalizeOptions returns the canonical form of an input option object.
func normalizeOptions(in map[string]any) (map[string]any, []domain.FieldError) {
	out := make(map[string]any, len(in))
	var bad []domain.FieldError
	for k, v := range in {
		norm, code, msg := normalizeOption(k, v)
		if code != "" {
			bad = append(bad, domain.FieldError{Field: "options/" + k, Code: code, Message: msg})
			continue
		}
		out[k] = norm
	}
	return out, bad
}

// MaxChartPoints is the largest point count n of a chart (the n
// descriptor of web/src/features/charts/options.ts).
const MaxChartPoints = 6000

// chartPointCap is the largest n a chart may store: MaxChartPoints, and no
// more than read.max_rows, the most rows one tile read returns. The chart
// dialog applies the same cap and says so.
func chartPointCap(maxRows int64) int64 {
	if maxRows <= 0 || maxRows > MaxChartPoints {
		return MaxChartPoints
	}
	return maxRows
}

// optionsCheck says which rules of SPEC 4.7 apply to a merged option
// object: the rules whose members the request changed, so that stored
// legacy objects never block an unrelated edit.
type optionsCheck struct {
	infoType domain.InfoType
	typ      string
	all      bool           // creation or a type change: every rule
	input    map[string]any // the members the request sent
	maxRows  int64          // read.max_rows: the upper bound of n
}

func (c optionsCheck) touched(keys ...string) bool {
	if c.all {
		return true
	}
	for _, k := range keys {
		if _, ok := c.input[k]; ok {
			return true
		}
	}
	return false
}

// validateOptions applies the validation rules of SPEC 4.7 to the merged
// (canonical) option object o.
func validateOptions(o map[string]any, c optionsCheck) []domain.FieldError {
	var bad []domain.FieldError
	add := func(field, code, msg string) {
		bad = append(bad, domain.FieldError{Field: "options/" + field, Code: code, Message: msg})
	}
	num := func(k string) (float64, bool) {
		f, ok := o[k].(float64)
		return f, ok
	}
	fields := []string{"d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8"}
	if c.infoType == domain.InfoData && c.touched(fields...) {
		var x, y int
		for _, k := range fields {
			switch o[k] {
			case "0":
				x++
			case "1":
				y++
			}
		}
		switch dataChartTypes[c.typ] {
		case fieldsAny:
			if x+y == 0 {
				add("d1", "no_field", "choose at least one field")
			}
		case fieldsXY:
			if x != 1 || y != 1 {
				add("d1", "xy_fields", "choose one field for x (\"0\") and one for y (\"1\")")
			}
		}
	}
	if c.touched("n") {
		if n, ok := num("n"); ok && n > float64(chartPointCap(c.maxRows)) {
			add("n", "too_large", fmt.Sprintf("at most %d", chartPointCap(c.maxRows)))
		}
	}
	for _, axis := range []string{"v0", "v1"} {
		lo, hi, log := axis+"Min", axis+"Max", axis+"log"
		minV, hasMin := num(lo)
		maxV, hasMax := num(hi)
		if c.touched(lo, hi) && hasMin && hasMax && maxV <= minV {
			add(hi, "not_above_min", "the maximum must be larger than the minimum")
		}
		if c.touched(lo, hi, log) && o[log] == true && (hasMin && minV < 0 || hasMax && maxV < 0) {
			add(log, "negative_bound", "a log axis needs bounds of 0 or more")
		}
	}
	for _, z := range []string{"G", "Y", "R"} {
		lo, hi := z+"Min", z+"Max"
		if !c.touched(lo, hi) {
			continue
		}
		minV, hasMin := num(lo)
		maxV, hasMax := num(hi)
		switch {
		case hasMin != hasMax:
			add(hi, "incomplete_zone", "a zone needs both ends")
		case hasMin && maxV <= minV:
			add(hi, "not_above_min", "the end of a zone must be larger than its start")
		}
	}
	return bad
}
