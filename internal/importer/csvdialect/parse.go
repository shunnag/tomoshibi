// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package csvdialect reads channel data exported by Ambient and Tomoshibi.
package csvdialect

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/compat/tsparse"
)

// Options controls timestamp interpretation and the size of the result.
type Options struct {
	Zone    *time.Location // zone for local timestamps, UTC if nil
	MaxRows int            // maximum data records, including rejected ones, default 100,000
}

// Result holds the field labels in d1..d8 order and the rows in file order.
// Dialect identifies the header: ambient-2016 (時刻), ambient-2017 (created),
// ambient-2024 (created with cmnt), or tomoshibi (the extra hide column).
// Default Tomoshibi exports share the ambient-2024 header.
type Result struct {
	Dialect string
	Fields  []string
	Rows    []Row
	Errors  []RowError
}

// Row uses the timestamp, field mask and coordinate order of domain.Point.
type Row struct {
	Created  int64
	D        [8]float64
	Has      uint8
	HasLoc   bool
	Lat, Lng float64
	Cmnt     string
}

// RowError identifies a rejected record by its first physical line (one-based).
type RowError struct {
	Line int
	Msg  string
}

// Parse reads records incrementally and collects them. Invalid data
// records are reported in Errors. A bad header, an I/O error or an exceeded
// row limit fails the import.
func Parse(r io.Reader, opt Options) (*Result, error) {
	var result Result
	h, err := Scan(r, opt, func(row Row) error {
		result.Rows = append(result.Rows, row)
		return nil
	}, func(e RowError) error {
		result.Errors = append(result.Errors, e)
		return nil
	})
	if err != nil {
		return nil, err
	}
	result.Dialect, result.Fields = h.Dialect, h.Fields
	return &result, nil
}

// Header is what Scan read from the header record.
type Header struct {
	Dialect string
	Fields  []string
}

// Scan reads records incrementally like Parse, but hands each data row to
// row and each rejected record to bad in file order instead of collecting
// them, so that a caller can read a large file in constant memory. An
// error returned by either callback stops the scan and is returned. A bad
// header, an I/O error or an exceeded row limit (rows and rejected records
// together) fail the scan.
func Scan(r io.Reader, opt Options, row func(Row) error, bad func(RowError) error) (Header, error) {
	if r == nil {
		return Header{}, errors.New("CSV input is nil")
	}
	if opt.MaxRows < 0 {
		return Header{}, errors.New("MaxRows must be nonnegative")
	}
	if opt.MaxRows == 0 {
		opt.MaxRows = 100_000
	}
	if opt.Zone == nil {
		opt.Zone = time.UTC
	}
	rules := tsparse.Rules{Instance: opt.Zone, Space: tsparse.ZoneInstance, T: tsparse.ZoneUTC}

	in := bufio.NewReader(r)
	const bom = "\xef\xbb\xbf"
	prefix, err := in.Peek(len(bom))
	if err != nil && err != io.EOF {
		return Header{}, err
	}
	if string(prefix) == bom {
		_, _ = in.Discard(len(bom))
	}
	lines := &exportLines{source: in}
	reader := csv.NewReader(lines)
	reader.FieldsPerRecord = -1 // the original exporter omitted empty comments
	header, err := reader.Read()
	if err != nil {
		return Header{}, fmt.Errorf("reading CSV header: %w", err)
	}
	layout, err := parseHeader(header)
	if err != nil {
		return Header{}, err
	}
	h := Header{Dialect: layout.dialect, Fields: layout.fields}
	if layout.comment {
		lines.commentColumn = layout.fixed
	}
	reader.ReuseRecord = true
	records := 0
	for {
		lines.first = true
		record, err := reader.Read()
		if err == io.EOF {
			return h, nil
		}
		var csvErr *csv.ParseError
		if err != nil && !errors.As(err, &csvErr) {
			return Header{}, err
		}
		if records == opt.MaxRows {
			return Header{}, fmt.Errorf("CSV exceeds MaxRows (%d)", opt.MaxRows)
		}
		records++
		if csvErr != nil {
			if err := bad(RowError{Line: csvErr.StartLine, Msg: csvErr.Error()}); err != nil {
				return Header{}, err
			}
			continue
		}
		parsed, err := layout.parseRow(record, rules)
		if err != nil {
			line, _ := reader.FieldPos(0)
			if err := bad(RowError{Line: line, Msg: err.Error()}); err != nil {
				return Header{}, err
			}
			continue
		}
		if err := row(parsed); err != nil {
			return Header{}, err
		}
	}
}

