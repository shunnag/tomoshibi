// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
)

func TestParseIngest(t *testing.T) {
	wk := "a1b2c3d4e5f60718"
	type pt struct {
		d       map[int]float64
		loc     []float64 // lat, lng
		cmnt    string
		created core.CreatedInput
	}
	cases := []struct {
		name  string
		route RouteID
		body  string
		ok    bool
		key   *string
		pts   []pt
	}{
		{"single with coercion", RoutePostData, `{"writeKey":"a1b2c3d4e5f60718","d1":"23.5","d2":" 28","d3":23.5,"d4":null,"d5":"","d6":"abc","d7":true,"d8":[1]}`, true, &wk,
			[]pt{{d: map[int]float64{0: 23.5, 1: 28, 2: 23.5}}}},
		{"trailing CRLF and BOM", RoutePostData, "\xEF\xBB\xBF {\"writeKey\":\"a1b2c3d4e5f60718\",\"d1\":\"23.50\"}\r\n", true, &wk,
			[]pt{{d: map[int]float64{0: 23.5}}}},
		{"number grammar", RoutePostData, `{"d1":"0x10","d2":"1_000","d3":"inf","d4":"1e400","d5":"+5","d6":".5","d7":"5.","d8":1e400}`, true, nil,
			[]pt{{d: map[int]float64{4: 5, 5: 0.5, 6: 5}}}},
		{"location", RoutePostData, `{"lat":"35.6","lng":139.7,"d9":9,"D1":1}`, true, nil, []pt{{loc: []float64{35.6, 139.7}}}},
		{"location out of range", RoutePostData, `{"lat":91,"lng":139.7}`, true, nil, []pt{{}}},
		{"half a location", RoutePostData, `{"lat":35.6}`, true, nil, []pt{{}}},
		{"numeric comment", RoutePostData, `{"cmnt":12.50}`, true, nil, []pt{{cmnt: "12.5"}}},
		{"long comment", RoutePostData, `{"cmnt":"` + strings.Repeat("あ", 70) + `"}`, true, nil, []pt{{cmnt: strings.Repeat("あ", 64)}}},
		{"only the key", RoutePostData, `{"writeKey":"a1b2c3d4e5f60718"}`, true, &wk, []pt{{}}},
		{"numeric key", RoutePostData, `{"writeKey":1234,"d1":1}`, true, nil, []pt{{d: map[int]float64{0: 1}}}},
		{"created forms", RoutePostDataArray, `{"data":[{"created":null},{"created":""},{"created":5},{"created":"2026-11-30 12:00:00"},{"created":true},{"created":1764471600,"time":1},{"created":"1764471600","time":"1"},{"created":5,"time":2}]}`, true, nil,
			[]pt{{}, {}, {created: core.CreatedInput{Kind: core.CreatedNumber, Num: 5}}, {created: core.CreatedInput{Kind: core.CreatedString, Str: "2026-11-30 12:00:00"}},
				{created: core.CreatedInput{Kind: core.CreatedOther}}, {created: core.CreatedInput{Kind: core.CreatedNumber, Num: 1764471600, Seconds: true}},
				{created: core.CreatedInput{Kind: core.CreatedString, Str: "1764471600", Seconds: true}}, {created: core.CreatedInput{Kind: core.CreatedNumber, Num: 5}}}},
		{"array on /data", RoutePostData, `{"writeKey":"a1b2c3d4e5f60718","d1":9,"data":[{"d1":2},7,{"d1":3}]}`, true, &wk,
			[]pt{{d: map[int]float64{0: 2}}, {d: map[int]float64{0: 3}}}},
		{"object as data", RoutePostDataArray, `{"data":{"d1":1}}`, true, nil, []pt{{d: map[int]float64{0: 1}}}},
		{"empty array", RoutePostDataArray, `{"writeKey":"a1b2c3d4e5f60718","data":[]}`, true, &wk, nil},
		{"dataarray without data", RoutePostDataArray, `{"writeKey":"a1b2c3d4e5f60718","d2":2}`, true, &wk, []pt{{d: map[int]float64{1: 2}}}},
		{"dataarray with nothing", RoutePostDataArray, `{"writeKey":"a1b2c3d4e5f60718"}`, true, &wk, nil},
		{"form on /data", RoutePostData, "writeKey=a1b2c3d4e5f60718&d1=1.5&created=2026-11-30+12%3A00%3A00", true, &wk,
			[]pt{{d: map[int]float64{0: 1.5}, created: core.CreatedInput{Kind: core.CreatedString, Str: "2026-11-30 12:00:00"}}}},
		{"form raw brackets", RoutePostURLDataArray, "data[1][d1]=2.5&data[0][d1]=1.5&data[0][time]=1&data[0][created]=1764471600&writeKey=a1b2c3d4e5f60718", true, &wk,
			[]pt{{d: map[int]float64{0: 1.5}, created: core.CreatedInput{Kind: core.CreatedString, Str: "1764471600", Seconds: true}}, {d: map[int]float64{0: 2.5}}}},
		{"form encoded brackets", RoutePostURLDataArray, "writeKey=a1b2c3d4e5f60718&data%5B0%5D%5Bd1%5D=1.5&data%5B0%5D%5Bcmnt%5D=%E3%81%82", true, &wk,
			[]pt{{d: map[int]float64{0: 1.5}, cmnt: "あ"}}},
		{"form single point", RoutePostURLDataArray, "writeKey=a1b2c3d4e5f60718&d3=3", true, &wk, []pt{{d: map[int]float64{2: 3}}}},
		{"form invalid UTF-8 comment", RoutePostURLDataArray, "data[0][cmnt]=a%FFb", true, nil, []pt{{cmnt: "a\xEF\xBF\xBDb"}}},
		{"JSON on urldataarray", RoutePostURLDataArray, `{"writeKey":"a1b2c3d4e5f60718","data":[{"d1":1}]}`, true, &wk, []pt{{d: map[int]float64{0: 1}}}},
		{"truncated JSON", RoutePostData, `{"writeKey":"a1b2c3d4e5f60718","d1":`, false, nil, nil},
		{"array body", RoutePostData, `[1,2,3]`, false, nil, nil},
		{"string body", RoutePostData, `"x"`, false, nil, nil},
		{"empty body", RoutePostData, "  \r\n", false, nil, nil},
		{"garbage", RoutePostData, "{oops", false, nil, nil},
		{"trailing data", RoutePostData, `{"d1":1} {"d1":2}`, false, nil, nil},
		{"broken JSON with =", RoutePostData, `{"a=1"`, false, nil, nil},
		{"JSON string with =", RoutePostData, `"d1=5"`, false, nil, nil},
		{"JSON number", RoutePostDataArray, `5`, false, nil, nil},
		{"array on urldataarray", RoutePostURLDataArray, `[{"d1":1}]`, false, nil, nil},
		{"no form on urldataarray", RoutePostURLDataArray, "hello", false, nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body, status := parseIngest([]byte(c.body), c.route, 0)
			ok := status == 0
			got := struct {
				writeKey *string
				points   []core.InPoint
			}{body.writeKey, body.points()}
			if ok != c.ok {
				t.Fatalf("ok = %v, want %v", ok, c.ok)
			}
			if !ok {
				return
			}
			if (got.writeKey == nil) != (c.key == nil) || (got.writeKey != nil && *got.writeKey != *c.key) {
				t.Fatalf("writeKey = %v, want %v", got.writeKey, c.key)
			}
			if len(got.points) != len(c.pts) {
				t.Fatalf("%d points, want %d: %+v", len(got.points), len(c.pts), got.points)
			}
			for i, want := range c.pts {
				p := got.points[i]
				var has uint8
				for f, v := range want.d {
					has |= 1 << uint(f)
					if p.D[f] != v {
						t.Fatalf("point %d d%d = %v, want %v", i, f+1, p.D[f], v)
					}
				}
				if p.Has != has {
					t.Fatalf("point %d Has = %08b, want %08b", i, p.Has, has)
				}
				if (want.loc != nil) != p.HasLoc || (p.HasLoc && (p.Lat != want.loc[0] || p.Lng != want.loc[1])) {
					t.Fatalf("point %d loc = %v %v,%v; want %v", i, p.HasLoc, p.Lat, p.Lng, want.loc)
				}
				if p.Cmnt != want.cmnt {
					t.Fatalf("point %d cmnt = %q, want %q", i, p.Cmnt, want.cmnt)
				}
				if p.Created != want.created {
					t.Fatalf("point %d created = %+v, want %+v", i, p.Created, want.created)
				}
			}
		})
	}
}

