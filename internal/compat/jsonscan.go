// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import (
	"bytes"
	"encoding/json"
	"iter"
	"unicode/utf8"
)

// The functions below walk JSON text that json.Valid has accepted, without
// building values: members and elements are handed out as slices of the
// body, and only what a caller asks for is decoded. Bodies of unauthorised
// requests are therefore checked at the cost of one pass and no
// allocation per element (pre-authentication amplification).
//
// Every function assumes valid JSON; on anything else it may panic.

// skipSpace returns the index of the first byte at or after i that is not
// JSON whitespace.
func skipSpace(b []byte, i int) int {
	for i < len(b) {
		switch b[i] {
		case ' ', '\t', '\n', '\r':
			i++
		default:
			return i
		}
	}
	return i
}

// skipString returns the index just past the string that starts at b[i].
func skipString(b []byte, i int) int {
	for i++; ; i++ {
		switch b[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
}

// skipValue returns the index just past the value that starts at b[i].
func skipValue(b []byte, i int) int {
	switch b[i] {
	case '"':
		return skipString(b, i)
	case '{', '[':
		depth := 0
		for {
			switch b[i] {
			case '"':
				i = skipString(b, i)
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
			i++
		}
	}
	for i < len(b) {
		switch b[i] {
		case ',', '}', ']', ' ', '\t', '\n', '\r':
			return i
		}
		i++
	}
	return i
}

// members yields the raw key (with its quotes) and the raw value of every
// member of the object obj, in text order (duplicates included).
func members(obj []byte) iter.Seq2[[]byte, []byte] {
	return func(yield func(key, value []byte) bool) {
		i := skipSpace(obj, 1)
		if obj[i] == '}' {
			return
		}
		for {
			ke := skipString(obj, i)
			key := obj[i:ke]
			i = skipSpace(obj, skipSpace(obj, ke)+1) // past the colon
			ve := skipValue(obj, i)
			if !yield(key, obj[i:ve]) {
				return
			}
			i = skipSpace(obj, ve)
			if obj[i] == '}' {
				return
			}
			i = skipSpace(obj, i+1) // past the comma
		}
	}
}

// elements yields the raw value of every element of the array arr.
func elements(arr []byte) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		i := skipSpace(arr, 1)
		if arr[i] == ']' {
			return
		}
		for {
			e := skipValue(arr, i)
			if !yield(arr[i:e]) {
				return
			}
			i = skipSpace(arr, e)
			if arr[i] == ']' {
				return
			}
			i = skipSpace(arr, i+1)
		}
	}
}

// jsonString decodes a raw JSON string as encoding/json does (escapes
// resolved, invalid UTF-8 replaced by U+FFFD).
func jsonString(raw []byte) string {
	in := raw[1 : len(raw)-1]
	if bytes.IndexByte(in, '\\') < 0 && utf8.Valid(in) {
		return string(in)
	}
	var s string
	_ = json.Unmarshal(raw, &s) // valid JSON: cannot fail
	return s
}

// isNumber reports whether a raw value is a JSON number.
func isNumber(raw []byte) bool {
	return raw[0] == '-' || raw[0] >= '0' && raw[0] <= '9'
}

// Member names the ingest and annotate bodies read, by index.
const (
	memD1 = iota // d1..d8 are memD1..memD1+7
	_
	_
	_
	_
	_
	_
	_
	memLat
	memLng
	memCmnt
	memCreated
	memTime
	memWriteKey
	memData
	memHide
	memCount
)

var memberNames = [memCount]string{"d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8",
	"lat", "lng", "cmnt", "created", "time", "writeKey", "data", "hide"}

// memberIndex returns the index in memberNames of a raw key (exact,
// case-sensitive match after unescaping, as encoding/json matches map
// keys), or -1.
func memberIndex(raw []byte) int {
	in := raw[1 : len(raw)-1]
	if bytes.IndexByte(in, '\\') >= 0 {
		s := jsonString(raw)
		for i, n := range memberNames {
			if s == n {
				return i
			}
		}
		return -1
	}
	if len(in) > len("writeKey") {
		return -1
	}
	for i, n := range memberNames {
		if string(in) == n {
			return i
		}
	}
	return -1
}

// isPointMember reports whether a member index is one that makes a body
// without "data" a point (SPEC 1.4): d1..d8, lat, lng, cmnt, created.
func isPointMember(i int) bool { return i >= memD1 && i <= memCreated }
