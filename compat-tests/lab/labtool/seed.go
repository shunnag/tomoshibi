// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "time/tzdata" // the seed container has no zoneinfo

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// Fixture constants. Every key is on compat-tests/synthetic-allowlist.txt
// (CLEANROOM.md rule 3); ids are legacy-range imports below
// ids.native_start, as a migrated device would carry them.
const (
	labUserID  = 70001
	labEmail   = "lab70001@example.invalid"
	labUserKey = "0a1b2c3d4e5f607182"
	labZone    = "Asia/Tokyo" // instance.timezone default (SPEC Terms)
)

// labClient is one client variant of the lab; it gets one channel per role.
type labClient struct {
	Prefix string // env prefix
	Base   int64  // channel ids are Base*100 + role index
}

// Clients of the lab, in run order. The prefixes are the contract with the
// harnesses in compat-tests/lab/clients and compat-tests/arduino-host.
var labClients = []labClient{
	{"PY", 711},   // official Python module
	{"JS1", 712},  // npm ambient-lib 1.0.x
	{"JS0", 713},  // npm ambient-lib 0.1.x
	{"NR", 714},   // node-red-contrib-ambient
	{"A105", 715}, // Arduino library v1.0.5
	{"A002", 716}, // Arduino library v0.0.2
	{"MPY", 717},  // official Python module on the MicroPython unix port
}

// labRole is a channel role: W receives sends, R holds the fixture points
// for reads, A the fixture points to annotate, D the fixture points to
// delete, G is found by its device key.
type labRole struct {
	Name     string
	Index    int64
	WriteKey string
	ReadKey  string
	Seeded   bool
}

var labRoles = []labRole{
	{"W", 1, "a1b2c3d4e5f60718", "f0e1d2c3b4a59687", false},
	{"R", 2, "b2c3d4e5f6071829", "e1d2c3b4a5968778", true},
	{"A", 3, "c3d4e5f607182930", "d2c3b4a596877869", true},
	{"D", 4, "a1b2c3d4e5f60718", "e1d2c3b4a5968778", true},
	{"G", 5, "b2c3d4e5f6071829", "d2c3b4a596877869", false},
}

// labPoint is one fixture point of the R, A and D channels.
type labPoint struct {
	Created string // RFC 3339, UTC, milliseconds
	D1, D2  float64
}

// Points around the instance-zone day 2026-11-30 (JST): P1 is its first
// millisecond, P0 the last of the day before, P4 the first of the next.
var labPoints = []labPoint{
	{"2026-11-29T14:59:59.999Z", 9, 19},
	{"2026-11-29T15:00:00.000Z", 10.5, 20},
	{"2026-11-30T03:00:00.000Z", 11.25, 21},
	{"2026-11-30T14:59:59.000Z", 12, 22.5},
	{"2026-11-30T15:00:00.000Z", 13, 23},
}

// Read queries the harnesses run against the R channel, and the
// annotations they apply to the A channel.
const (
	queryN       = 2
	queryDate    = "2026-11-30"
	queryStart   = "2026-11-30 12:00:00" // zone-less space form: instance zone (SPEC C5)
	queryEnd     = "2026-11-30 23:59:59"
	annotateCmnt = "2026-11-30T03:00:00.000Z"
	annotateHide = "2026-11-30T14:59:59.000Z"
)

func cmdSeed(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("data", "", "data directory (created if needed)")
	host := fs.String("host", "ambidata.io", "host name the clients use")
	ip := fs.String("ip", "", "address the server answers on")
	if err := fs.Parse(args); err != nil || *dir == "" {
		return 2
	}
	env, err := seed(context.Background(), *dir, time.Now().UTC(), stderr)
	if err != nil {
		fmt.Fprintf(stderr, "labtool seed: %v\n", err)
		return 1
	}
	env = append([][2]string{{"LAB_HOST", *host}, {"LAB_IP", *ip}}, env...)
	for _, kv := range env {
		fmt.Fprintf(stdout, "%s=%s\n", kv[0], kv[1])
	}
	// The server may run as another user than the seed (an image given with
	// SERVER_IMAGE): let it write the database and its journal files.
	if err := openUp(*dir); err != nil {
		fmt.Fprintf(stderr, "labtool seed: %v\n", err)
		return 1
	}
	return 0
}