type layout struct {
	dialect string
	fields  []string
	fixed   int // number of columns before the optional comment cell
	loc     bool
	hide    bool
	comment bool
}

func parseHeader(header []string) (layout, error) {
	var h layout
	for _, cell := range header {
		if !utf8.ValidString(cell) {
			return h, errors.New("CSV header contains invalid UTF-8")
		}
	}
	switch header[0] {
	case "時刻":
		h.dialect = "ambient-2016"
	case "created":
		h.dialect = "ambient-2017"
	default:
		return h, errors.New("first CSV column must be created or 時刻")
	}

	// Only suffixes have special meaning. A user label can itself be
	// "cmnt", "lat", "hide", or even another field's default name.
	cols := header[1:]
	if len(cols) > 0 && cols[len(cols)-1] == "cmnt" {
		h.comment = true
		cols = cols[:len(cols)-1]
		if header[0] == "created" {
			h.dialect = "ambient-2024"
		}
	}
	h.fixed = 1 + len(cols)
	// Tomoshibi writes hide after all eight data fields, before cmnt.
	if h.comment && len(cols) > 8 && cols[len(cols)-1] == "hide" {
		h.hide = true
		h.dialect = "tomoshibi"
		cols = cols[:len(cols)-1]
	}
	if len(cols) >= 2 && (!h.hide || len(cols) > 8) && cols[len(cols)-2] == "lat" && cols[len(cols)-1] == "lng" {
		h.loc = true
		cols = cols[:len(cols)-2]
	}
	if len(cols) > 8 {
		return h, errors.New("CSV header has more than eight data fields")
	}
	h.fields = cols
	return h, nil
}

func (h layout) parseRow(record []string, rules tsparse.Rules) (Row, error) {
	var row Row
	if len(record) < h.fixed || (!h.comment && len(record) > h.fixed) {
		return row, fmt.Errorf("expected %d data columns before any comment, got %d columns", h.fixed, len(record))
	}
	created, err := tsparse.FromString(strings.TrimSpace(record[0]), false, rules)
	if err != nil {
		return row, errors.New("invalid created timestamp")
	}
	row.Created = created
	for i := range h.fields {
		cell := strings.TrimSpace(record[1+i])
		if cell == "" {
			continue
		}
		v, ok := number(cell)
		if !ok {
			return row, fmt.Errorf("d%d must be a finite number", i+1)
		}
		row.D[i] = v
		row.Has |= 1 << i
	}
	if h.loc {
		i := 1 + len(h.fields)
		lat, lng := strings.TrimSpace(record[i]), strings.TrimSpace(record[i+1])
		if lat != "" || lng != "" {
			var latOK, lngOK bool
			row.Lat, latOK = number(lat)
			row.Lng, lngOK = number(lng)
			if !latOK || !lngOK {
				return row, errors.New("lat and lng must both be finite numbers")
			}
			row.HasLoc = true
		}
	}
	// Row has no hide member. Consume the metadata in its own column.
	if h.hide {
		switch record[h.fixed-1] {
		case "", "0", "1":
		default:
			return row, errors.New("hide must be empty, 0 or 1")
		}
	}
	if len(record) > h.fixed {
		row.Cmnt = strings.Join(record[h.fixed:], ",")
		if !utf8.ValidString(row.Cmnt) {
			return row, errors.New("cmnt contains invalid UTF-8")
		}
	}
	return row, nil
}

func number(cell string) (float64, bool) {
	if strings.ContainsAny(cell, "xX_") { // ParseFloat also accepts Go hex floats and underscores.
		return 0, false
	}
	v, err := strconv.ParseFloat(cell, 64)
	return v, err == nil && !math.IsInf(v, 0) && !math.IsNaN(v)
}
