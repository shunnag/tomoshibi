// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// stats summarises latencies in milliseconds (nearest-rank percentiles).
type stats struct {
	N    int     `json:"n"`
	P50  float64 `json:"p50Ms"`
	P95  float64 `json:"p95Ms"`
	P99  float64 `json:"p99Ms"`
	Max  float64 `json:"maxMs"`
	Mean float64 `json:"meanMs"`
}

func summarize(ms []float64) stats {
	if len(ms) == 0 {
		return stats{}
	}
	s := slices.Clone(ms)
	slices.Sort(s)
	pct := func(p float64) float64 {
		i := int(math.Ceil(p/100*float64(len(s)))) - 1
		return s[max(0, min(i, len(s)-1))]
	}
	var sum float64
	for _, v := range s {
		sum += v
	}
	return stats{N: len(s), P50: pct(50), P95: pct(95), P99: pct(99), Max: s[len(s)-1], Mean: sum / float64(len(s))}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// series collects the samples of one measurement.
type series struct {
	Label   string    `json:"label,omitempty"`
	Stats   stats     `json:"stats"`
	Items   int       `json:"items,omitempty"` // rows or buckets in the last answer
	Bytes   int       `json:"bytes,omitempty"` // body size of the last answer
	Samples []float64 `json:"samplesMs"`
}

func (s *series) add(d time.Duration) {
	s.Samples = append(s.Samples, ms(d))
	s.Stats = summarize(s.Samples)
}

// readKind is one kind of read, as a device or the web UI sends it.
type readKind struct {
	Key, Label string
	native     bool
	path       func(c channelInfo) string
}

// readKinds returns the measured reads. Day and range reads end three days
// before the newest seeded point, so that they read complete days that
// the ingest phase never touches.
func readKinds(m manifest) []readKind {
	jst := time.FixedZone("Asia/Tokyo", 9*3600)
	last := time.UnixMilli(m.Last).UTC()
	iso := func(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }
	day := last.Add(-72 * time.Hour).In(jst).Format("2006-01-02")
	weekEnd := last.Add(-72 * time.Hour)
	weekStart := weekEnd.Add(-7 * 24 * time.Hour)
	monthStart := last.Add(-30 * 24 * time.Hour)
	device := func(extra url.Values) func(c channelInfo) string {
		return func(c channelInfo) string {
			q := url.Values{"readKey": {c.ReadKey}}
			for k, v := range extra {
				q[k] = v
			}
			return fmt.Sprintf("/api/v2/channels/%d/data?%s", c.ID, q.Encode())
		}
	}
	chart := func(extra url.Values) func(c channelInfo) string {
		return func(c channelInfo) string {
			q := url.Values{"tz": {"Asia/Tokyo"}}
			for k, v := range extra {
				q[k] = v
			}
			return fmt.Sprintf("/api/t1/charts/%d/data?%s", c.Chart, q.Encode())
		}
	}
	avg := url.Values{"bucket_min": {"60"}, "agg": {"average"}}
	with := func(a, b url.Values) url.Values {
		out := url.Values{}
		for k, v := range a {
			out[k] = v
		}
		for k, v := range b {
			out[k] = v
		}
		return out
	}
	return []readKind{
		{"device_n1", "device API n=1", false, device(url.Values{"n": {"1"}})},
		{"device_n300", "device API n=300", false, device(url.Values{"n": {"300"}})},
		{"device_day", "device API date= (1 day)", false, device(url.Values{"date": {day}})},
		{"device_7d", "device API start/end (7 days)", false, device(url.Values{"start": {iso(weekStart)}, "end": {iso(weekEnd)}})},
		{"chart_n300", "chart n=300 (line tile)", true, chart(url.Values{"n": {"300"}})},
		{"chart_n3000", "chart n=3000", true, chart(url.Values{"n": {"3000"}})},
		{"chart_n3000_avg60", "chart n=3000, 60-min average (tile)", true, chart(with(url.Values{"n": {"3000"}}, avg))},
		{"chart_month_avg60", "chart start/end 30 days, 60-min average", true, chart(with(url.Values{"start": {iso(monthStart)}, "end": {iso(last)}}, avg))},
	}
}

// clients are the HTTP clients of one server run: devices open a
// connection per request (as /api/v2 replies close it); the web UI keeps
// connections and holds one session per account.
type clients struct {
	base     string
	device   *http.Client
	sessions map[string]*http.Client
}

func newClients(base string) *clients {
	return &clients{base: base, sessions: map[string]*http.Client{},
		device: &http.Client{Timeout: 2 * time.Minute, Transport: &http.Transport{DisableKeepAlives: true}}}
}

func uiHeaders(req *http.Request, base string) {
	req.Header.Set("Origin", base)
	req.Header.Set("X-Tomoshibi-Request", "1")
}

// login opens a session for each account.
func (cl *clients) login(ctx context.Context, emails ...string) error {
	for _, email := range emails {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar, Timeout: 60 * time.Minute, Transport: &http.Transport{MaxIdleConnsPerHost: 16}}
		body, _ := json.Marshal(map[string]string{"email": email, "password": password})
		req, _ := http.NewRequestWithContext(ctx, "POST", cl.base+"/api/t1/session", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		uiHeaders(req, cl.base)
		if _, err := do(c, req, http.StatusOK, http.StatusCreated, http.StatusNoContent); err != nil {
			return fmt.Errorf("login %s: %w", email, err)
		}
		cl.sessions[email] = c
	}
	return nil
}

// do sends req and returns the body when the status is one of ok.
func do(c *http.Client, req *http.Request, ok ...int) ([]byte, error) {
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(ok, resp.StatusCode) {
		return body, fmt.Errorf("%s %s: status %d: %.200s", req.Method, req.URL.Path, resp.StatusCode, body)
	}
	return body, nil
}

// uiGet reads a native API path with the session of email.
func (cl *clients) uiGet(ctx context.Context, email, path string) ([]byte, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", cl.base+path, nil)
	uiHeaders(req, cl.base)
	return do(cl.sessions[email], req, http.StatusOK)
}

// read sends one read of kind k for channel c and returns its latency
// (until the whole body is read), the number of rows or buckets and the
// body size.
func (cl *clients) read(ctx context.Context, k readKind, c channelInfo) (time.Duration, int, int, error) {
	client := cl.device
	if k.native {
		client = cl.sessions[c.Owner]
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", cl.base+k.path(c), nil)
	if k.native {
		uiHeaders(req, cl.base)
	}
	t0 := time.Now()
	body, err := do(client, req, http.StatusOK)
	d := time.Since(t0)
	if err != nil {
		return d, 0, len(body), err
	}
	var items int
	if k.native {
		var s struct{ Rows, Buckets []json.RawMessage }
		if err := json.Unmarshal(body, &s); err != nil {
			return d, 0, len(body), err
		}
		items = len(s.Rows) + len(s.Buckets)
	} else {
		var rows []json.RawMessage
		if err := json.Unmarshal(body, &rows); err != nil {
			return d, 0, len(body), err
		}
		items = len(rows)
	}
	if items == 0 {
		return d, 0, len(body), fmt.Errorf("%s of channel %d: no rows", k.Key, c.ID)
	}
	return d, items, len(body), nil
}

// record adds one read of kind k for channel c to out[k.Key].
func (cl *clients) record(ctx context.Context, out map[string]*series, k readKind, c channelInfo) error {
	d, items, n, err := cl.read(ctx, k, c)
	if err != nil {
		return err
	}
	s := out[k.Key]
	if s == nil {
		s = &series{Label: k.Label}
		out[k.Key] = s
	}
	s.add(d)
	s.Items, s.Bytes = items, n
	return nil
}

// prepareCharts opens the default board of every channel as its owner
// (the first view creates the default charts, SPEC 4.5) and stores the id
// of the d1 line chart in m.
func prepareCharts(ctx context.Context, cl *clients, m *manifest) error {
	for i := range m.Channels {
		c := &m.Channels[i]
		if c.Board == 0 {
			return fmt.Errorf("channel %d has no default board", c.ID)
		}
		if _, err := cl.uiGet(ctx, c.Owner, fmt.Sprintf("/api/t1/boards/%d", c.Board)); err != nil {
			return err
		}
		body, err := cl.uiGet(ctx, c.Owner, fmt.Sprintf("/api/t1/boards/%d/charts", c.Board))
		if err != nil {
			return err
		}
		var charts []struct {
			ID      int64          `json:"id"`
			Channel int64          `json:"channel"`
			Options map[string]any `json:"options"`
		}
		if err := json.Unmarshal(body, &charts); err != nil {
			return err
		}
		c.Chart = 0
		for _, ch := range charts {
			if ch.Channel == c.ID && ch.Options["d1"] == "0" {
				c.Chart = ch.ID
				break
			}
		}
		if c.Chart == 0 {
			return fmt.Errorf("channel %d: no d1 chart on board %d (%d charts)", c.ID, c.Board, len(charts))
		}
	}
	return nil
}

type ingestResult struct {
	Rate        int     `json:"ratePerSecond"`
	Seconds     float64 `json:"seconds"`
	Channels    int     `json:"channels"`
	Posts       int     `json:"posts"`
	Errors      int     `json:"errors"`
	FirstError  string  `json:"firstError,omitempty"`
	Latency     series  `json:"latency"` // from the scheduled send time to the end of the reply
	Readers     int     `json:"readers"`
	Reads       int     `json:"reads"`
	ReadErrors  int     `json:"readErrors"`
	ReadsPerSec float64 `json:"readsPerSecond"`
	ReadLatency stats   `json:"readLatency"` // every read kind together
}

// ingestUnderReads posts single points at cfg.ingestRate per second for
// cfg.ingestFor (open loop: each post is sent at its scheduled time on its
// own connection, as devices do) to the ingest channels, while
// cfg.readers readers send the read kinds without pause on the warm
// channels.
func ingestUnderReads(ctx context.Context, cfg config, cl *clients, m manifest, kinds []readKind, ingest []int, warm []channelInfo) ingestResult {
	res := ingestResult{Rate: cfg.ingestRate, Channels: len(ingest), Readers: cfg.readers}
	stop := make(chan struct{})
	var readWG sync.WaitGroup
	readLat := make([][]float64, cfg.readers)
	var reads, readErrs atomic.Int64
	for r := range cfg.readers {
		readWG.Go(func() {
			for i := r; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				k := kinds[i%len(kinds)]
				c := warm[(i/len(kinds)+r)%len(warm)]
				d, _, _, err := cl.read(ctx, k, c)
				reads.Add(1)
				if err != nil {
					readErrs.Add(1)
					continue
				}
				readLat[r] = append(readLat[r], ms(d))
			}
		})
	}
	n := int(cfg.ingestFor.Seconds() * float64(cfg.ingestRate))
	gap := time.Second / time.Duration(cfg.ingestRate)
	lat := make([]time.Duration, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	t0 := time.Now()
	start := t0.Add(50 * time.Millisecond)
	for i := range n {
		at := start.Add(time.Duration(i) * gap)
		time.Sleep(time.Until(at))
		if ctx.Err() != nil {
			n = i
			break
		}
		wg.Go(func() {
			idx := ingest[i%len(ingest)]
			c := m.Channels[idx]
			now := time.Now().UnixMilli()
			var b strings.Builder
			fmt.Fprintf(&b, `{"writeKey":%q`, c.WriteKey)
			for f := range c.Fields {
				fmt.Fprintf(&b, `,"d%d":%v`, f+1, value(idx, f, now))
			}
			b.WriteString("}")
			resp, err := cl.device.Post(fmt.Sprintf("%s/api/v2/channels/%d/data", cl.base, c.ID), "application/json", strings.NewReader(b.String()))
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					err = fmt.Errorf("status %d", resp.StatusCode)
				}
			}
			lat[i], errs[i] = time.Since(at), err
		})
	}
	wg.Wait()
	close(stop)
	readWG.Wait()
	elapsed := time.Since(t0)
	res.Seconds = elapsed.Seconds()
	res.Posts = n
	for i := range n {
		if errs[i] != nil {
			res.Errors++
			if res.FirstError == "" {
				res.FirstError = errs[i].Error()
			}
			continue
		}
		res.Latency.add(lat[i])
	}
	var all []float64
	for _, l := range readLat {
		all = append(all, l...)
	}
	res.Reads, res.ReadErrors = int(reads.Load()), int(readErrs.Load())
	res.ReadsPerSec = float64(res.Reads) / elapsed.Seconds()
	res.ReadLatency = summarize(all)
	return res
}