func TestParsePut(t *testing.T) {
	tr, fa := true, false
	cases := []struct {
		body string
		ok   bool
		cmnt *string
		hide *bool
	}{
		{`{"writeKey":"k","created":"2026-11-30T02:00:00.000Z","cmnt":"door open"}`, true, strp("door open"), nil},
		{`{"writeKey":"k","created":"x","cmnt":""}`, true, strp(""), nil},
		{`{"writeKey":"k","created":"x","hide":true,"cmnt":7}`, true, strp("7"), &tr},
		{`{"writeKey":"k","created":"x","hide":"false"}`, true, nil, &fa},
		{`{"writeKey":"k","created":"x","hide":1}`, true, nil, &tr},
		{`{"writeKey":"k","created":"x","hide":0}`, true, nil, &fa},
		{`{"writeKey":"k","created":"x","hide":"maybe"}`, true, nil, nil},
		{"writeKey=k&created=2026-11-30T02%3A00%3A00.000Z&hide=1&cmnt=a+b", true, strp("a b"), &tr},
		{`{"writeKey":`, false, nil, nil},
		{`"cmnt=x"`, false, nil, nil},
		{"", false, nil, nil},
	}
	for i, c := range cases {
		got, ok := parsePut([]byte(c.body))
		if ok != c.ok {
			t.Fatalf("case %d: ok = %v", i, ok)
		}
		if !ok {
			continue
		}
		if got.writeKey == nil || *got.writeKey != "k" {
			t.Fatalf("case %d: writeKey = %v", i, got.writeKey)
		}
		if (got.cmnt == nil) != (c.cmnt == nil) || (got.cmnt != nil && *got.cmnt != *c.cmnt) {
			t.Fatalf("case %d: cmnt = %v", i, got.cmnt)
		}
		if (got.hide == nil) != (c.hide == nil) || (got.hide != nil && *got.hide != *c.hide) {
			t.Fatalf("case %d: hide = %v", i, got.hide)
		}
		if got.created.Kind != core.CreatedString {
			t.Fatalf("case %d: created = %+v", i, got.created)
		}
	}
}

