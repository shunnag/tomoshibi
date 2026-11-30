// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package encode

import (
	"strconv"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat/jsnum"
	"github.com/shunnag/tomoshibi/internal/domain"
)

// AppendTime appends epoch milliseconds as a quoted
// "YYYY-MM-DDTHH:mm:ss.sssZ" string (SPEC 1.2).
func AppendTime(dst []byte, ms int64) []byte {
	return time.UnixMilli(ms).UTC().AppendFormat(dst, `"2006-01-02T15:04:05.000Z"`)
}

// AppendPoint appends one data row: present d1..d8 ascending, loc as
// [lng,lat], cmnt when non-empty, hide when set, created last (SPEC R2).
func AppendPoint(dst []byte, p domain.Point) []byte {
	return appendPoint(dst, p, "")
}

// An id selects the lastdata shape (SPEC 2.2), which omits hide and ends in _id.
func appendPoint(dst []byte, p domain.Point, id string) []byte {
	dst = append(dst, '{')
	for i := range p.D {
		if value, ok := p.Value(i); ok {
			dst = append(dst, '"', 'd', '1'+byte(i), '"', ':')
			dst = jsnum.AppendFloat(dst, value)
			dst = append(dst, ',')
		}
	}
	if p.HasLoc {
		dst = append(dst, `"loc":`...)
		dst = appendLocation(dst, p.Lng, p.Lat)
		dst = append(dst, ',')
	}
	if p.Cmnt != "" {
		dst = append(dst, `"cmnt":`...)
		dst = AppendString(dst, p.Cmnt)
		dst = append(dst, ',')
	}
	if id == "" && p.Hide != domain.HideUnset {
		dst = append(dst, `"hide":`...)
		dst = strconv.AppendBool(dst, p.Hide == domain.HideTrue)
		dst = append(dst, ',')
	}
	dst = append(dst, `"created":`...)
	dst = AppendTime(dst, p.Created)
	if id != "" {
		dst = append(dst, `,"_id":`...)
		dst = AppendString(dst, id)
	}
	return append(dst, '}')
}

func appendLocation(dst []byte, lng, lat float64) []byte {
	dst = append(dst, '[')
	dst = jsnum.AppendFloat(dst, lng)
	dst = append(dst, ',')
	dst = jsnum.AppendFloat(dst, lat)
	return append(dst, ']')
}

// AppendPoints appends a JSON array of rows in the given order.
func AppendPoints(dst []byte, ps []domain.Point) []byte {
	dst = append(dst, '[')
	for i, p := range ps {
		if i != 0 {
			dst = append(dst, ',')
		}
		dst = AppendPoint(dst, p)
	}
	return append(dst, ']')
}

func appendID(dst []byte, id int64) []byte {
	dst = append(dst, '"')
	dst = strconv.AppendInt(dst, id, 10)
	return append(dst, '"')
}

// AppendLevel1 appends the getchannel level=1 reply
// {"writeKey":"<key>","ch":"<id>"} with writeKey first (SPEC 1.8, C-03).
func AppendLevel1(dst []byte, writeKey string, ch int64) []byte {
	dst = append(dst, `{"writeKey":`...)
	dst = AppendString(dst, writeKey)
	dst = append(dst, `,"ch":`...)
	dst = appendID(dst, ch)
	return append(dst, '}')
}
