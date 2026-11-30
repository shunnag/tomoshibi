// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"crypto/subtle"
	"strings"
	"unicode"

	"github.com/shunnag/tomoshibi/internal/store"
)

// matchDeviceKey returns the channel of the first device key that matches
// one of forms (SPEC 1.8): the forms in order (raw, then decoded) compared
// exactly with every key, then the same compared case-insensitively. Every
// comparison is constant-time and every key is compared, so the time does
// not depend on where (or whether) a key matches beyond its length. 0 when
// none matches.
func matchDeviceKey(forms []string, keys []store.DeviceKey) int64 {
	for _, fold := range []bool{false, true} {
		for _, f := range forms {
			var match int64
			for _, k := range keys {
				if devKeyEqual(f, k.Key, fold) && match == 0 {
					match = k.Channel
				}
			}
			if match != 0 {
				return match
			}
		}
	}
	return 0
}

// devKeyEqual compares two device keys in constant time; with fold, both
// are first case-folded (foldCase), which matches exactly what
// strings.EqualFold accepts.
func devKeyEqual(a, b string, fold bool) bool {
	if fold {
		a, b = foldCase(a), foldCase(b)
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// foldCase maps every rune to the smallest rune of its Unicode simple
// case-folding orbit (unicode.SimpleFold), and every invalid byte to
// U+FFFD as strings.EqualFold reads it, so that foldCase(a) == foldCase(b)
// exactly when strings.EqualFold(a, b).
func foldCase(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		m := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			m = min(m, f)
		}
		b.WriteRune(m)
	}
	return b.String()
}