func strp(s string) *string { return &s }

// fakeDevice records the last request and answers a fixed outcome.
type fakeDevice struct {
	outcome  core.Outcome
	err      error
	ingest   core.IngestRequest
	annotate core.AnnotateRequest
	read     core.ReadRequest
	props    core.PropsRequest
	list     core.ListRequest
	lookup   core.LookupRequest
	del      core.DeleteRequest
	rejected []string
}

func (f *fakeDevice) Ingest(_ context.Context, r core.IngestRequest) (core.IngestResult, error) {
	f.ingest = r
	return core.IngestResult{Outcome: f.outcome}, f.err
}
func (f *fakeDevice) Annotate(_ context.Context, r core.AnnotateRequest) (core.AnnotateResult, error) {
	f.annotate = r
	return core.AnnotateResult{Outcome: f.outcome}, f.err
}
func (f *fakeDevice) Read(_ context.Context, r core.ReadRequest) (core.ReadResult, error) {
	f.read = r
	return core.ReadResult{Outcome: f.outcome}, f.err
}
func (f *fakeDevice) ChannelProps(_ context.Context, r core.PropsRequest) (core.PropsResult, error) {
	f.props = r
	return core.PropsResult{Outcome: f.outcome}, f.err
}
func (f *fakeDevice) ListChannels(_ context.Context, r core.ListRequest) (core.ListResult, error) {
	f.list = r
	return core.ListResult{Outcome: f.outcome}, f.err
}
func (f *fakeDevice) LookupDevice(_ context.Context, r core.LookupRequest) (core.LookupResult, error) {
	f.lookup = r
	return core.LookupResult{Outcome: f.outcome}, f.err
}
func (f *fakeDevice) DeleteData(_ context.Context, r core.DeleteRequest) (core.DeleteResult, error) {
	f.del = r
	return core.DeleteResult{Outcome: f.outcome}, f.err
}
func (f *fakeDevice) NoteRejected(_ context.Context, ch int64, reason, source string) {
	f.rejected = append(f.rejected, reason)
}

