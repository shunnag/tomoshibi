// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package encode

import "github.com/shunnag/tomoshibi/internal/domain"

// AppendString appends s as a JSON string literal escaped like
// JSON.stringify: quote, backslash and the controls \b \f \n \r \t with a
// backslash, other control characters and lone surrogates as \uXXXX,
// everything else (including <, >, & and U+2028) raw.
func AppendString(dst []byte, s string) []byte {
	panic("encode: not implemented (M1 W3d)")
}

// AppendTime appends epoch milliseconds as a quoted
// "YYYY-MM-DDTHH:mm:ss.sssZ" string (SPEC 1.2).
func AppendTime(dst []byte, ms int64) []byte {
	panic("encode: not implemented (M1 W3d)")
}

// AppendPoint appends one data row: present d1..d8 ascending, loc as
// [lng,lat], cmnt when non-empty, hide when set, created last (SPEC R2).
func AppendPoint(dst []byte, p domain.Point) []byte {
	panic("encode: not implemented (M1 W3d)")
}

// AppendPoints appends a JSON array of rows in the given order.
func AppendPoints(dst []byte, ps []domain.Point) []byte {
	panic("encode: not implemented (M1 W3d)")
}

// AppendChannel appends a channel object in the owner shape (owner true) or
// the public shape, members in the order of SPEC 2.2.
func AppendChannel(dst []byte, v domain.ChannelView, owner bool) []byte {
	panic("encode: not implemented (M1 W3d)")
}

// AppendChannels appends a JSON array of owner-shape channel objects.
func AppendChannels(dst []byte, vs []domain.ChannelView) []byte {
	panic("encode: not implemented (M1 W3d)")
}

// AppendLevel1 appends the getchannel level=1 reply
// {"writeKey":"<key>","ch":"<id>"} with writeKey first (SPEC 1.8, C-03).
func AppendLevel1(dst []byte, writeKey string, ch int64) []byte {
	panic("encode: not implemented (M1 W3d)")
}
