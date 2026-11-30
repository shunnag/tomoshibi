// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/shunnag/tomoshibi/internal/core"
)

// parseSeeds are bodies whose parse must agree with the oracle: the cases
// of TestParseIngest plus the corners of a hand-written scanner
// (duplicates, escapes, invalid UTF-8, nesting, number forms).
var parseSeeds = []string{
	`{"writeKey":"a1b2c3d4e5f60718","d1":"23.5","d2":" 28","d3":23.5,"d4":null,"d5":"","d6":"abc","d7":true,"d8":[1]}`,
	"\xEF\xBB\xBF {\"writeKey\":\"a1b2c3d4e5f60718\",\"d1\":\"23.50\"}\r\n",
	`{"d1":"0x10","d2":"1_000","d3":"inf","d4":"1e400","d5":"+5","d6":".5","d7":"5.","d8":1e400}`,
	`{"lat":"35.6","lng":139.7,"d9":9,"D1":1}`,
	`{"cmnt":12.50}`, `{"cmnt":1e400}`, `{"cmnt":-0}`, `{"cmnt":true}`, `{"cmnt":null}`,
	`{"writeKey":1234,"d1":1}`,
	`{"writeKey":"k","writeKey":5,"d1":1}`,
	`{"writeKey":5,"writeKey":"k"}`,
	`{"writ\u0065Key":"k\u00e9","d\u0031":2,"c\u006dnt":"x\ud83d\ude00y"}`,
	`{"data":[{"created":null},{"created":""},{"created":5},{"created":"2026-11-30 12:00:00"},{"created":true},{"created":1764471600,"time":1},{"created":"1764471600","time":"1"},{"created":5,"time":2}]}`,
	`{"created":1e400,"time":1.0}`, `{"created":{},"time":"1"}`, `{"created":[],"time":true}`, `{"created":"","time":"1"}`,
	`{"writeKey":"a1b2c3d4e5f60718","d1":9,"data":[{"d1":2},7,{"d1":3}]}`,
	`{"data":[1,{"d1":1},"x",{"d2":2},[{}],null,{"data":[{"d3":3}]}]}`,
	`{"data":{"d1":1},"data":[{"d1":2}]}`,
	`{"data":[{"d1":1}],"data":5,"d1":3}`,
	`{"data":[{"d1":1}],"data":null}`,
	`{"data":{"d1":1}}`, `{"data":[]}`, `{}`, `{"time":1}`, `{"cmnt":"x"}`,
	"{\"cmnt\":\"a\xffb\",\"writeKey\":\"\xfe\",\"d1\":\"\xff1\"}",
	`{"cmnt":"a\"b\\c\/d\n\t\u0000"}`,
	`{"d1":-0,"d2":1E2,"d3":1e-400,"d4":12345678901234567890,"d5":0.1e1,"d6":-1.5E-3}`,
	`{"lat":"35","lng":"139","cmnt":12.50}`, `{"lat":-90,"lng":180.0}`, `{"lat":90.0001,"lng":0}`,
	`{"data":[{"d1":{"x":[1,2,{"y":"]}\"{["}]}}]}`,
	" \t{ \"d1\" : 1 , \"data\" : [ { } , { \"d1\" : \"2\" } ] } \n",
	`{"data":[{"d1":1,"d1":"2","d1":null}]}`,
	"{\"data\":[" + strings.Repeat(`{"d1":1},`, 50) + `{}]}`,
	"writeKey=a1b2c3d4e5f60718&d1=1.5&created=2026-11-30+12%3A00%3A00",
	"data[1][d1]=2.5&data[0][d1]=1.5&data[0][time]=1&data[0][created]=1764471600&writeKey=a1b2c3d4e5f60718",
	"writeKey=a1b2c3d4e5f60718&data%5B0%5D%5Bd1%5D=1.5&data%5B0%5D%5Bcmnt%5D=%E3%81%82",
	"writeKey=a1b2c3d4e5f60718&d3=3", "data[0][cmnt]=a%FFb", "writeKey=k&writeKey=j&d1=1",
	"data[0][d1]=1&data[a]=2&data[][d2]=3&data[x][y]=1&data[00][d3]=4&data[][]=5&data=6",
	"data[a]=1&data[b][c]=2", "data[0]=5&writeKey=k", "database=1&data=2&d1=3",
	`{"writeKey":"a1b2c3d4e5f60718","data":[{"d1":1}]}`,
	`{"writeKey":"a1b2c3d4e5f60718","d1":`, "[1,2,3]", `"x"`, "  \r\n", "{oops", `{"d1":1} {"d1":2}`,
	`{"a=1"`, `"d1=5"`, "5", `[{"d1":1}]`, "hello", "a=1", "=", "&&",
}