var received = time.Date(2026, 11, 30, 3, 0, 5, 120_000_000, time.UTC)

func serve(h *Handlers, method, target, body string) Response {
	path, query, _ := strings.Cut(target, "?")
	return h.Serve(context.Background(), &Request{Method: method, Path: path, RawQuery: query, Body: []byte(body), Received: received, RemoteAddr: "192.0.2.1:5000"})
}

func TestOutcomeMapping(t *testing.T) {
	cases := []struct {
		outcome core.Outcome
		err     error
		capCode int
		status  int
		body    string
	}{
		{core.OK, nil, 429, 200, "OK"},
		{core.NotFound, nil, 429, 404, "Not Found"},
		{core.Forbidden, nil, 429, 403, "Forbidden"},
		{core.TooFast, nil, 429, 403, "Forbidden"},
		{core.DailyCap, nil, 429, 429, "Too Many Requests"},
		{core.DailyCap, nil, 413, 413, "Payload Too Large"},
		{core.InsufficientStorage, nil, 429, 507, "Insufficient Storage"},
		{core.OK, errors.New("disk on fire"), 429, 500, "Internal Server Error"},
	}
	for _, tc := range cases {
		for _, newline := range []bool{true, false} {
			c := tc
			// Error bodies end with LF when compat.trailing_newline is on
			// (SPEC T8, A1); "OK" never does.
			if newline && c.status != 200 {
				c.body += "\n"
			}
			outcomeMapping(t, c.outcome, c.err, c.capCode, c.status, c.body, newline)
		}
	}
}

// outcomeMapping checks the response of every class-K route for one
// outcome and switch position.
func outcomeMapping(t *testing.T, outcome core.Outcome, err error, capCode, status int, body string, newline bool) {
	t.Helper()
	dev := &fakeDevice{outcome: outcome, err: err}
	h := &Handlers{Device: dev, Config: func() Config { return Config{TrailingNewline: newline, DailyCapStatus: capCode} }}
	for _, req := range [][3]string{
		{"POST", "/api/v2/channels/70001/data", `{"writeKey":"k","d1":1}`},
		{"POST", "/api/v2/channels/70001/dataarray/", `{"writeKey":"k","data":[{"d1":1}]}`},
		{"POST", "/api/v2/channels/70001/urldataarray", "writeKey=k&data[0][d1]=1"},
	} {
		r := serve(h, req[0], req[1], req[2])
		if r.Status != status || string(r.Body) != body || r.ContentType != ContentTypeText {
			t.Fatalf("%v/%v newline=%v %s %s = %d %q", outcome, err, newline, req[0], req[1], r.Status, r.Body)
		}
	}
	if outcome == core.DailyCap {
		return // PUT and DELETE never hit the cap
	}
	for _, req := range [][3]string{
		{"PUT", "/api/v2/channels/70001/data", `{"writeKey":"k","created":"x","cmnt":"y"}`},
		{"DELETE", "/api/v2/channels/70001/data?userKey=u", ""},
	} {
		r := serve(h, req[0], req[1], req[2])
		if r.Status != status || string(r.Body) != body {
			t.Fatalf("%v newline=%v %s %s = %d %q", outcome, newline, req[0], req[1], r.Status, r.Body)
		}
	}
	if outcome != core.OK {
		for _, target := range []string{"/api/v2/channels/70001/data?n=1", "/api/v2/channels/70001", "/api/v2/channels/?userKey=u", "/api/v2/channels?userKey=u&devKey=d"} {
			r := serve(h, "GET", target, "")
			if r.Status != status || string(r.Body) != body {
				t.Fatalf("%v newline=%v GET %s = %d %q", outcome, newline, target, r.Status, r.Body)
			}
		}
	}
}

