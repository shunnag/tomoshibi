// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	apispec "github.com/shunnag/tomoshibi/api"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// implemented lists every /api/t1 operation the server implements with the
// statuses the contract test must have seen (and validated against
// api/openapi.yaml) at least once.
var implemented = map[string][]int{
	"getMeta":        {200},
	"postSetup":      {201, 400, 403, 409, 415},
	"createSession":  {200, 400, 401, 403, 429},
	"getSession":     {200, 401},
	"deleteSession":  {204, 401},
	"getMe":          {200, 401},
	"listChannels":   {200, 401},
	"createChannel":  {201, 400, 401, 403, 409, 413},
	"getChannel":     {200, 401, 404},
	"patchChannel":   {200, 400, 401, 404, 415},
	"getChannelKeys": {200, 401, 404},
	"exportCsv":      {200, 400, 401, 404},
	"getBoard":       {200, 404},
	"listCharts":     {200, 404},
	"getChartData":   {200, 400, 404},
	// --- charts ---
	"getSeries":  {200, 400, 401, 404},
	"patchPoint": {200, 400, 401, 403, 404},
	// --- end charts ---
}

// --- boards ---
func init() {
	for op, statuses := range boardsOperations { // contract_boards_test.go
		implemented[op] = statuses
	}
}

// --- end boards ---

// contract validates every request and response of /api/t1 against the
// OpenAPI document and records which operation answered which status.
type contract struct {
	t      *testing.T
	router routers.Router
	base   http.RoundTripper
	mu     sync.Mutex
	seen   map[string]map[int]bool
}

// invalidHeader marks a request that deliberately breaks the contract (to
// test the server's answer): its request is not validated, its response is.
const invalidHeader = "X-Test-Invalid"

func (c *contract) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.HasPrefix(req.URL.Path, "/api/t1/") {
		return c.base.RoundTrip(req)
	}
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
		_ = req.Body.Close()
	}
	reset := func(r *http.Request) {
		if len(body) == 0 {
			r.Body = http.NoBody
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	reset(req)
	route, params, err := c.router.FindRoute(req)
	if err != nil {
		c.t.Errorf("%s %s: not in api/openapi.yaml: %v", req.Method, req.URL.Path, err)
		return c.base.RoundTrip(req)
	}
	opts := &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}
	in := &openapi3filter.RequestValidationInput{Request: req.Clone(req.Context()), PathParams: params, Route: route, Options: opts}
	reset(in.Request)
	invalid := req.Header.Get(invalidHeader) != ""
	req.Header.Del(invalidHeader)
	if !invalid {
		if err := openapi3filter.ValidateRequest(req.Context(), in); err != nil {
			c.t.Errorf("%s %s: request breaks the contract: %v", req.Method, req.URL, err)
		}
	}
	reset(req)
	resp, err := c.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	rb, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(rb))
	out := &openapi3filter.ResponseValidationInput{RequestValidationInput: in, Status: resp.StatusCode, Header: resp.Header,
		Options: &openapi3filter.Options{IncludeResponseStatus: true}}
	out.SetBodyBytes(rb)
	if err := openapi3filter.ValidateResponse(req.Context(), out); err != nil {
		c.t.Errorf("%s %s: response %d breaks the contract: %v\n%s", req.Method, req.URL, resp.StatusCode, err, rb)
	}
	c.mu.Lock()
	id := route.Operation.OperationID
	if c.seen[id] == nil {
		c.seen[id] = map[int]bool{}
	}
	c.seen[id][resp.StatusCode] = true
	c.mu.Unlock()
	return resp, nil
}

// client is a browser-like client with its own cookie jar.
type client struct {
	t    *testing.T
	base string
	hc   *http.Client
}

type reply struct {
	status int
	header http.Header
	body   []byte
}

