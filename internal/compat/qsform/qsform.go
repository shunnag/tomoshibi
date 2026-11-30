// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package qsform

// Pair is one query parameter.
type Pair struct {
	Key   string // percent-decoded name
	Raw   string // value exactly as received
	Value string // value percent-decoded; "+" kept as "+"
}

// Query is the ordered list of parameters of a query string.
type Query []Pair

// ParseQuery splits a raw query string (without "?") on "&". It never fails:
// malformed escapes are kept literally.
func ParseQuery(raw string) Query {
	panic("qsform: not implemented (M1 W3b)")
}

// Get returns the first parameter named key.
func (q Query) Get(key string) (Pair, bool) {
	for _, p := range q {
		if p.Key == key {
			return p, true
		}
	}
	return Pair{}, false
}

// DecodeTime decodes a start, end or date value: percent-decoding with "+"
// read as a space (SPEC T12).
func DecodeTime(raw string) string {
	panic("qsform: not implemented (M1 W3b)")
}

// Form is a parsed application/x-www-form-urlencoded body.
type Form struct {
	// Top holds the members outside data[...] (writeKey, and d1.. of an
	// un-nested single point), percent-decoded with "+" as a space.
	Top map[string]string
	// Elements holds the data[i][member] groups ordered by numeric index
	// (empty indices appended in order).
	Elements []map[string]string
	// HasData reports whether any data[...] member was present.
	HasData bool
}

// ParseForm parses a form body (SPEC 1.5). It fails only on input that is
// not a form at all.
func ParseForm(body []byte) (Form, error) {
	panic("qsform: not implemented (M1 W3b)")
}