// seed creates the lab user, channels and points in dir and returns the
// fixture description for the harnesses (an env file, one KEY=VALUE per line).
func seed(ctx context.Context, dir string, now time.Time, log io.Writer) ([][2]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	db, err := sqlite.Open(ctx, sqlite.Options{Dir: dir})
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	loc, err := time.LoadLocation(labZone)
	if err != nil {
		return nil, err
	}
	if _, err := db.Users().Create(ctx, store.UserCreate{ID: labUserID, Email: labEmail, UserKey: labUserKey,
		Role: domain.RoleMember, Now: now}); err != nil {
		return nil, fmt.Errorf("user: %w", err)
	}
	env := [][2]string{{"LAB_USER_KEY", labUserKey}}
	seeded := true
	for ci, c := range labClients {
		for _, r := range labRoles {
			ch := c.Base*100 + r.Index
			p := c.Prefix + "_" + r.Name + "_"
			var devkeys []string
			if r.Name == "G" {
				devkeys = []string{fmt.Sprintf("02:00:00:00:%02d:05", ci+1)}
				env = append(env, [2]string{p + "DEVKEY", devkeys[0]})
			}
			if _, _, err := db.Channels().Create(ctx, store.ChannelCreate{
				ID: ch, UserID: labUserID, WriteKey: r.WriteKey, ReadKey: r.ReadKey,
				Name: "lab " + c.Prefix + " " + r.Name, DevKeys: devkeys,
				DefaultBoard: &store.BoardCreate{FirstTime: true, AutoUntouched: true, Now: now}, Now: now,
			}); err != nil {
				return nil, fmt.Errorf("channel %d: %w", ch, err)
			}
			env = append(env, [2]string{p + "CH", strconv.FormatInt(ch, 10)},
				[2]string{p + "WK", r.WriteKey}, [2]string{p + "RK", r.ReadKey})
			if !r.Seeded || !seeded {
				continue
			}
			err := insertPoints(ctx, db, ch, now, loc)
			if errors.Is(err, store.ErrNotImplemented) {
				fmt.Fprintf(log, "labtool seed: points not stored (%v): read, annotate and delete scenarios have no fixture data\n", err)
				seeded = false
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("points of %d: %w", ch, err)
			}
		}
	}
	env = append(env, [2]string{"LAB_SEEDED", map[bool]string{true: "1", false: "0"}[seeded]})
	return append(env, expectations(loc)...), nil
}

func insertPoints(ctx context.Context, db *sqlite.DB, ch int64, now time.Time, loc *time.Location) error {
	pts := make([]domain.Point, len(labPoints))
	for i, lp := range labPoints {
		t, err := time.Parse(time.RFC3339Nano, lp.Created)
		if err != nil {
			return err
		}
		pts[i].Created = t.UnixMilli()
		pts[i].SetValue(0, lp.D1)
		pts[i].SetValue(1, lp.D2)
	}
	_, err := db.Points().Ingest(ctx, store.IngestBatch{Channel: ch, Points: pts, Now: now.UnixMilli(),
		Day: now.In(loc).Format("2006-01-02")})
	return err
}

// expectations describes the fixture points and the newest-first created
// lists that the server must return for the lab's read queries (SPEC 1.7).
func expectations(loc *time.Location) [][2]string {
	type pt struct {
		t time.Time
		labPoint
	}
	var pts []pt
	for _, lp := range labPoints {
		t, _ := time.Parse(time.RFC3339Nano, lp.Created)
		pts = append(pts, pt{t, lp})
	}
	sort.SliceStable(pts, func(i, j int) bool { return pts[i].t.After(pts[j].t) }) // newest first (R1)
	list := func(keep func(time.Time) bool, limit int) string {
		var out []string
		for _, p := range pts {
			if keep(p.t) && (limit == 0 || len(out) < limit) {
				out = append(out, p.Created)
			}
		}
		return strings.Join(out, ",")
	}
	day, _ := time.ParseInLocation("2006-01-02", queryDate, loc)
	start, _ := time.ParseInLocation("2006-01-02 15:04:05", queryStart, loc)
	end, _ := time.ParseInLocation("2006-01-02 15:04:05", queryEnd, loc)
	var js []string
	for _, lp := range labPoints {
		js = append(js, fmt.Sprintf(`{"created":%q,"d1":%s,"d2":%s}`, lp.Created,
			strconv.FormatFloat(lp.D1, 'f', -1, 64), strconv.FormatFloat(lp.D2, 'f', -1, 64)))
	}
	newest := pts[0]
	return [][2]string{
		{"LAB_TZ", loc.String()},
		{"LAB_POINTS", "[" + strings.Join(js, ",") + "]"},
		{"LAB_NEWEST_D1", strconv.FormatFloat(newest.D1, 'f', -1, 64)},
		{"LAB_NEWEST_D2", strconv.FormatFloat(newest.D2, 'f', -1, 64)},
		{"LAB_Q_N", strconv.Itoa(queryN)},
		{"LAB_Q_N_EXPECT", list(func(time.Time) bool { return true }, queryN)},
		{"LAB_Q_DATE", queryDate},
		{"LAB_Q_DATE_EXPECT", list(func(t time.Time) bool { return !t.Before(day) && t.Before(day.AddDate(0, 0, 1)) }, 0)},
		{"LAB_Q_START", queryStart},
		{"LAB_Q_END", queryEnd},
		{"LAB_Q_RANGE_EXPECT", list(func(t time.Time) bool { return !t.Before(start) && !t.After(end) }, 0)},
		{"LAB_ANNOTATE_CMNT_AT", annotateCmnt},
		{"LAB_ANNOTATE_HIDE_AT", annotateHide},
	}
}

// openUp makes the data directory and its files writable by any user.
func openUp(dir string) error {
	if err := os.Chmod(dir, 0o777); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Type().IsRegular() {
			if err := os.Chmod(dir+"/"+e.Name(), 0o666); err != nil {
				return err
			}
		}
	}
	return nil
}