func (r reply) json(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

func (r reply) code(t *testing.T) string {
	t.Helper()
	var p struct{ Code string }
	r.json(t, &p)
	return p.Code
}

// do sends a request; state-changing requests carry the CSRF header and a
// same-origin Origin unless hdr overrides them ("" removes a header).
func (c *client) do(method, path string, body any, hdr map[string]string) reply {
	c.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	if method != "GET" {
		req.Header.Set("X-Tomoshibi-Request", "1")
		req.Header.Set("Origin", c.base)
		if rd != nil {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return reply{status: resp.StatusCode, header: resp.Header, body: b}
}

func (c *client) expect(method, path string, body any, hdr map[string]string, status int) reply {
	c.t.Helper()
	r := c.do(method, path, body, hdr)
	if r.status != status {
		c.t.Fatalf("%s %s = %d, want %d: %s", method, path, r.status, status, r.body)
	}
	return r
}

var invalid = map[string]string{invalidHeader: "1"}

func TestContract(t *testing.T) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	clock := core.NewFakeClock(time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC))
	a, err := New(t.Context(), Options{DataDir: t.TempDir(), Clock: clock, Logger: quiet, Version: "test",
		PasswordParams: auth.Params{MemoryKiB: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)

	doc, err := openapi3.NewLoader().LoadFromData(apispec.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	doc.Servers = openapi3.Servers{{URL: srv.URL + "/api/t1"}}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	ct := &contract{t: t, router: router, base: http.DefaultTransport, seen: map[string]map[int]bool{}}
	newClient := func() *client {
		jar, _ := cookiejar.New(nil)
		return &client{t: t, base: srv.URL, hc: &http.Client{Transport: ct, Jar: jar}}
	}
	ctx := context.Background()
	owner := newClient()

	// First run: setup is needed, nobody is logged in.
	var meta struct {
		SetupNeeded bool `json:"setupNeeded"`
		Version     string
	}
	owner.expect("GET", "/api/t1/meta", nil, nil, 200).json(t, &meta)
	if !meta.SetupNeeded || meta.Version != "test" {
		t.Fatalf("meta %+v", meta)
	}
	owner.expect("GET", "/api/t1/session", nil, nil, 401)
	owner.expect("GET", "/api/t1/me", nil, nil, 401)
	owner.expect("DELETE", "/api/t1/session", nil, nil, 401)
	code, needed, err := a.SetupCode(ctx)
	if err != nil || !needed || code == "" {
		t.Fatalf("setup code %q %v %v", code, needed, err)
	}
	if again, _, _ := a.SetupCode(ctx); again != code {
		t.Fatal("the setup code changed")
	}
	setup := map[string]any{"code": code, "email": "owner@example.invalid", "password": "correct horse battery",
		"name": "Owner", "timezone": "Asia/Tokyo", "mapTiles": "none"}
	if r := owner.expect("POST", "/api/t1/setup", setup, map[string]string{"X-Tomoshibi-Request": ""}, 403); r.code(t) != "forbidden" {
		t.Fatalf("setup without the CSRF header: %s", r.body)
	}
	owner.expect("POST", "/api/t1/setup", "code=x", map[string]string{"Content-Type": "application/x-www-form-urlencoded", invalidHeader: "1"}, 415)
	wrong := map[string]any{"code": "0000-0000-0000-0000-0000", "email": "owner@example.invalid", "password": "correct horse battery"}
	if r := owner.expect("POST", "/api/t1/setup", wrong, nil, 403); r.code(t) != "invalid_setup_code" {
		t.Fatalf("wrong code: %s", r.body)
	}
	weak := map[string]any{"code": code, "email": "owner@example.invalid", "password": "password1"}
	if r := owner.expect("POST", "/api/t1/setup", weak, nil, 400); !strings.Contains(string(r.body), "too_common") {
		t.Fatalf("weak password: %s", r.body)
	}
	owner.expect("POST", "/api/t1/setup", map[string]any{"code": code, "email": "owner@example.invalid", "password": "x", "extra": 1}, invalid, 400)
	var me struct {
		ID    int64
		Role  string
		Email string
	}
	owner.expect("POST", "/api/t1/setup", setup, nil, 201).json(t, &me)
	if me.Role != "admin" || me.Email != "owner@example.invalid" {
		t.Fatalf("setup = %+v", me)
	}
	if r := owner.expect("POST", "/api/t1/setup", setup, nil, 409); r.code(t) != "setup_done" {
		t.Fatalf("second setup: %s", r.body)
	}
	owner.expect("GET", "/api/t1/meta", nil, nil, 200).json(t, &meta)
	if meta.SetupNeeded {
		t.Fatal("setup still needed")
	}
	if _, needed, _ := a.SetupCode(ctx); needed {
		t.Fatal("setup code still offered")
	}
	if tz := a.Settings().String("instance.timezone"); tz != "Asia/Tokyo" {
		t.Fatalf("timezone setting %q", tz)
	}
	var sess struct {
		Kind string
		User struct{ ID int64 }
	}
	owner.expect("GET", "/api/t1/session", nil, nil, 200).json(t, &sess)
	if sess.Kind != "full" || sess.User.ID != me.ID {
		t.Fatalf("session %+v", sess)
	}
	owner.expect("GET", "/api/t1/me", nil, nil, 200)

	// Logout and login again.
	owner.expect("DELETE", "/api/t1/session", nil, nil, 204)
	owner.expect("GET", "/api/t1/me", nil, nil, 401)
	login := map[string]any{"email": "owner@example.invalid", "password": "correct horse battery"}
	if r := owner.expect("POST", "/api/t1/session", map[string]any{"email": "owner@example.invalid", "password": "nope"}, nil, 401); r.code(t) != "invalid_credentials" {
		t.Fatalf("wrong password: %s", r.body)
	}
	owner.expect("POST", "/api/t1/session", map[string]any{"email": "owner@example.invalid"}, invalid, 400)
	owner.expect("POST", "/api/t1/session", login, map[string]string{"Origin": "http://evil.example.invalid"}, 403)
	owner.expect("POST", "/api/t1/session", login, nil, 200)
	owner.expect("GET", "/api/t1/me", nil, nil, 200)

	// Channels.
	anon := newClient()
	anon.expect("GET", "/api/t1/channels", nil, nil, 401)
	anon.expect("POST", "/api/t1/channels", nil, nil, 401)
	var list []map[string]any
	owner.expect("GET", "/api/t1/channels", nil, nil, 200).json(t, &list)
	if len(list) != 0 {
		t.Fatalf("channels %v", list)
	}
	type channelJSON struct {
		ID           int64
		Name         string
		DefaultBoard int64
		Fields       []domain.Field
		KeysMasked   struct{ ReadKey, WriteKey string }
		Charts       int64
		LastPost     *string
	}
	var ch channelJSON
	r := owner.expect("POST", "/api/t1/channels", nil, nil, 201)
	r.json(t, &ch)
	if ch.ID < 1_000_000 || ch.DefaultBoard == 0 || len(ch.Fields) != 8 || !strings.HasPrefix(ch.KeysMasked.WriteKey, "************") ||
		r.header.Get("Location") != fmt.Sprintf("/api/t1/channels/%d", ch.ID) || ch.LastPost != nil {
		t.Fatalf("created %+v %v", ch, r.header)
	}
	fields := make([]map[string]string, 8)
	for i := range fields {
		fields[i] = map[string]string{"name": "", "color": fmt.Sprint(i + 1)}
	}
	fields[0]["name"], fields[1]["name"] = "temperature", "humidity"
	var second channelJSON
	owner.expect("POST", "/api/t1/channels", map[string]any{"name": "second", "fields": fields}, nil, 201).json(t, &second)
	if second.Name != "second" || second.Fields[0].Name != "temperature" {
		t.Fatalf("created with settings %+v", second)
	}
	owner.expect("POST", "/api/t1/channels", map[string]any{"name": strings.Repeat("x", 81)}, invalid, 400)
	owner.expect("POST", "/api/t1/channels", map[string]any{"description": strings.Repeat("x", 70000)}, invalid, 413)
	owner.expect("GET", fmt.Sprintf("/api/t1/channels/%d", ch.ID), nil, nil, 200)
	owner.expect("GET", "/api/t1/channels/999", nil, nil, 404)
	anon.expect("GET", fmt.Sprintf("/api/t1/channels/%d", ch.ID), nil, nil, 401)
	patch := map[string]any{"name": "Greenhouse", "description": "east side", "fields": fields}
	owner.expect("PATCH", fmt.Sprintf("/api/t1/channels/%d", ch.ID), patch, nil, 200).json(t, &ch)
	if ch.Name != "Greenhouse" || ch.Fields[1].Name != "humidity" {
		t.Fatalf("patched %+v", ch)
	}
	bad := map[string]any{"fields": []map[string]string{{"name": "x", "color": "13"}}}
	owner.expect("PATCH", fmt.Sprintf("/api/t1/channels/%d", ch.ID), bad, invalid, 400)
	owner.expect("PATCH", fmt.Sprintf("/api/t1/channels/%d", ch.ID), "name=x", map[string]string{"Content-Type": "text/plain", invalidHeader: "1"}, 415)
	owner.expect("PATCH", "/api/t1/channels/999", patch, nil, 404)
	anon.expect("PATCH", fmt.Sprintf("/api/t1/channels/%d", ch.ID), patch, nil, 401)
	var keys struct{ ReadKey, WriteKey string }
	owner.expect("GET", fmt.Sprintf("/api/t1/channels/%d/keys", ch.ID), nil, nil, 200).json(t, &keys)
	if len(keys.WriteKey) != 16 || !strings.HasSuffix(ch.KeysMasked.WriteKey, keys.WriteKey[12:]) {
		t.Fatalf("keys %+v masked %+v", keys, ch.KeysMasked)
	}
	owner.expect("GET", "/api/t1/channels/999/keys", nil, nil, 404)
	anon.expect("GET", fmt.Sprintf("/api/t1/channels/%d/keys", ch.ID), nil, nil, 401)

	// A device posts data on /api/v2; the default charts appear.
	for i, body := range []string{`{"d1":21.5,"d2":40}`, `{"d1":22,"d2":41,"cmnt":"door, open"}`} {
		clock.Advance(time.Minute)
		b := strings.Replace(body, "{", `{"writeKey":"`+keys.WriteKey+`",`, 1)
		resp, err := http.Post(fmt.Sprintf("%s/api/v2/channels/%d/data", srv.URL, ch.ID), "application/json", strings.NewReader(b))
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("ingest %d: %v %v", i, resp, err)
		}
		_ = resp.Body.Close()
	}
	var board struct {
		ID        int64
		Charts    int
		Editable  bool
		FirstTime *bool
		Channel   int64
	}
	owner.expect("GET", fmt.Sprintf("/api/t1/boards/%d", ch.DefaultBoard), nil, nil, 200).json(t, &board)
	if board.Charts != 2 || !board.Editable || board.FirstTime == nil || *board.FirstTime || board.Channel != ch.ID {
		t.Fatalf("board %+v", board)
	}
	var charts []struct {
		ID          int64
		Type        string
		Left, Width int
		ChannelName string
		Fields      []domain.Field
		Options     map[string]any
	}
	owner.expect("GET", fmt.Sprintf("/api/t1/boards/%d/charts", ch.DefaultBoard), nil, nil, 200).json(t, &charts)
	if len(charts) != 2 || charts[1].Left != 4 || charts[0].ChannelName != "Greenhouse" || charts[1].Fields[1].Name != "humidity" || charts[1].Options["d2"] != "0" {
		t.Fatalf("charts %+v", charts)
	}
	var series struct {
		Rows []struct {
			Seq     int64
			Values  map[string]float64
			Comment string
		}
		LastSeq int64
	}
	owner.expect("GET", fmt.Sprintf("/api/t1/charts/%d/data", charts[0].ID), nil, nil, 200).json(t, &series)
	if len(series.Rows) != 2 || series.Rows[0].Values["d1"] != 22 || series.Rows[0].Values["d2"] != 0 || series.Rows[0].Comment != "door, open" || series.LastSeq != series.Rows[0].Seq {
		t.Fatalf("series %+v", series)
	}
	last := series.LastSeq
	owner.expect("GET", fmt.Sprintf("/api/t1/charts/%d/data?after_seq=%d&n=300", charts[0].ID, last), nil, nil, 200).json(t, &series)
	if len(series.Rows) != 0 || series.LastSeq != last {
		t.Fatalf("incremental %+v", series)
	}
	owner.expect("GET", fmt.Sprintf("/api/t1/charts/%d/data?mode=day&date=2026-11-30&tz=Asia/Tokyo", charts[0].ID), nil, nil, 200).json(t, &series)
	if len(series.Rows) != 2 {
		t.Fatalf("day %+v", series)
	}
	owner.expect("GET", fmt.Sprintf("/api/t1/charts/%d/data?start=2026-11-30T03:01:00.000Z&end=2026-11-30T03:01:30.000Z", charts[0].ID), nil, nil, 200).json(t, &series)
	if len(series.Rows) != 1 {
		t.Fatalf("range %+v", series)
	}
	// --- charts: aggregation, series reads and point edits (SPEC 4.7) ---
	var agg struct {
		Rows    []any
		Buckets []struct {
			TS     int64
			Start  string
			Values map[string]*float64
		}
	}
	owner.expect("GET", fmt.Sprintf("/api/t1/charts/%d/data?bucket_min=10&agg=average&tz=Asia/Tokyo", charts[0].ID), nil, nil, 200).json(t, &agg)
	if len(agg.Rows) != 0 || len(agg.Buckets) != 1 || agg.Buckets[0].Start != "2026-11-30T03:00:00.000Z" ||
		agg.Buckets[0].Values["d1"] == nil || *agg.Buckets[0].Values["d1"] != 21.75 || len(agg.Buckets[0].Values) != 1 {
		t.Fatalf("aggregation: %+v", agg)
	}
	owner.expect("GET", fmt.Sprintf("/api/t1/charts/%d/data?tz=Mars/Base", charts[0].ID), nil, nil, 400)
	owner.expect("GET", fmt.Sprintf("/api/t1/charts/%d/data?bucket_min=10&agg=sum&after_seq=1", charts[0].ID), nil, nil, 400)
	var ser struct {
		Rows []struct {
			TS, Seq int64
			Comment string
			Hidden  *bool
		}
		Buckets []struct{ Values map[string]float64 }
	}
	seriesPath := fmt.Sprintf("/api/t1/channels/%d/series", ch.ID)
	owner.expect("GET", seriesPath+"?bucket_min=60&agg=sum&fields=1,2&tz=UTC", nil, nil, 200).json(t, &ser)
	if len(ser.Rows) != 0 || len(ser.Buckets) != 1 || ser.Buckets[0].Values["d1"] != 43.5 || ser.Buckets[0].Values["d2"] != 81 {
		t.Fatalf("series sum: %+v", ser)
	}
	owner.expect("GET", seriesPath+"?n=10", nil, nil, 200).json(t, &ser)
	if len(ser.Rows) != 2 || ser.Rows[0].Comment != "door, open" {
		t.Fatalf("series rows: %+v", ser)
	}
	owner.expect("GET", seriesPath+"?bucket_min=10", nil, nil, 400)
	owner.expect("GET", "/api/t1/channels/999/series", nil, nil, 404)
	anon.expect("GET", seriesPath, nil, nil, 401)
	oldest := ser.Rows[1]
	rowPath := fmt.Sprintf("/api/t1/channels/%d/points/%d/%d", ch.ID, oldest.TS, oldest.Seq)
	owner.expect("PATCH", rowPath, map[string]any{"comment": "calibrated", "hidden": true}, nil, 200).json(t, &oldest)
	if oldest.Comment != "calibrated" || oldest.Hidden == nil || !*oldest.Hidden {
		t.Fatalf("patched row: %+v", oldest)
	}
	owner.expect("GET", fmt.Sprintf("/api/t1/charts/%d/data", charts[0].ID), nil, nil, 200).json(t, &series)
	if len(series.Rows) != 1 {
		t.Fatalf("hidden row still charted: %+v", series)
	}
	owner.expect("PATCH", rowPath, map[string]any{"comment": strings.Repeat("あ", 65)}, invalid, 400)
	owner.expect("PATCH", rowPath, map[string]any{"cmnt": "x"}, invalid, 400)
	owner.expect("PATCH", rowPath, map[string]any{"hidden": true}, map[string]string{"X-Tomoshibi-Request": ""}, 403)
	owner.expect("PATCH", fmt.Sprintf("/api/t1/channels/%d/points/%d/%d", ch.ID, oldest.TS, oldest.Seq+1000), map[string]any{"hidden": true}, nil, 404)
	anon.expect("PATCH", rowPath, map[string]any{"hidden": false}, nil, 401)
	var restored struct {
		Comment *string
		Hidden  *bool
	}
	owner.expect("PATCH", rowPath, map[string]any{"comment": "", "hidden": false}, nil, 200).json(t, &restored)
	if restored.Comment != nil || restored.Hidden == nil || *restored.Hidden {
		t.Fatalf("restored row: %+v", restored)
	}
	// --- end charts ---
	owner.expect("GET", "/api/t1/charts/999/data", nil, nil, 404)

	// CSV export (SPEC 4.8).
	r = owner.expect("GET", fmt.Sprintf("/api/t1/channels/%d/export.csv", ch.ID), nil, nil, 200)
	want := "\xef\xbb\xbfcreated,temperature,humidity,d3,d4,d5,d6,d7,d8,cmnt\r\n" +
		"2026-11-30T03:01:00.000Z,21.5,40,,,,,,,\r\n" +
		"2026-11-30T03:02:00.000Z,22,41,,,,,,,\"door, open\"\r\n"
	if string(r.body) != want || r.header.Get("Content-Disposition") != fmt.Sprintf(`attachment; filename="data%d.csv"`, ch.ID) ||
		r.header.Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatalf("export %q %v", r.body, r.header)
	}
	r = owner.expect("GET", fmt.Sprintf("/api/t1/channels/%d/export.csv?time=local&start=2026-11-30&end=2026-11-30&hide_column=true", ch.ID), nil, nil, 200)
	if !strings.Contains(string(r.body), ",hide,cmnt\r\n2026-11-30 12:01:00.000,21.5,40,") {
		t.Fatalf("local export %q", r.body)
	}
	r = owner.expect("GET", fmt.Sprintf("/api/t1/channels/%d/export.csv?start=2026-12-01", ch.ID), nil, nil, 200)
	if strings.Count(string(r.body), "\r\n") != 1 {
		t.Fatalf("empty range export %q", r.body)
	}
	owner.expect("GET", fmt.Sprintf("/api/t1/channels/%d/export.csv?start=yesterday", ch.ID), nil, invalid, 400)
	owner.expect("GET", fmt.Sprintf("/api/t1/channels/%d/export.csv?time=martian", ch.ID), nil, invalid, 400)
	owner.expect("GET", "/api/t1/channels/999/export.csv", nil, nil, 404)
	anon.expect("GET", fmt.Sprintf("/api/t1/channels/%d/export.csv", ch.ID), nil, nil, 401)

	// Every member of ChannelInput (the owner is an administrator, so the
	// limit overrides are allowed); synthetic coordinates (CLEANROOM.md).
	full := map[string]any{
		"public": true, "showLocation": true, "location": []float64{10.5, 20.25},
		"photo": "https://example.invalid/photo.png", "createdZone": "utc", "thresholds": map[string]float64{"d1": 1.5},
		"limits": map[string]any{"minIntervalMs": 0, "dailyCap": 100, "retentionDays": nil},
	}
	var got struct {
		Public, ShowLocation bool
		Location             []float64
		Photo, CreatedZone   string
		Thresholds           map[string]float64
		Limits               struct{ MinIntervalMs, DailyCap, RetentionDays *int64 }
	}
	owner.expect("PATCH", fmt.Sprintf("/api/t1/channels/%d", ch.ID), full, nil, 200).json(t, &got)
	if !got.Public || !got.ShowLocation || len(got.Location) != 2 || got.Location[0] != 10.5 || got.Location[1] != 20.25 ||
		got.Photo != "https://example.invalid/photo.png" || got.CreatedZone != "utc" || got.Thresholds["d1"] != 1.5 ||
		got.Limits.MinIntervalMs == nil || *got.Limits.MinIntervalMs != 0 || got.Limits.DailyCap == nil || *got.Limits.DailyCap != 100 ||
		got.Limits.RetentionDays != nil {
		t.Fatalf("full patch: %+v", got)
	}
	stored, _ := a.Store.Channels().Get(ctx, ch.ID)
	if stored.Lat != 20.25 || stored.Lng != 10.5 {
		t.Fatalf("location stored as lat %v lng %v", stored.Lat, stored.Lng)
	}
	owner.expect("PATCH", fmt.Sprintf("/api/t1/channels/%d", ch.ID), map[string]any{"location": nil, "limits": map[string]any{"dailyCap": nil}, "public": false}, nil, 200).json(t, &got)
	if got.Location != nil || got.Limits.DailyCap != nil || got.Public {
		t.Fatalf("clearing patch: %+v", got)
	}
	for _, bad := range []map[string]any{
		{"photo": "http://example.invalid/photo.png"},
		{"location": []float64{10.5, 95}},
		{"createdZone": "mars"},
		{"limits": map[string]any{"dailyCap": -5}},
	} {
		owner.expect("PATCH", fmt.Sprintf("/api/t1/channels/%d", ch.ID), bad, invalid, 400)
	}

	// Other callers: a private board is "not found" for anonymous viewers
	// and other members; a public board is readable by anyone, read-only.
	anon.expect("GET", fmt.Sprintf("/api/t1/boards/%d", ch.DefaultBoard), nil, nil, 404)
	anon.expect("GET", fmt.Sprintf("/api/t1/boards/%d/charts", ch.DefaultBoard), nil, nil, 404)
	anon.expect("GET", fmt.Sprintf("/api/t1/charts/%d/data", charts[0].ID), nil, nil, 404)
	member := newClient()
	hash, _ := a.native.auth.HashPassword(ctx, "member password")
	if _, err := a.Store.Users().Create(ctx, store.UserCreate{Email: "member@example.invalid", PasswordHash: hash, Role: domain.RoleMember, Now: clock.Now()}); err != nil {
		t.Fatal(err)
	}
	member.expect("POST", "/api/t1/session", map[string]any{"email": "member@example.invalid", "password": "member password"}, nil, 200)
	member.expect("GET", fmt.Sprintf("/api/t1/channels/%d", ch.ID), nil, nil, 404)
	member.expect("GET", fmt.Sprintf("/api/t1/boards/%d", ch.DefaultBoard), nil, nil, 404)
	public := domain.VisibilityPublic
	if _, err := a.Store.Boards().Update(ctx, ch.DefaultBoard, store.BoardPatch{Visibility: &public, Now: clock.Now()}); err != nil {
		t.Fatal(err)
	}
	board.FirstTime, board.Editable = nil, true
	anon.expect("GET", fmt.Sprintf("/api/t1/boards/%d", ch.DefaultBoard), nil, nil, 200).json(t, &board)
	if board.Editable || board.FirstTime != nil {
		t.Fatalf("public board for anonymous %+v", board)
	}
	anon.expect("GET", fmt.Sprintf("/api/t1/charts/%d/data?n=1", charts[0].ID), nil, nil, 200).json(t, &series)
	if len(series.Rows) != 1 {
		t.Fatalf("public chart data %+v", series)
	}
	if strings.Contains(string(anon.do("GET", fmt.Sprintf("/api/t1/boards/%d/charts", ch.DefaultBoard), nil, nil).body), keys.ReadKey) {
		t.Fatal("chart list leaks the read key")
	}

	// --- boards ---
	boardsContract(t, a, clock, newClient, owner)
	// --- end boards ---

	// Quota: 409 quota_exceeded with the limit and its maximum.
	limit := int64(2)
	if _, err := a.Store.Users().Update(ctx, me.ID, store.UserPatch{MaxCh: &limit}); err != nil {
		t.Fatal(err)
	}
	var quota struct {
		Code, Limit string
		Max         int64
	}
	owner.expect("POST", "/api/t1/channels", nil, nil, 409).json(t, &quota)
	if quota.Code != "quota_exceeded" || quota.Limit != "maxCh" || quota.Max != 2 {
		t.Fatalf("quota %+v", quota)
	}
	// Viewers cannot own channels.
	viewer := newClient()
	if _, err := a.Store.Users().Create(ctx, store.UserCreate{Email: "viewer@example.invalid", PasswordHash: hash, Role: domain.RoleViewer, Now: clock.Now()}); err != nil {
		t.Fatal(err)
	}
	viewer.expect("POST", "/api/t1/session", map[string]any{"email": "viewer@example.invalid", "password": "member password"}, nil, 200)
	viewer.expect("POST", "/api/t1/channels", nil, nil, 403)

	// Login throttling: after five failures the account waits.
	for i := 0; i < 6; i++ {
		owner.expect("POST", "/api/t1/session", map[string]any{"email": "member@example.invalid", "password": "wrong"}, nil, 401)
	}
	r = owner.expect("POST", "/api/t1/session", map[string]any{"email": "member@example.invalid", "password": "member password"}, nil, 429)
	if r.header.Get("Retry-After") == "" {
		t.Fatal("429 without Retry-After")
	}
	clock.Advance(2 * time.Second)
	owner.expect("POST", "/api/t1/session", map[string]any{"email": "member@example.invalid", "password": "member password"}, nil, 200)

	// Session expiry: idle sessions end (auth.session_idle_h = 336).
	clock.Advance(337 * time.Hour)
	viewer.expect("GET", "/api/t1/session", nil, nil, 401)

	// Every implemented operation was exercised with each listed status.
	var missing []string
	for op, statuses := range implemented {
		for _, s := range statuses {
			if !ct.seen[op][s] {
				missing = append(missing, fmt.Sprintf("%s %d", op, s))
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("not exercised: %s", strings.Join(missing, ", "))
	}
	for op := range ct.seen {
		if _, ok := implemented[op]; !ok {
			t.Errorf("operation %s answered but is not listed as implemented", op)
		}
	}
}

// TestContractOperationsExist keeps the implemented list in step with the
// document.
func TestContractOperationsExist(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData(apispec.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	ops := map[string]bool{}
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			ops[op.OperationID] = true
		}
	}
	for op := range implemented {
		if !ops[op] {
			t.Errorf("%s is not in api/openapi.yaml", op)
		}
	}
}
