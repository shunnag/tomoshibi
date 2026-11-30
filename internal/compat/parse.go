// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/compat/jsnum"
	"github.com/shunnag/tomoshibi/internal/compat/qsform"
	"github.com/shunnag/tomoshibi/internal/core"
)

// maxCmnt is the comment length in Unicode code points (SPEC I13, C-14).
const maxCmnt = 64

// asciiSpace is the whitespace trimmed around bodies and values (SPEC I2, I8).
const asciiSpace = " \t\r\n\v\f"

// bom is the UTF-8 byte order mark.
var bom = []byte{0xEF, 0xBB, 0xBF}

// trimBody removes surrounding ASCII whitespace and a UTF-8 byte order mark
// (SPEC I2).
func trimBody(b []byte) []byte {
	b = bytes.Trim(b, asciiSpace)
	if t, ok := bytes.CutPrefix(b, bom); ok {
		b = bytes.Trim(t, asciiSpace)
	}
	return b
}

// looksLikeForm reports whether a body that is not JSON should be read as a
// form (SPEC I1): it contains "=" and does not start with "{" or "[".
func looksLikeForm(b []byte) bool {
	return bytes.IndexByte(b, '=') >= 0 && b[0] != '{' && b[0] != '['
}

// decodeObject parses b as one JSON value. valid reports whether b is JSON
// at all; obj is nil when the value is not an object (SPEC I4). Numbers
// stay json.Number.
func decodeObject(b []byte) (obj map[string]any, valid bool) {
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

// ingestBody is a parsed ingest body.
type ingestBody struct {
	writeKey *string
	points   []core.InPoint
}

// parseIngest parses the body of POST /data, /dataarray (JSON first) or
// /urldataarray (form first); ok is false for a 400 (SPEC I1, I2, I4, 1.4,
// 1.5, C-18).
func parseIngest(raw []byte, route RouteID) (ingestBody, bool) {
	b := trimBody(raw)
	if len(b) == 0 {
		return ingestBody{}, false
	}
	jsonFirst := route != RoutePostURLDataArray || b[0] == '{' || b[0] == '['
	if jsonFirst {
		obj, valid := decodeObject(b)
		switch {
		case obj != nil:
			return jsonBody(obj, route), true
		case valid || !looksLikeForm(b): // JSON but not an object, or neither JSON nor a form
			return ingestBody{}, false
		}
	}
	form, err := qsform.ParseForm(b)
	if err != nil {
		return ingestBody{}, false
	}
	return formBody(form), true
}

// pointMembers are the members that make a body without "data" a point.
var pointMembers = []string{"d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8", "lat", "lng", "created", "cmnt"}

func jsonBody(obj map[string]any, route RouteID) ingestBody {
	var out ingestBody
	if s, ok := obj["writeKey"].(string); ok {
		out.writeKey = &s
	}
	switch data := obj["data"].(type) {
	case []any:
		out.points = make([]core.InPoint, 0, len(data))
		for _, e := range data {
			if m, ok := e.(map[string]any); ok { // other elements are skipped
				out.points = append(out.points, jsonPoint(m))
			}
		}
		return out
	case map[string]any:
		out.points = []core.InPoint{jsonPoint(data)}
		return out
	}
	if route == RoutePostData || hasAny(obj, pointMembers) {
		out.points = []core.InPoint{jsonPoint(obj)}
	}
	return out
}

func hasAny[V any](m map[string]V, keys []string) bool {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

func formBody(f qsform.Form) ingestBody {
	var out ingestBody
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
	if hasAny(f.Top, pointMembers) {
		out.points = []core.InPoint{formPoint(f.Top)}
	}
	return out
}

var fieldNames = [8]string{"d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8"}

// jsonPoint applies I8-I13 to one JSON point object.
func jsonPoint(m map[string]any) core.InPoint {
	var p core.InPoint
	for i, name := range fieldNames {
		if v, ok := jsonNumber(m[name]); ok {
			p.D[i], p.Has = v, p.Has|1<<uint(i)
		}
	}
	lat, okLat := jsonNumber(m["lat"])
	lng, okLng := jsonNumber(m["lng"])
	setLoc(&p, lat, lng, okLat && okLng)
	switch c := m["cmnt"].(type) {
	case string:
		p.Cmnt = cutComment(c)
	case json.Number:
		p.Cmnt = cutComment(numberText(c))
	}
	p.Created = jsonCreated(m["created"], m["time"])
	return p
}

// formPoint applies I8-I13 to one form point (all values are strings).
func formPoint(m map[string]string) core.InPoint {
	var p core.InPoint
	for i, name := range fieldNames {
		if s, ok := m[name]; ok {
			if v, ok := decimal(s); ok {
				p.D[i], p.Has = v, p.Has|1<<uint(i)
			}
		}
	}
	lat, okLat := decimal(m["lat"])
	lng, okLng := decimal(m["lng"])
	setLoc(&p, lat, lng, okLat && okLng)
	p.Cmnt = cutComment(m["cmnt"])
	p.Created = formCreated(m["created"], m["time"])
	return p
}

// formCreated classifies a form "created" value (always a string).
func formCreated(s, timeFlag string) core.CreatedInput {
	c := core.CreatedInput{Kind: core.CreatedAbsent, Seconds: timeFlag == "1"}
	if s != "" {
		c.Kind, c.Str = core.CreatedString, s
	}
	return c
}

// setLoc stores a location when both coordinates are numbers in range
// (SPEC I12).
func setLoc(p *core.InPoint, lat, lng float64, ok bool) {
	if ok && lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180 {
		p.HasLoc, p.Lat, p.Lng = true, lat, lng
	}
}

// jsonCreated classifies a JSON "created" member and its sibling "time"
// flag (SPEC C1-C4, C9).
func jsonCreated(v, timeFlag any) core.CreatedInput {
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

// jsonNumber coerces a JSON value to a finite number: numbers as they are,
// numeric strings parsed (SPEC I8); anything else is absent (I9).
func jsonNumber(v any) (float64, bool) {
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

// decimalForm is the number grammar of SPEC I8: optional sign, digits with
// an optional fraction, optional exponent. No hex, no underscores, no
// infinities.
var decimalForm = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

// decimal parses a numeric string after trimming ASCII whitespace.
func decimal(s string) (float64, bool) {
	s = strings.Trim(s, asciiSpace)
	if s == "" || !decimalForm.MatchString(s) {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, false
	}
	return f, true
}

// numberText is the decimal text of a JSON number used as a comment, as
// ECMAScript would print it; the token itself when it does not fit a
// double.
func numberText(n json.Number) string {
	f, err := strconv.ParseFloat(string(n), 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return string(n)
	}
	return jsnum.Format(f)
}

// cutComment makes a comment valid UTF-8 and cuts it to 64 code points
// (SPEC I13, C-14).
func cutComment(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, string(utf8.RuneError))
	}
	n := 0
	for i := range s {
		if n == maxCmnt {
			return s[:i]
		}
		n++
	}
	return s
}

// putBody is a parsed PUT /data body (SPEC 1.9).
type putBody struct {
	writeKey *string
	created  core.CreatedInput
	cmnt     *string
	hide     *bool
}

// parsePut parses a PUT body: a JSON object, or a form by the I1 rule.
func parsePut(raw []byte) (putBody, bool) {
	var out putBody
	b := trimBody(raw)
	if len(b) == 0 {
		return out, false
	}
	obj, valid := decodeObject(b)
	if valid && obj == nil {
		return out, false // JSON, but not an object (I4)
	}
	if obj != nil {
		if s, ok := obj["writeKey"].(string); ok {
			out.writeKey = &s
		}
		out.created = jsonCreated(obj["created"], obj["time"])
		switch c := obj["cmnt"].(type) {
		case string:
			s := cutComment(c)
			out.cmnt = &s
		case json.Number:
			s := cutComment(numberText(c))
			out.cmnt = &s
		}
		out.hide = hideValue(obj["hide"])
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
		out.hide = hideValue(s)
	}
	return out, true
}

// hideValue accepts true/false, the strings "true"/"false" and the numbers
// (or digit strings) 1/0 (SPEC 1.9); anything else leaves hide unchanged.
func hideValue(v any) *bool {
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
