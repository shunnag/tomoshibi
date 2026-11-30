// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package encode

import (
	"unicode/utf16"
	"unicode/utf8"
)

// AppendString appends s as a JSON string literal escaped like JSON.stringify.
// Go strings normally contain UTF-8. A surrogate code unit can be supplied
// using its three-byte WTF-8 spelling. Adjacent high and low surrogates form
// one scalar; lone surrogates are escaped. Other malformed bytes become U+FFFD.
func AppendString(dst []byte, s string) []byte {
	dst = append(dst, '"')
	for len(s) > 0 {
		r, size := rune(s[0]), 1
		if r >= utf8.RuneSelf {
			r, size = decodeStringRune(s)
		}
		s = s[size:]
		switch r {
		case '"', '\\':
			dst = append(dst, '\\', byte(r))
		case '\b':
			dst = append(dst, `\b`...)
		case '\t':
			dst = append(dst, `\t`...)
		case '\n':
			dst = append(dst, `\n`...)
		case '\f':
			dst = append(dst, `\f`...)
		case '\r':
			dst = append(dst, `\r`...)
		default:
			if r < 0x20 || utf16.IsSurrogate(r) {
				dst = appendHexEscape(dst, r)
			} else {
				dst = utf8.AppendRune(dst, r)
			}
		}
	}
	return append(dst, '"')
}

func decodeStringRune(s string) (rune, int) {
	unit := surrogate(s)
	if unit == 0 {
		return utf8.DecodeRuneInString(s)
	}
	if unit < 0xdc00 {
		if low := surrogate(s[3:]); low >= 0xdc00 {
			return utf16.DecodeRune(unit, low), 6
		}
	}
	return unit, 3
}

// surrogate returns the UTF-16 surrogate at the start of s, or zero.
func surrogate(s string) rune {
	if len(s) < 3 || s[0] != 0xed || s[1] < 0xa0 || s[1] > 0xbf || s[2]&0xc0 != 0x80 {
		return 0
	}
	return 0xd800 + rune(s[1]-0xa0)<<6 + rune(s[2]&0x3f)
}

func appendHexEscape(dst []byte, r rune) []byte {
	const hex = "0123456789abcdef"
	return append(dst, '\\', 'u', hex[r>>12], hex[(r>>8)&15], hex[(r>>4)&15], hex[r&15])
}
