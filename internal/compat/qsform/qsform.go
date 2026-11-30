// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package qsform

import (
	"errors"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
)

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
	var q Query
	for key, value := range fields(raw) {
		q = append(q, Pair{Key: percentDecode(key), Raw: value, Value: percentDecode(value)})
	}
	return q
}

// Split before decoding so escaped separators stay inside their field.
func fields(raw string) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for field := range strings.SplitSeq(raw, "&") {
			if field == "" {
				continue
			}
			key, value, _ := strings.Cut(field, "=")
			if !yield(key, value) {
				return
			}
		}
	}
}

// Decode each valid escape once. A stray percent sign in a device key
// can occur alongside valid escapes in the same value.
func percentDecode(s string) string {
	var b strings.Builder
	start := 0
	for i := 0; i+2 < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		v, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
		if err != nil {
			continue
		}
		if start == 0 {
			b.Grow(len(s))
		}
		b.WriteString(s[start:i])
		b.WriteByte(byte(v))
		i += 2
		start = i + 1
	}
	if start == 0 {
		return s
	}
	b.WriteString(s[start:])
	return b.String()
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
	return formDecode(raw)
}

func formDecode(s string) string {
	return percentDecode(strings.ReplaceAll(s, "+", " "))
}

// Form is a parsed application/x-www-form-urlencoded body.
type Form struct {
	// Top holds the members outside data[...] (writeKey, and d1.. of an
	// un-nested single point), percent-decoded with "+" as a space.
	Top map[string]string
	// Elements holds the data[i][member] groups ordered by numeric index
	// (empty indices appended in order). A deeper member keeps its bracket
	// suffix, so d1[unit] stays distinct from a scalar d1.
	Elements []map[string]string
	// HasData reports whether any data[...] member was present.
	HasData bool
}

// ParseForm parses a form body regardless of Content-Type (SPEC 1.5).
// Repeated scalar members take their last value, as in a JSON object.
// Bodies outside the form shape of I1, including JSON bulk, return an error.
func ParseForm(body []byte) (Form, error) {
	raw := string(body)
	head := strings.TrimLeft(raw, " \t\r\n\v\f\uFEFF")
	if !strings.Contains(raw, "=") || strings.HasPrefix(head, "{") || strings.HasPrefix(head, "[") {
		return Form{}, errors.New("qsform: expected a form body")
	}

	form := Form{Top: make(map[string]string)}
	indexed := make(map[string]map[string]string)
	var appended []map[string]string
	var object map[string]string // data[member], the single-object shape of SPEC 1.4
	for key, value := range fields(raw) {
		key, value = formDecode(key), formDecode(value)
		path, isData := strings.CutPrefix(key, "data")
		index, tail, ok := cutBracket(path)
		if !isData || !ok {
			form.Top[key] = value
			continue
		}
		form.HasData = true
		if strings.Trim(index, "0123456789") != "" {
			if object == nil {
				object = make(map[string]string)
			}
			object[index+tail] = value
			continue
		}
		member, nested, ok := cutBracket(tail)
		if !ok || member == "" {
			continue // a scalar or array element is not a point object (1.4)
		}
		member += nested
		if index == "" {
			appended = append(appended, map[string]string{member: value})
			continue
		}
		// Use decimal strings so even a very large sparse index only costs
		// space for the point it names. All spellings of zero map to "".
		index = strings.TrimLeft(index, "0")
		if indexed[index] == nil {
			indexed[index] = make(map[string]string)
		}
		indexed[index][member] = value
	}
	for _, index := range slices.SortedFunc(maps.Keys(indexed), compareIndex) {
		form.Elements = append(form.Elements, indexed[index])
	}
	form.Elements = append(form.Elements, appended...)
	if len(form.Elements) == 0 && object != nil {
		form.Elements = append(form.Elements, object)
	}
	return form, nil
}

// Inspect reads a form body as ParseForm does without building its
// elements: it calls top for every member outside data[...] in body order
// (decoded as in Form.Top; a repeated member is reported each time, so the
// last call carries the value ParseForm keeps) and returns the number of
// elements ParseForm would return and whether any data[...] member was
// present. Counting stops as soon as it passes limit (limit 0: no limit),
// so the result is then limit+1 and the members after that point are not
// reported. With limit < 0 elements are not counted at all (0). The error
// is ParseForm's. Memory stays bounded by the limit, whatever the body.
func Inspect(body []byte, limit int, top func(key, value string)) (elements int, hasData bool, err error) {
	raw := string(body)
	head := strings.TrimLeft(raw, " \t\r\n\v\f\uFEFF")
	if !strings.Contains(raw, "=") || strings.HasPrefix(head, "{") || strings.HasPrefix(head, "[") {
		return 0, false, errors.New("qsform: expected a form body")
	}
	indexed := make(map[string]struct{})
	appended := 0
	object := false
	for key, value := range fields(raw) {
		key = formDecode(key)
		path, isData := strings.CutPrefix(key, "data")
		index, tail, ok := cutBracket(path)
		if !isData || !ok {
			if top != nil {
				top(key, formDecode(value))
			}
			continue
		}
		hasData = true
		if limit < 0 {
			continue
		}
		if strings.Trim(index, "0123456789") != "" {
			object = true
			continue
		}
		if member, _, ok := cutBracket(tail); !ok || member == "" {
			continue
		}
		if index == "" {
			appended++
		} else {
			indexed[strings.TrimLeft(index, "0")] = struct{}{}
		}
		if limit > 0 && len(indexed)+appended > limit {
			return len(indexed) + appended, true, nil
		}
	}
	n := len(indexed) + appended
	if n == 0 && object {
		n = 1
	}
	return n, hasData, nil
}

// cutBracket consumes one [name] from a decoded path.
func cutBracket(path string) (name, tail string, ok bool) {
	path, ok = strings.CutPrefix(path, "[")
	if !ok {
		return "", "", false
	}
	name, tail, ok = strings.Cut(path, "]")
	return name, tail, ok && !strings.Contains(name, "[") && (tail == "" || tail[0] == '[')
}

// With leading zeros removed, decimal indexes sort by length, then by bytes.
func compareIndex(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}