func TestRejectionsAndRouting(t *testing.T) {
	dev := &fakeDevice{}
	h := &Handlers{Device: dev}
	if r := serve(h, "POST", "/api/v2/channels/70001/data", "{oops"); r.Status != 400 || string(r.Body) != "Invalid JSON format\n" {
		t.Fatalf("bad JSON = %d %q", r.Status, r.Body)
	}
	if r := serve(h, "PUT", "/api/v2/channels/70001/data", ""); r.Status != 400 {
		t.Fatalf("empty PUT = %d", r.Status)
	}
	r := h.Serve(context.Background(), &Request{Method: "POST", Path: "/api/v2/channels/70001/dataarray", BodyTooLarge: true})
	if r.Status != 413 || string(r.Body) != "Payload Too Large\n" {
		t.Fatalf("too large = %d %q", r.Status, r.Body)
	}
	if strings.Join(dev.rejected, ",") != "bad_json,bad_json,too_large" {
		t.Fatalf("rejections = %v", dev.rejected)
	}
	if r := serve(h, "GET", "/api/v2/nothing/here", ""); r.Status != 404 || string(r.Body) != "Not Found\n" {
		t.Fatalf("unknown path = %d %q", r.Status, r.Body)
	}
	off := &Handlers{Device: dev, Config: func() Config { return Config{DailyCapStatus: 429} }}
	if r := serve(off, "GET", "/api/v2/nothing/here", ""); r.Status != 404 || string(r.Body) != "Not Found" {
		t.Fatalf("unknown path, trailing newline off = %d %q", r.Status, r.Body)
	}
	if r := serve(off, "POST", "/api/v2/channels/70001/data", "{oops"); r.Status != 400 || string(r.Body) != "Invalid JSON format" {
		t.Fatalf("bad JSON, trailing newline off = %d %q", r.Status, r.Body)
	}
	if r := serve(h, "PATCH", "/api/v2/channels/70001/data", ""); r.Status != 404 {
		t.Fatalf("unsupported method = %d", r.Status)
	}
	if r := serve(h, "OPTIONS", "/api/v2/anything", ""); r.Status != 204 || len(r.Body) != 0 {
		t.Fatalf("preflight = %+v", r)
	}
	if r := (&Handlers{}).Serve(context.Background(), &Request{Method: "GET", Path: "/api/v2/channels/70001/data"}); r.Status != 501 {
		t.Fatalf("no device = %d", r.Status)
	}
	// Ingest requests carry arrival and source.
	dev.outcome = core.OK
	serve(h, "POST", "/api/v2/channels/70001/data", `{"writeKey":"k","d1":"1"}`)
	if dev.ingest.Channel != 70001 || !dev.ingest.Received.Equal(received) || dev.ingest.Source != "192.0.2.1:5000" || dev.ingest.Decode == nil || len(dev.ingest.Decode()) != 1 {
		t.Fatalf("ingest request = %+v", dev.ingest)
	}
}

