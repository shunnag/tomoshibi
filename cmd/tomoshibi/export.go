// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat/jsnum"
	"github.com/shunnag/tomoshibi/internal/compat/tsparse"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

func cmdExport(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "csv" {
		return cmdExportCSV(ctx, args[1:], stdout, stderr)
	}
	fmt.Fprintln(stderr, "usage: tomoshibi export csv --channel N [--from T] [--to T] [--time local|utc] [--out FILE] [--data DIR]")
	return 2
}

// cmdExportCSV writes the CSV of SPEC 4.8 (Tomoshibi column): UTF-8 with
// BOM, CRLF, header created,<field names or dN>[,lat,lng],cmnt, oldest row
// first, streamed from the store.
func cmdExportCSV(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("export csv", stderr)
	data := dataFlag(fs)
	chID := fs.Int64("channel", 0, "channel id (required)")
	from := fs.String("from", "", "first time to export, inclusive: YYYY-MM-DD, YYYY-MM-DD HH:MM:SS, RFC 3339 or epoch milliseconds (default: the oldest row)")
	to := fs.String("to", "", "last time to export, inclusive; a date alone includes that whole day (default: the newest row)")
	zone := fs.String("time", "local", "created column and zone-less --from/--to: local (instance time zone) or utc")
	out := fs.String("out", "", "write to this file instead of standard output")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return parseStatus(err)
	}
	switch {
	case len(pos) > 0:
		return usageProblem(stderr, newProblem("余分な引数があります: %q", "unexpected argument %q", pos[0]))
	case *chID <= 0:
		return usageProblem(stderr, newProblem("--channel でチャネル番号を指定してください。", "--channel is required"))
	case *zone != "local" && *zone != "utc":
		return usageProblem(stderr, newProblem("--time は local か utc にしてください。", "--time must be local or utc"))
	}
	o, err := openOffline(ctx, *data, false)
	if err != nil {
		return report(stderr, err)
	}
	defer func() { _ = o.close() }()
	c, err := o.db.Channels().Get(ctx, *chID)
	if errors.Is(err, store.ErrNotFound) {
		return report(stderr, newProblem("チャネル %d がありません。", "there is no channel %d", *chID))
	}
	if err != nil {
		return report(stderr, err)
	}
	loc := time.UTC
	if *zone == "local" {
		name := o.settings.String(config.KeyInstanceTimezone)
		if loc, err = time.LoadLocation(name); err != nil {
			return report(stderr, fmt.Errorf("instance.timezone %q: %w", name, err))
		}
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	if *from != "" {
		if lo, err = parseBound(*from, loc, false); err != nil {
			return report(stderr, newProblem("--from %q を日時として読めません。", "cannot read --from %q as a time", *from))
		}
	}
	if *to != "" {
		if hi, err = parseBound(*to, loc, true); err != nil {
			return report(stderr, newProblem("--to %q を日時として読めません。", "cannot read --to %q as a time", *to))
		}
	}
	if lo > hi {
		return report(stderr, newProblem("--from が --to より後になっています。", "--from is after --to"))
	}
	w := stdout
	var file *os.File
	if *out != "" {
		if file, err = os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600); err != nil {
			return report(stderr, newProblem("ファイル %s を作れません: %v", "cannot create %s: %v", *out, err))
		}
		defer func() { _ = file.Close() }()
		w = file
	}
	q := store.ScanQuery{Channel: c.ID, From: lo, To: hi}
	if err := writeCSV(ctx, o.db.Points(), c, q, *zone == "utc", loc, w); err != nil {
		return report(stderr, newProblem("CSV を書き出せませんでした: %v", "the CSV export failed: %v", err))
	}
	if file != nil {
		if err := file.Close(); err != nil {
			return report(stderr, newProblem("ファイル %s を書き終えられませんでした: %v", "cannot finish writing %s: %v", *out, err))
		}
	}
	return 0
}

// parseBound reads a --from or --to value. Zone-less values are wall-clock
// times in loc; a date alone means the start of that day, or for --to its
// last millisecond.
func parseBound(s string, loc *time.Location, end bool) (int64, error) {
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

// errFound stops the location pre-scan.
var errFound = errors.New("found")

// localLayout is the created column with --time local (SPEC 4.8).
const localLayout = "2006-01-02 15:04:05.000"

// bom is the UTF-8 byte order mark that starts the file (SPEC 4.8).
const bom = "\xef\xbb\xbf"

// writeCSV streams the rows of q to w. The lat,lng columns are present when
// any exported row has a location, which a first pass over the same rows
// finds out without holding them in memory.
func writeCSV(ctx context.Context, pts store.Points, c domain.Channel, q store.ScanQuery, utc bool, loc *time.Location, w io.Writer) error {
	hasLoc := false
	err := pts.Scan(ctx, q, func(p domain.Point) error {
		if p.HasLoc {
			hasLoc = true
			return errFound
		}
		return nil
	})
	if err != nil && !errors.Is(err, errFound) {
		return err
	}
	bw := bufio.NewWriterSize(w, 64<<10)
	line := []byte(bom + "created")
	for i, f := range c.Fields {
		name := f.Name
		if name == "" {
			name = "d" + strconv.Itoa(i+1)
		}
		line = appendCell(append(line, ','), name)
	}
	if hasLoc {
		line = append(line, ",lat,lng"...)
	}
	line = append(line, ",cmnt\r\n"...)
	if _, err := bw.Write(line); err != nil {
		return err
	}
	err = pts.Scan(ctx, q, func(p domain.Point) error {
		line = line[:0]
		if utc {
			line = append(line, tsparse.FormatMillis(p.Created)...)
		} else {
			line = time.UnixMilli(p.Created).In(loc).AppendFormat(line, localLayout)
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
		line = appendCell(append(line, ','), p.Cmnt)
		line = append(line, '\r', '\n')
		_, err := bw.Write(line)
		return err
	})
	if err != nil {
		return err
	}
	return bw.Flush()
}

// appendCell appends s as one CSV cell, quoted per RFC 4180 when it holds a
// comma, a quote or a line break.
func appendCell(dst []byte, s string) []byte {
	if !strings.ContainsAny(s, ",\"\r\n") {
		return append(dst, s...)
	}
	dst = append(dst, '"')
	dst = append(dst, strings.ReplaceAll(s, "\"", "\"\"")...)
	return append(dst, '"')
}
