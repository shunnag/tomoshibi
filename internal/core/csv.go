// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat/jsnum"
	"github.com/shunnag/tomoshibi/internal/compat/tsparse"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// CSVOptions select the format of WriteCSV (SPEC 4.8, Tomoshibi column).
type CSVOptions struct {
	// UTC writes created as YYYY-MM-DDTHH:mm:ss.sssZ; otherwise it is
	// YYYY-MM-DD HH:mm:ss.SSS in Location.
	UTC      bool
	Location *time.Location
	// HideColumn adds a "hide" column before cmnt: 1, 0 or empty (never set).
	HideColumn bool
	// SpreadsheetSafe prefixes text cells (field names, comments) that a
	// spreadsheet would evaluate (=, +, -, @, tab, CR) with an apostrophe.
	SpreadsheetSafe bool
}

// csvLocalLayout is the created column in local mode (SPEC 4.8).
const csvLocalLayout = "2006-01-02 15:04:05.000"

// csvBOM starts the file (SPEC 4.8: UTF-8 with BOM).
const csvBOM = "\xef\xbb\xbf"

// errFoundLocation stops the location pre-scan.
var errFoundLocation = errors.New("found")

// WriteCSV streams the rows of q (oldest first) as the CSV of SPEC 4.8:
// UTF-8 with BOM, CRLF, header created,<field names or dN>[,lat,lng]
// [,hide],cmnt, one row per point; RFC 4180 quoting where needed. The
// lat,lng columns are present when any exported row has a location, which
// a first pass over the same rows finds out without holding them in memory.
func WriteCSV(ctx context.Context, pts store.Points, c domain.Channel, q store.ScanQuery, o CSVOptions, w io.Writer) error {
	hasLoc := false
	err := pts.Scan(ctx, q, func(p domain.Point) error {
		if p.HasLoc {
			hasLoc = true
			return errFoundLocation
		}
		return nil
	})
	if err != nil && !errors.Is(err, errFoundLocation) {
		return err
	}
	loc := o.Location
	if loc == nil {
		loc = time.UTC
	}
	bw := bufio.NewWriterSize(w, 64<<10)
	line := []byte(csvBOM + "created")
	for i, f := range c.Fields {
		name := f.Name
		if name == "" {
			name = "d" + strconv.Itoa(i+1)
		}
		line = appendCSVCell(append(line, ','), name, o.SpreadsheetSafe)
	}
	if hasLoc {
		line = append(line, ",lat,lng"...)
	}
	if o.HideColumn {
		line = append(line, ",hide"...)
	}
	line = append(line, ",cmnt\r\n"...)
	if _, err := bw.Write(line); err != nil {
		return err
	}
	err = pts.Scan(ctx, q, func(p domain.Point) error {
		line = line[:0]
		if o.UTC {
			line = append(line, tsparse.FormatMillis(p.Created)...)
		} else {
			line = time.UnixMilli(p.Created).In(loc).AppendFormat(line, csvLocalLayout)
		}
		for i := 0; i < 8; i++ {
			line = append(line, ',')
			if v, ok := p.Value(i); ok {
				line = jsnum.AppendFloat(line, v)
			}
		}
		if hasLoc {
			line = append(line, ',')
			if p.HasLoc {
				line = append(jsnum.AppendFloat(line, p.Lat), ',')
				line = jsnum.AppendFloat(line, p.Lng)
			} else {
				line = append(line, ',')
			}
		}
		if o.HideColumn {
			line = append(line, ',')
			switch p.Hide {
			case domain.HideTrue:
				line = append(line, '1')
			case domain.HideFalse:
				line = append(line, '0')
			}
		}
		line = appendCSVCell(append(line, ','), p.Cmnt, o.SpreadsheetSafe)
		line = append(line, '\r', '\n')
		_, err := bw.Write(line)
		return err
	})
	if err != nil {
		return err
	}
	return bw.Flush()
}

// appendCSVCell appends s as one CSV cell, quoted per RFC 4180 when it
// holds a comma, a quote or a line break; with safe, a leading character
// that spreadsheets evaluate gets an apostrophe first.
func appendCSVCell(dst []byte, s string, safe bool) []byte {
	if safe && s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		s = "'" + s
	}
	if !strings.ContainsAny(s, ",\"\r\n") {
		return append(dst, s...)
	}
	dst = append(dst, '"')
	dst = append(dst, strings.ReplaceAll(s, "\"", "\"\"")...)
	return append(dst, '"')
}

// ParseExportBound reads the start or end of an export range. A date alone
// (YYYY-MM-DD) is the start of that day in loc, or for an end its last
// millisecond; other values are read like the device API's timestamps
// with zone-less values in loc.
func ParseExportBound(s string, loc *time.Location, end bool) (int64, error) {
	s = strings.TrimSpace(s)
	if !tsparse.HasTime(s) {
		if from, to, err := tsparse.Day(s, loc); err == nil {
			if end {
				return to - 1, nil
			}
			return from, nil
		}
	}
	return tsparse.FromString(s, false, tsparse.Rules{Instance: loc, Space: tsparse.ZoneInstance, T: tsparse.ZoneInstance})
}
