// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/shunnag/tomoshibi/internal/compat/qsform"
	"github.com/shunnag/tomoshibi/internal/core"
)

// The oracle* functions are the body parsers as they were before the
// two-step parse (decode into map[string]any, then convert). They are kept
// as the reference that the scanner-based parse must agree with
// (TestParseMatchesOracle, FuzzParseIngest, FuzzParsePut).

func oracleDecodeObject(b []byte) (obj map[string]any, valid bool) {
	if !json.Valid(b) {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	obj, _ = v.(map[string]any)
	return obj, true
}

type oracleIngest struct {
	writeKey *string
	points   []core.InPoint
}

func oracleParseIngest(raw []byte, route RouteID) (oracleIngest, bool) {
	b := trimBody(raw)
	if len(b) == 0 {
		return oracleIngest{}, false
	}
	jsonFirst := route != RoutePostURLDataArray || b[0] == '{' || b[0] == '['
	if jsonFirst {
		obj, valid := oracleDecodeObject(b)
		switch {
		case obj != nil:
			return oracleJSONBody(obj, route), true
		case valid || !looksLikeForm(b):
			return oracleIngest{}, false
		}
	}
	form, err := qsform.ParseForm(b)
	if err != nil {
		return oracleIngest{}, false
	}
	return oracleFormBody(form), true
}

func oracleJSONBody(obj map[string]any, route RouteID) oracleIngest {
	var out oracleIngest
	if s, ok := obj["writeKey"].(string); ok {
		out.writeKey = &s
	}
	switch data := obj["data"].(type) {
	case []any:
		out.points = make([]core.InPoint, 0, len(data))
		for _, e := range data {
			if m, ok := e.(map[string]any); ok {
				out.points = append(out.points, oracleJSONPoint(m))
			}
		}
		return out
	case map[string]any:
		out.points = []core.InPoint{oracleJSONPoint(data)}
		return out
	}
	if route == RoutePostData || oracleHasAny(obj, pointMembers) {
		out.points = []core.InPoint{oracleJSONPoint(obj)}
	}
	return out
}

func oracleHasAny[V any](m map[string]V, keys []string) bool {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

func oracleFormBody(f qsform.Form) oracleIngest {
	var out oracleIngest
	if s, ok := f.Top["writeKey"]; ok {
		out.writeKey = &s
	}
	if f.HasData {
		out.points = make([]core.InPoint, 0, len(f.Elements))
		for _, e := range f.Elements {
			out.points = append(out.points, formPoint(e))
		}
		return out
	}
	if oracleHasAny(f.Top, pointMembers) {
		out.points = []core.InPoint{formPoint(f.Top)}
	}
	return out
}

func oracleJSONPoint(m map[string]any) core.InPoint {
	var p core.InPoint
	for i, name := range fieldNames {
		if v, ok := oracleJSONNumber(m[name]); ok {
			p.D[i], p.Has = v, p.Has|1<<uint(i)
		}
	}
	lat, okLat := oracleJSONNumber(m["lat"])
	lng, okLng := oracleJSONNumber(m["lng"])
	setLoc(&p, lat, lng, okLat && okLng)
	switch c := m["cmnt"].(type) {
	case string:
		p.Cmnt = cutComment(c)
	case json.Number:
		p.Cmnt = cutComment(numberText(c))
	}
	p.Created = oracleJSONCreated(m["created"], m["time"])
	return p
}

func oracleJSONCreated(v, timeFlag any) core.CreatedInput {
	var c core.CreatedInput
	switch x := v.(type) {
	case nil:
		c.Kind = core.CreatedAbsent
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil || math.IsInf(f, 0) {
			c.Kind = core.CreatedOther
		} else {
			c.Kind, c.Num = core.CreatedNumber, f
		}
	case string:
		c.Kind = core.CreatedString
		if x == "" {
			c.Kind = core.CreatedAbsent
		}
		c.Str = x
	default:
		c.Kind = core.CreatedOther
	}
	switch t := timeFlag.(type) {
	case json.Number:
		f, err := strconv.ParseFloat(string(t), 64)
		c.Seconds = err == nil && f == 1
	case string:
		c.Seconds = t == "1"
	}
	return c
}

func oracleJSONNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return 0, false
		}
		return f, true
	case string:
		return decimal(x)
	}
	return 0, false
}

func oracleParsePut(raw []byte) (putBody, bool) {
	var out putBody
	b := trimBody(raw)
	if len(b) == 0 {
		return out, false
	}
	obj, valid := oracleDecodeObject(b)
	if valid && obj == nil {
		return out, false
	}
	if obj != nil {
		if s, ok := obj["writeKey"].(string); ok {
			out.writeKey = &s
		}
		out.created = oracleJSONCreated(obj["created"], obj["time"])
		switch c := obj["cmnt"].(type) {
		case string:
			s := cutComment(c)
			out.cmnt = &s
		case json.Number:
			s := cutComment(numberText(c))
			out.cmnt = &s
		}
		out.hide = oracleHideValue(obj["hide"])
		return out, true
	}
	if !looksLikeForm(b) {
		return out, false
	}
	f, err := qsform.ParseForm(b)
	if err != nil {
		return out, false
	}
	if s, ok := f.Top["writeKey"]; ok {
		out.writeKey = &s
	}
	out.created = formCreated(f.Top["created"], f.Top["time"])
	if s, ok := f.Top["cmnt"]; ok {
		s = cutComment(s)
		out.cmnt = &s
	}
	if s, ok := f.Top["hide"]; ok {
		out.hide = oracleHideValue(s)
	}
	return out, true
}

func oracleHideValue(v any) *bool {
	t, f := true, false
	switch x := v.(type) {
	case bool:
		return &x
	case string:
		switch strings.Trim(x, asciiSpace) {
		case "true", "1":
			return &t
		case "false", "0":
			return &f
		}
	case json.Number:
		switch n, err := strconv.ParseFloat(string(x), 64); {
		case err == nil && n == 1:
			return &t
		case err == nil && n == 0:
			return &f
		}
	}
	return nil
}
