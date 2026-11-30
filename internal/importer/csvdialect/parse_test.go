// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package csvdialect_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/importer/csvdialect"
	"github.com/shunnag/tomoshibi/internal/store"
)

func TestParse(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	for _, tc := range []struct {
		name, input, dialect string
		zone                 *time.Location
		fields               []string
		rows                 []csvdialect.Row
	}{
		{
			name: "2016 with quoted Japanese header and BOM",
			input: "\ufeff\"時刻\",温度,,d1\r\n" +
				"1970/01/01 09:00:00,0,,-2.5\r\n" +
				"1970/01/01 09:00:00.012,1e2,,\r\n",
			dialect: "ambient-2016", zone: jst, fields: []string{"温度", "", "d1"},
			rows: []csvdialect.Row{
				{D: [8]float64{0, 0, -2.5}, Has: 5},
				{Created: 12, D: [8]float64{100}, Has: 1},
			},
		},
		{
			name: "location with absent pair and epoch milliseconds",
			input: "created,d1,d2,lat,lng\n" +
				"1969-12-31T23:59:59.999Z,,,0,-120.75\n" +
				"-1000,,0,,\n1234,1,2,,",
			dialect: "ambient-2017", zone: jst, fields: []string{"d1", "d2"},
			rows: []csvdialect.Row{
				{Created: -1, HasLoc: true, Lng: -120.75},
				{Created: -1000, Has: 2},
				{Created: 1234, D: [8]float64{1, 2}, Has: 3},
			},
		},
		{
			name: "ragged comments with literal commas and quotes",
			input: "created,\"sensor, A\",cmnt\n" +
				"1970-01-01 09:00:00.005,3\n\n" +
				"1970-01-01 09:00:00,0, raw,\"quoted\",say \"yes\",\n" +
				"1970-01-01T00:00:00Z,7,last,two\n",
			dialect: "ambient-2024", zone: jst, fields: []string{"sensor, A"},
			rows: []csvdialect.Row{
				{Created: 5, D: [8]float64{3}, Has: 1},
				{Has: 1, Cmnt: " raw,\"quoted\",say \"yes\","},
				{D: [8]float64{7}, Has: 1, Cmnt: "last,two"},
			},
		},
		{
			name: "strict quoting and multiline cells",
			input: "created,\"a\r\nb\",cmnt\r\n" +
				"\"1970-01-01 00:00:00.123\",\"8\",\"first, \"\"yes\"\"\r\nsecond,last \"\"word\"\"\"\r\n" +
				"0,9,",
			dialect: "ambient-2024", fields: []string{"a\nb"},
			rows: []csvdialect.Row{
				{Created: 123, D: [8]float64{8}, Has: 1, Cmnt: "first, \"yes\"\nsecond,last \"word\""},
				{D: [8]float64{9}, Has: 1},
			},
		},
		{
			name: "reserved words inside the field list",
			input: "created,lat,lng,cmnt,temp,hide,d8,x,hide,cmnt\n" +
				"0,,,,,,,,16,",
			dialect: "ambient-2024", fields: []string{"lat", "lng", "cmnt", "temp", "hide", "d8", "x", "hide"},
			rows: []csvdialect.Row{{D: [8]float64{7: 16}, Has: 128}},
		},
		{
			name: "comment only", input: "created,cmnt\n0,hello\n1",
			dialect: "ambient-2024", rows: []csvdialect.Row{{Cmnt: "hello"}, {Created: 1}},
		},
		{name: "header only", input: "created,d1", dialect: "ambient-2017", fields: []string{"d1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := csvdialect.Parse(iotest.OneByteReader(strings.NewReader(tc.input)), csvdialect.Options{Zone: tc.zone})
			if err != nil {
				t.Fatal(err)
			}
			if got.Dialect != tc.dialect || !slices.Equal(got.Fields, tc.fields) ||
				!slices.Equal(got.Rows, tc.rows) || len(got.Errors) != 0 {
				t.Fatalf("got %+v, want dialect %q, fields %q, rows %+v", got, tc.dialect, tc.fields, tc.rows)
			}
		})
	}
}

