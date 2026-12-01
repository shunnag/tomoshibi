// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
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

// ingestBody is an ingest body after the checks that need no store access
// (syntax, point count). The points themselves are only built by points,
// which the device service calls once the channel and the write key have
// been accepted: an unauthorised request costs one pass over its body and
// no allocation per point.
type ingestBody struct {
	writeKey *string
	count    int    // points the body carries (at most the limit plus one)
	data     []byte // JSON: the point object, or the "data" array
	form     []byte // form body (data nil)
}

// parseIngest checks the body of POST /data, /dataarray (JSON first) or
// /urldataarray (form first) (SPEC I1, I2, I4, 1.4, 1.5, C-18). The
// status is 0 for a usable body, 400 for one that is neither JSON nor a
// form, and 413 for one that carries more than maxPoints points
// (ingest.max_points_per_request; 0 = no limit).
func parseIngest(raw []byte, route RouteID, maxPoints int) (ingestBody, int) {
	b := trimBody(raw)
	if len(b) == 0 {
		return ingestBody{}, http.StatusBadRequest
	}
	var out ingestBody
	jsonFirst := route != RoutePostURLDataArray || b[0] == '{' || b[0] == '['
	switch {
	case jsonFirst && json.Valid(b):
		if b[0] != '{' {
			return ingestBody{}, http.StatusBadRequest // JSON, but not an object (I4)
		}
		out = jsonIngest(b, route, maxPoints)
	case jsonFirst && !looksLikeForm(b):
		return ingestBody{}, http.StatusBadRequest
	default:
		var ok bool
		if out, ok = formIngest(b, maxPoints); !ok {
			return ingestBody{}, http.StatusBadRequest
		}
	}
	if maxPoints > 0 && out.count > maxPoints {
		return ingestBody{}, http.StatusRequestEntityTooLarge
	}
	return out, 0
}

// jsonIngest reads the members of a JSON ingest body: the last writeKey
// and data win, as in a decoded object; other members are only looked at
// for their names.
func jsonIngest(obj []byte, route RouteID, maxPoints int) ingestBody {
	var out ingestBody
	var data []byte
	top := false
	for k, v := range members(obj) {
		switch i := memberIndex(k); {
		case i == memWriteKey:
			out.writeKey = nil
			if v[0] == '"' {
				s := jsonString(v)
				out.writeKey = &s
			}
		case i == memData:
			data = v
		case isPointMember(i):
			top = true
		}
	}
	switch {
	case data != nil && data[0] == '[':
		out.data = data
		for e := range elements(data) {
			if e[0] == '{' { // other elements are skipped
				out.count++
				if maxPoints > 0 && out.count > maxPoints {
					break
				}
			}
		}
	case data != nil && data[0] == '{':
		out.data, out.count = data, 1
	case route == RoutePostData || top:
		out.data, out.count = obj, 1
	}
	return out
}

// pointMembers are the members that make a body without "data" a point.
var pointMembers = []string{"d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8", "lat", "lng", "created", "cmnt"}