func TestQueryParameters(t *testing.T) {
	dev := &fakeDevice{outcome: core.Forbidden}
	h := &Handlers{Device: dev}
	serve(h, "GET", "/api/v2/channels/70001/data?readKey=ab%2Bc+d&userKey=u%3Ax&start=2026-11-30T00:00:00+09:00&end=2026-11-30%2023:59:59&date=2026-1-5&n=+5&skip=1&_=17", "")
	rd := dev.read
	if rd.Channel != 70001 || rd.Creds.ReadKey != (core.Param{Present: true, Raw: "ab%2Bc+d", Value: "ab+c+d"}) ||
		rd.Creds.UserKey != (core.Param{Present: true, Raw: "u%3Ax", Value: "u:x"}) {
		t.Fatalf("credentials = %+v", rd.Creds)
	}
	if rd.Start.Value != "2026-11-30T00:00:00 09:00" || rd.End.Value != "2026-11-30 23:59:59" || rd.Date.Value != "2026-1-5" {
		t.Fatalf("time parameters = %+v %+v %+v", rd.Start, rd.End, rd.Date)
	}
	if rd.N.Value != "+5" || rd.Skip.Value != "1" || !rd.Received.Equal(received) {
		t.Fatalf("n/skip = %+v %+v", rd.N, rd.Skip)
	}
	serve(h, "GET", "/api/v2/channels/70001/data?readKey=", "")
	if !dev.read.Creds.ReadKey.Present || dev.read.Creds.ReadKey.Raw != "" || dev.read.N.Present {
		t.Fatalf("empty readKey = %+v", dev.read)
	}
	serve(h, "GET", "/api/v2/channels/?userKey=u&devKey=ab+c%d&level=1", "")
	if dev.lookup.DevKey != (core.Param{Present: true, Raw: "ab+c%d", Value: "ab+c%d"}) || dev.lookup.UserKey.Raw != "u" {
		t.Fatalf("lookup = %+v", dev.lookup)
	}
	serve(h, "GET", "/api/v2/channels?userKey=u", "")
	if dev.list.UserKey.Raw != "u" {
		t.Fatalf("list = %+v", dev.list)
	}
	serve(h, "DELETE", "/api/v2/channels/70002/data?userKey=u", `{}`)
	if dev.del.Channel != 70002 || dev.del.UserKey.Raw != "u" {
		t.Fatalf("delete = %+v", dev.del)
	}
	serve(h, "GET", "/api/v2/channels/70003/?readKey=r", "")
	if dev.props.Channel != 70003 || dev.props.Creds.ReadKey.Raw != "r" {
		t.Fatalf("props = %+v", dev.props)
	}
	serve(h, "PUT", "/api/v2/channels/70001/data", `{"writeKey":"k","created":"2026-11-30T02:00:00.000Z","hide":"true"}`)
	if a := dev.annotate; a.Channel != 70001 || a.Hide == nil || !*a.Hide || a.Cmnt != nil || a.Created.Str != "2026-11-30T02:00:00.000Z" {
		t.Fatalf("annotate = %+v", a)
	}
}

// okDevice answers OK with fixed data so that the JSON encoders run.
type okDevice struct{ fakeDevice }

func (o *okDevice) Read(context.Context, core.ReadRequest) (core.ReadResult, error) {
	var p domain.Point
	p.Created = 1764471600000
	p.SetValue(0, 23.4)
	return core.ReadResult{Outcome: core.OK, Points: []domain.Point{p}}, nil
}

func (o *okDevice) LookupDevice(context.Context, core.LookupRequest) (core.LookupResult, error) {
	return core.LookupResult{Outcome: core.OK, View: domain.ChannelView{Channel: domain.Channel{ID: 70001, WriteKey: "a1b2c3d4e5f60718", Fields: domain.DefaultFields()}}}, nil
}

func TestJSONResponses(t *testing.T) {
	newline := true
	h := &Handlers{Device: &okDevice{}, Config: func() Config { return Config{TrailingNewline: newline, DailyCapStatus: 429} }}
	r := serve(h, "GET", "/api/v2/channels/70001/data?n=1", "")
	if r.Status != 200 || r.ContentType != ContentTypeJSON || string(r.Body) != "[{\"d1\":23.4,\"created\":\"2025-11-30T03:00:00.000Z\"}]\n" {
		t.Fatalf("read = %d %q", r.Status, r.Body)
	}
	r = serve(h, "GET", "/api/v2/channels/?userKey=u&devKey=d&level=1", "")
	if string(r.Body) != "{\"writeKey\":\"a1b2c3d4e5f60718\",\"ch\":\"70001\"}\n" {
		t.Fatalf("level=1 = %q", r.Body)
	}
	r = serve(h, "GET", "/api/v2/channels/?userKey=u&devKey=d&level=2", "")
	if !strings.HasPrefix(string(r.Body), "{\"ch\":\"70001\",") {
		t.Fatalf("full getchannel = %q", r.Body)
	}
	newline = false
	r = serve(h, "GET", "/api/v2/channels/70001/data", "")
	if strings.HasSuffix(string(r.Body), "\n") {
		t.Fatalf("trailing newline off = %q", r.Body)
	}
}