type backupResult struct {
	Seconds        float64 `json:"seconds"`
	Name           string  `json:"name"`
	Bytes          int64   `json:"bytes"`
	DBBytes        int64   `json:"dbBytes"`
	Ratio          float64 `json:"archivePerDatabase"`
	BaselineBytes  int64   `json:"workDirBytesBefore"`
	PeakExtraBytes int64   `json:"peakExtraBytes"` // largest growth of the working directory during the backup
	ReplyCut       bool    `json:"replyCut"`
	ReplyError     string  `json:"replyError,omitempty"`
}

// runBackup creates a backup through the admin API and samples the size
// of the working directory every 100 ms meanwhile.
func runBackup(ctx context.Context, cl *clients, admin, workDir, dbPath string) (backupResult, error) {
	var res backupResult
	if fi, err := os.Stat(dbPath); err == nil {
		res.DBBytes = fi.Size()
	}
	res.BaselineBytes = dirSize(workDir)
	var peak atomic.Int64
	peak.Store(res.BaselineBytes)
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if n := dirSize(workDir); n > peak.Load() {
					peak.Store(n)
				}
			}
		}
	})
	req, _ := http.NewRequestWithContext(ctx, "POST", cl.base+"/api/t1/admin/backups", nil)
	uiHeaders(req, cl.base)
	t0 := time.Now()
	body, err := do(cl.sessions[admin], req, http.StatusCreated)
	if err == nil {
		res.Seconds = time.Since(t0).Seconds()
		var b struct {
			Name  string `json:"name"`
			Bytes int64  `json:"bytes"`
		}
		err = json.Unmarshal(body, &b)
		res.Name, res.Bytes = b.Name, b.Bytes
	} else if body == nil {
		// No status: the reply was cut (write timeout); the backup may
		// still have been written. Look for it.
		res.ReplyCut, res.ReplyError = true, err.Error()
		res.Seconds = time.Since(t0).Seconds()
		err = nil
		matches, _ := filepath.Glob(filepath.Join(filepath.Dir(dbPath), "backups", "tomoshibi-*-manual.tar.gz"))
		if len(matches) == 0 {
			err = fmt.Errorf("backup reply cut (%s) and no archive found", res.ReplyError)
		} else if fi, serr := os.Stat(matches[len(matches)-1]); serr == nil {
			res.Name, res.Bytes = filepath.Base(matches[len(matches)-1]), fi.Size()
		}
	}
	close(done)
	wg.Wait()
	res.PeakExtraBytes = peak.Load() - res.BaselineBytes
	if res.DBBytes > 0 {
		res.Ratio = float64(res.Bytes) / float64(res.DBBytes)
	}
	return res, err
}