// formIngest reads the shape of a form body without building its points.
func formIngest(b []byte, maxPoints int) (ingestBody, bool) {
	out := ingestBody{form: b}
	top := false
	n, hasData, err := qsform.Inspect(b, maxPoints, func(key, value string) {
		if key == "writeKey" {
			s := value
			out.writeKey = &s
		}
		if !top && contains(pointMembers, key) {
			top = true
		}
	})
	if err != nil {
		return ingestBody{}, false
	}
	switch {
	case hasData:
		out.count = n
	case top:
		out.count = 1
	}
	return out, true
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// points builds the points of a checked body in body order (I8-I13).
func (b ingestBody) points() []core.InPoint {
	switch {
	case b.form != nil:
		f, err := qsform.ParseForm(b.form)
		if err != nil {
			return nil // parseIngest accepted it: cannot happen
		}
		return formBody(f)
	case b.count == 0:
		return nil
	case b.data[0] == '[':
		out := make([]core.InPoint, 0, b.count)
		for e := range elements(b.data) {
			if e[0] == '{' {
				out = append(out, jsonPoint(e))
			}
		}
		return out
	}
	return []core.InPoint{jsonPoint(b.data)}
}

func formBody(f qsform.Form) []core.InPoint {
	if f.HasData {
		out := make([]core.InPoint, 0, len(f.Elements))
		for _, e := range f.Elements {
			out = append(out, formPoint(e))
		}
		return out
	}
	for _, k := range pointMembers {
		if _, ok := f.Top[k]; ok {
			return []core.InPoint{formPoint(f.Top)}
		}
	}
	return nil
}

var fieldNames = [8]string{"d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8"}

// jsonMembers returns the raw values of the members an ingest or annotate
// body reads, by member index; the last of duplicate members wins.
func jsonMembers(obj []byte) (vals [memCount][]byte) {
	for k, v := range members(obj) {
		if i := memberIndex(k); i >= 0 {
			vals[i] = v
		}
	}
	return vals
}

// jsonPoint applies I8-I13 to one raw JSON point object.
func jsonPoint(obj []byte) core.InPoint {
	m := jsonMembers(obj)
	var p core.InPoint
	for i := range fieldNames {
		if v, ok := jsonNumber(m[memD1+i]); ok {
			p.D[i], p.Has = v, p.Has|1<<uint(i)
		}
	}
	lat, okLat := jsonNumber(m[memLat])
	lng, okLng := jsonNumber(m[memLng])
	setLoc(&p, lat, lng, okLat && okLng)
	if c, ok := jsonComment(m[memCmnt]); ok {
		p.Cmnt = c
	}
	p.Created = jsonCreated(m[memCreated], m[memTime])
	return p
}

// jsonComment converts a raw cmnt value: a string, or a number as
// ECMAScript prints it, cut to 64 code points (I13); ok is false for any
// other type.
func jsonComment(v []byte) (string, bool) {
	switch {
	case v == nil:
		return "", false
	case v[0] == '"':
		return cutComment(jsonString(v)), true
	case isNumber(v):
		return cutComment(numberText(json.Number(v))), true
	}
	return "", false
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

// jsonCreated classifies a raw JSON "created" member and its sibling
// "time" flag (SPEC C1-C4, C9); nil means absent.
func jsonCreated(v, timeFlag []byte) core.CreatedInput {
	var c core.CreatedInput
	switch {
	case v == nil || v[0] == 'n':
		c.Kind = core.CreatedAbsent
	case isNumber(v):
		f, err := strconv.ParseFloat(string(v), 64)
		if err != nil || math.IsInf(f, 0) {
			c.Kind = core.CreatedOther
		} else {
			c.Kind, c.Num = core.CreatedNumber, f
		}
	case v[0] == '"':
		c.Str = jsonString(v)
		c.Kind = core.CreatedString
		if c.Str == "" {
			c.Kind = core.CreatedAbsent
		}
	default:
		c.Kind = core.CreatedOther
	}
	switch {
	case timeFlag == nil:
	case isNumber(timeFlag):
		f, err := strconv.ParseFloat(string(timeFlag), 64)
		c.Seconds = err == nil && f == 1
	case timeFlag[0] == '"':
		c.Seconds = jsonString(timeFlag) == "1"
	}
	return c
}

// jsonNumber coerces a raw JSON value to a finite number: numbers as they
// are, numeric strings parsed (SPEC I8); anything else is absent (I9).
func jsonNumber(v []byte) (float64, bool) {
	switch {
	case v == nil:
		return 0, false
	case isNumber(v):
		f, err := strconv.ParseFloat(string(v), 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return 0, false
		}
		return f, true
	case v[0] == '"':
		return decimal(jsonString(v))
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
// Like the ingest bodies it is read without building a value per member.
func parsePut(raw []byte) (putBody, bool) {
	var out putBody
	b := trimBody(raw)
	if len(b) == 0 {
		return out, false
	}
	if json.Valid(b) {
		if b[0] != '{' {
			return out, false // JSON, but not an object (I4)
		}
		m := jsonMembers(b)
		if v := m[memWriteKey]; v != nil && v[0] == '"' {
			s := jsonString(v)
			out.writeKey = &s
		}
		out.created = jsonCreated(m[memCreated], m[memTime])
		if c, ok := jsonComment(m[memCmnt]); ok {
			out.cmnt = &c
		}
		out.hide = jsonHide(m[memHide])
		return out, true
	}
	if !looksLikeForm(b) {
		return out, false
	}
	var created, timeFlag string
	_, _, err := qsform.Inspect(b, -1, func(key, value string) {
		switch key {
		case "writeKey":
			s := value
			out.writeKey = &s
		case "created":
			created = value
		case "time":
			timeFlag = value
		case "cmnt":
			s := cutComment(value)
			out.cmnt = &s
		case "hide":
			out.hide = hideText(value)
		}
	})
	if err != nil {
		return out, false
	}
	out.created = formCreated(created, timeFlag)
	return out, true
}

// jsonHide accepts true/false, the strings "true"/"false" and the numbers
// (or digit strings) 1/0 (SPEC 1.9); anything else leaves hide unchanged.
func jsonHide(v []byte) *bool {
	t, f := true, false
	switch {
	case v == nil:
	case v[0] == 't':
		return &t
	case v[0] == 'f':
		return &f
	case v[0] == '"':
		return hideText(jsonString(v))
	case isNumber(v):
		switch n, err := strconv.ParseFloat(string(v), 64); {
		case err == nil && n == 1:
			return &t
		case err == nil && n == 0:
			return &f
		}
	}
	return nil
}

// hideText reads a hide value given as a string.
func hideText(s string) *bool {
	t, f := true, false
	switch strings.Trim(s, asciiSpace) {
	case "true", "1":
		return &t
	case "false", "0":
		return &f
	}
	return nil
}