var parseRoutes = []RouteID{RoutePostData, RoutePostDataArray, RoutePostURLDataArray}

func sameKey(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func samePoints(a, b []core.InPoint) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		for f := range x.D {
			if math.Float64bits(x.D[f]) != math.Float64bits(y.D[f]) {
				return false
			}
		}
		x.D, y.D = [8]float64{}, [8]float64{}
		if !reflect.DeepEqual(x, y) {
			return false
		}
	}
	return true
}

// checkIngestAgainstOracle compares the two-step parse with the oracle and
// checks the point limit at the exact count.
func checkIngestAgainstOracle(t *testing.T, body []byte, route RouteID) {
	t.Helper()
	want, wantOK := oracleParseIngest(body, route)
	got, status := parseIngest(body, route, 0)
	if (status == 0) != wantOK {
		t.Fatalf("route %d %q: status %d, oracle ok %v", route, body, status, wantOK)
	}
	if !wantOK {
		return
	}
	if !sameKey(got.writeKey, want.writeKey) {
		t.Fatalf("route %d %q: writeKey %v, oracle %v", route, body, got.writeKey, want.writeKey)
	}
	if got.count != len(want.points) {
		t.Fatalf("route %d %q: count %d, oracle %d points", route, body, got.count, len(want.points))
	}
	if pts := got.points(); !samePoints(pts, want.points) {
		t.Fatalf("route %d %q:\n got %+v\nwant %+v", route, body, pts, want.points)
	}
	if n := len(want.points); n > 0 {
		if _, st := parseIngest(body, route, n); st != 0 {
			t.Fatalf("route %d %q: limit %d = status %d", route, body, n, st)
		}
		if n > 1 {
			if _, st := parseIngest(body, route, n-1); st != 413 {
				t.Fatalf("route %d %q: limit %d = status %d, want 413", route, body, n-1, st)
			}
		}
	}
}

func checkPutAgainstOracle(t *testing.T, body []byte) {
	t.Helper()
	want, wantOK := oracleParsePut(body)
	got, ok := parsePut(body)
	if ok != wantOK {
		t.Fatalf("PUT %q: ok %v, oracle %v", body, ok, wantOK)
	}
	if !ok {
		return
	}
	samePtr := func(a, b *bool) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	if !sameKey(got.writeKey, want.writeKey) || !sameKey(got.cmnt, want.cmnt) || !samePtr(got.hide, want.hide) || got.created != want.created {
		t.Fatalf("PUT %q:\n got %+v\nwant %+v", body, got, want)
	}
}

var putSeeds = []string{
	`{"writeKey":"k","created":"2026-11-30T00:00:00Z","cmnt":"x","hide":true}`,
	`{"hide":"1"}`, `{"hide":" true "}`, `{"hide":0}`, `{"hide":1.0}`, `{"hide":2}`, `{"hide":null}`, `{"hide":false}`,
	`{"hide":[true]}`, `{"cmnt":12.50,"created":5,"time":1}`, `{"writeKey":"k","writeKey":null}`, `{"h\u0069de":"false"}`,
	"writeKey=k&created=1&hide=1&cmnt=a&hide=x", "writeKey=k&hide=true&cmnt=" + strings.Repeat("%E3%81%82", 70),
	"data[0][hide]=1&hide=0", "[1]", "x", "", "{", "a=1&time=1&created=2026-11-30+00%3A00%3A00",
}