func TestRowErrors(t *testing.T) {
	for _, tc := range []struct {
		name, bad, msg string
	}{
		{"missing timestamp", ",1,,,text", "created"},
		{"invalid date", "2023-02-29 12:00:00,1,,,", "created"},
		{"timestamp overflow", "253402300800000,1,,,", "created"},
		{"bad number", "0,no,,,", "d1"},
		{"nonfinite number", "0,NaN,,,", "d1"},
		{"number overflow", "0,1e999,,,", "d1"},
		{"partial location", "0,0,,1,", "lat and lng"},
		{"nonfinite coordinate", "0,0,0,Inf,", "lat and lng"},
		{"short record", "0,1", "columns"},
		{"bad CSV", "0,1\"oops,,,", "quote"},
		{"invalid UTF-8", "0,1,,,\xff", "UTF-8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := "created,d1,lat,lng,cmnt\n1,1,,,\"ok\ntext\"\n\n" + tc.bad + "\n2,0,,,"
			got, err := csvdialect.Parse(strings.NewReader(input), csvdialect.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Errors) != 1 || got.Errors[0].Line != 5 || !strings.Contains(got.Errors[0].Msg, tc.msg) {
				t.Fatalf("row errors = %+v", got.Errors)
			}
			if len(got.Rows) != 2 || got.Rows[0].Cmnt != "ok\ntext" || got.Rows[1].Created != 2 {
				t.Fatalf("rows = %+v", got.Rows)
			}
		})
	}
}

func TestInvalidHeader(t *testing.T) {
	for _, input := range []string{"", "\ufeff", "\n\r\n", "d1,created", "\"created", "created,\xff", "created,a,b,c,d,e,f,g,h,i,lat,lng,cmnt"} {
		if _, err := csvdialect.Parse(strings.NewReader(input), csvdialect.Options{}); err == nil {
			t.Errorf("accepted header %q", input)
		}
	}
}

func TestMaxRows(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		exceeds    bool
	}{
		{"exactly at limit", "1\n2", false},
		{"invalid at limit", "\n1\nbad\n\n", false},
		{"over limit", "1\n2\n3", true},
		{"all invalid", "bad\nbad\nbad", true},
		{"bad CSV counts", "x\"\n1\n2", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := csvdialect.Parse(strings.NewReader("created\n"+tc.data), csvdialect.Options{MaxRows: 2})
			if tc.exceeds {
				if got != nil || err == nil || !strings.Contains(err.Error(), "MaxRows") {
					t.Fatalf("got %+v, error %v", got, err)
				}
			} else if err != nil || len(got.Rows)+len(got.Errors) != 2 {
				t.Fatalf("got %+v, error %v", got, err)
			}
		})
	}
}

func TestReaderError(t *testing.T) {
	failure := errors.New("read interrupted")
	for _, prefix := range []string{"", "cr", "created\n", "created,d1\n1,1\n2,"} {
		r := io.MultiReader(strings.NewReader(prefix), iotest.ErrReader(failure))
		if got, err := csvdialect.Parse(r, csvdialect.Options{}); got != nil || !errors.Is(err, failure) {
			t.Errorf("after %q got %+v, error %v", prefix, got, err)
		}
	}
}

// exportPoints supplies the ordered point scan used by core.WriteCSV.
type exportPoints struct {
	store.Points
	points []domain.Point
}

func (s exportPoints) Scan(_ context.Context, _ store.ScanQuery, visit func(domain.Point) error) error {
	for _, p := range s.points {
		if err := visit(p); err != nil {
			return err
		}
	}
	return nil
}

func TestTomoshibiRoundTrip(t *testing.T) {
	zone := time.FixedZone("JST", 9*60*60)
	channel := domain.Channel{Fields: domain.DefaultFields()}
	channel.Fields[0].Name = "気温, °C"
	points := exportPoints{points: []domain.Point{
		{Created: -1, Has: 128, D: [8]float64{7: -3.5}},
		{Created: 1234, Has: 1, HasLoc: true, Lat: 35, Lng: 139, Cmnt: "line 1,\nline \"2\"", Hide: domain.HideTrue},
	}}
	for _, tc := range []struct {
		name, dialect string
		opts          core.CSVOptions
	}{
		{"UTC", "ambient-2024", core.CSVOptions{UTC: true}},
		{"local with hide", "tomoshibi", core.CSVOptions{Location: zone, HideColumn: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := core.WriteCSV(t.Context(), points, channel, store.ScanQuery{}, tc.opts, &buf); err != nil {
				t.Fatal(err)
			}
			got, err := csvdialect.Parse(&buf, csvdialect.Options{Zone: zone})
			if err != nil {
				t.Fatal(err)
			}
			fields := []string{"気温, °C", "d2", "d3", "d4", "d5", "d6", "d7", "d8"}
			if got.Dialect != tc.dialect || !slices.Equal(got.Fields, fields) || len(got.Errors) != 0 || len(got.Rows) != len(points.points) {
				t.Fatalf("result = %+v", got)
			}
			for i, p := range points.points {
				want := csvdialect.Row{Created: p.Created, D: p.D, Has: p.Has, HasLoc: p.HasLoc, Lat: p.Lat, Lng: p.Lng, Cmnt: p.Cmnt}
				if got.Rows[i] != want {
					t.Errorf("row %d = %+v, want %+v", i, got.Rows[i], want)
				}
			}
		})
	}
}