func TestParseMatchesOracle(t *testing.T) {
	for _, s := range parseSeeds {
		for _, route := range parseRoutes {
			checkIngestAgainstOracle(t, []byte(s), route)
		}
		checkPutAgainstOracle(t, []byte(s))
	}
	for _, s := range putSeeds {
		checkPutAgainstOracle(t, []byte(s))
	}
}

// FuzzParseIngest: go test ./internal/compat -run '^$' -fuzz FuzzParseIngest
func FuzzParseIngest(f *testing.F) {
	for _, s := range parseSeeds {
		for r := range parseRoutes {
			f.Add([]byte(s), uint8(r))
		}
	}
	f.Fuzz(func(t *testing.T, body []byte, route uint8) {
		checkIngestAgainstOracle(t, body, parseRoutes[int(route)%len(parseRoutes)])
	})
}

// FuzzParsePut: go test ./internal/compat -run '^$' -fuzz FuzzParsePut
func FuzzParsePut(f *testing.F) {
	for _, s := range append(append([]string{}, putSeeds...), parseSeeds...) {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		checkPutAgainstOracle(t, body)
	})
}

// TestPointLimit: ingest.max_points_per_request answers 413 before any
// point is built, for JSON and form bodies; non-object elements and
// scalar form members do not count.
func TestPointLimit(t *testing.T) {
	big := "{\"data\":[" + strings.Repeat("{},", 3000) + "{}]}" // 3001 points
	if _, st := parseIngest([]byte(big), RoutePostDataArray, 3000); st != 413 {
		t.Fatalf("3001 JSON points under a limit of 3000: %d", st)
	}
	if b, st := parseIngest([]byte(big), RoutePostDataArray, 3001); st != 0 || b.count != 3001 {
		t.Fatalf("3001 JSON points under a limit of 3001: %d, count %d", st, b.count)
	}
	scalars := "{\"data\":[" + strings.Repeat("1,", 5000) + "{}]}"
	if b, st := parseIngest([]byte(scalars), RoutePostDataArray, 10); st != 0 || b.count != 1 {
		t.Fatalf("scalar elements counted: %d, count %d", st, b.count)
	}
	var form strings.Builder
	for i := range 3001 {
		form.WriteString("data[" + strings.Repeat("0", i%3) + itoa(i) + "][d1]=1&")
	}
	form.WriteString("data[][d2]=2&data[5][d3]=3")
	if _, st := parseIngest([]byte(form.String()), RoutePostURLDataArray, 3001); st != 413 {
		t.Fatalf("3002 form points under a limit of 3001: %d", st)
	}
	if b, st := parseIngest([]byte(form.String()), RoutePostURLDataArray, 3002); st != 0 || b.count != 3002 || len(b.points()) != 3002 {
		t.Fatalf("3002 form points under a limit of 3002: %d, count %d", st, b.count)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}

// TestParseAllocations: a 2 MiB bulk body of empty objects is checked
// with a bounded number of allocations (no per-point map or slice).
func TestParseAllocations(t *testing.T) {
	body := []byte("{\"writeKey\":\"a1b2c3d4e5f60718\",\"data\":[" + strings.Repeat("{},", 699_000) + "{}]}")
	allocs := testing.AllocsPerRun(3, func() {
		if _, st := parseIngest(body, RoutePostDataArray, 1_000_000); st != 0 {
			t.Fatal(st)
		}
	})
	if allocs > 20 {
		t.Fatalf("%v allocations for %d points", allocs, 699_001)
	}
}
