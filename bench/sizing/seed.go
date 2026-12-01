// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// password of every seeded account (a throwaway local instance).
const password = "sizing password, not a secret"

// channelsPerOwner keeps every owner within the default channel quota
// (quota.max_ch = 100).
const channelsPerOwner = 100

// fieldNames are the fields of a seeded channel; channel i has 3 + i%3.
var fieldNames = [5]string{"温度", "湿度", "気圧", "CO2", "電池電圧"}

type channelInfo struct {
	ID       int64  `json:"id"`
	Owner    string `json:"owner"`
	WriteKey string `json:"writeKey"`
	ReadKey  string `json:"readKey"`
	Board    int64  `json:"board"`
	Fields   int    `json:"fields"`
	Chart    int64  `json:"chart,omitempty"` // the d1 line chart of the default board
}

// manifest describes a seeded working directory (manifest.json).
type manifest struct {
	Admin    string        `json:"admin"`
	Owners   []string      `json:"owners"`
	Channels []channelInfo `json:"channels"`
	Points   int           `json:"pointsPerChannel"`
	Interval string        `json:"interval"`
	First    int64         `json:"first"` // epoch ms of the oldest point
	Last     int64         `json:"last"`  // epoch ms of the newest point
	Seed     *seedResult   `json:"seed,omitempty"`
}

type seedResult struct {
	Channels    int     `json:"channels"`
	Rows        int64   `json:"rows"`
	Seconds     float64 `json:"seconds"`
	RowsPerSec  float64 `json:"rowsPerSecond"`
	DBBytes     int64   `json:"dbBytes"`     // tomoshibi.db after the store was closed
	BytesPerRow float64 `json:"bytesPerRow"` // DBBytes / Rows
}

func loadManifest(dir string) (manifest, error) {
	var m manifest
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	return m, err
}

func saveManifest(dir string, m manifest) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0o600)
}

// newKey returns a 16-hex write or read key, generated as the server does.
func newKey() string {
	b := make([]byte, 8)
	_, _ = crand.Read(b)
	return hex.EncodeToString(b)
}

// seed creates the accounts and channels and stores cfg.points points per
// channel through the store API. Points run from the oldest to the newest
// (so that each channel's last point is its newest); the channels are
// interleaved in blocks of cfg.block points, as data from many devices
// arrives, so a channel's rows are spread over the file as in a real
// database.
func seed(ctx context.Context, cfg config, workDir, dataDir string) (manifest, error) {
	m := manifest{Points: cfg.points, Interval: cfg.interval.String()}
	db, err := sqlite.Open(ctx, sqlite.Options{Dir: dataDir})
	if err != nil {
		return m, err
	}
	closed := false
	defer func() {
		if !closed {
			_ = db.Close()
		}
	}()
	now := time.Now().UTC().Truncate(time.Millisecond)
	hash := auth.HashPassword(password, auth.DefaultParams)
	newUser := func(email, name string, role domain.Role) (domain.User, error) {
		return db.Users().Create(ctx, store.UserCreate{Email: email, Name: name, PasswordHash: hash, Role: role,
			State: domain.UserActive, Locale: "ja", Now: now})
	}
	m.Admin = "sizing-admin@example.invalid"
	if _, err := newUser(m.Admin, "sizing admin", domain.RoleAdmin); err != nil {
		return m, err
	}
	owners := (cfg.channels + channelsPerOwner - 1) / channelsPerOwner
	ownerIDs := make([]int64, owners)
	for i := range owners {
		email := fmt.Sprintf("sizing-owner%d@example.invalid", i+1)
		u, err := newUser(email, fmt.Sprintf("owner %d", i+1), domain.RoleMember)
		if err != nil {
			return m, err
		}
		m.Owners = append(m.Owners, email)
		ownerIDs[i] = u.ID
	}
	for i := range cfg.channels {
		nf := 3 + i%3
		fields := domain.DefaultFields()
		for f := range nf {
			fields[f].Name = fieldNames[f]
		}
		o := i / channelsPerOwner
		c, board, err := db.Channels().Create(ctx, store.ChannelCreate{UserID: ownerIDs[o], WriteKey: newKey(), ReadKey: newKey(),
			Name: fmt.Sprintf("センサー %03d", i+1), Fields: &fields, Now: now,
			DefaultBoard: &store.BoardCreate{FirstTime: true, AutoUntouched: true, Now: now}})
		if err != nil {
			return m, err
		}
		info := channelInfo{ID: c.ID, Owner: m.Owners[o], WriteKey: c.WriteKey, ReadKey: c.ReadKey, Fields: nf}
		if board != nil {
			info.Board = board.ID
		}
		m.Channels = append(m.Channels, info)
	}

	step := cfg.interval.Milliseconds()
	m.Last = now.Truncate(cfg.interval).UnixMilli()
	m.First = m.Last - int64(cfg.points-1)*step
	type job struct{ ch, from, to int }
	jobs := make(chan job)
	var failed atomic.Pointer[error]
	var stored atomic.Int64
	var wg sync.WaitGroup
	workers := runtime.GOMAXPROCS(0)
	var block sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for j := range jobs {
				if failed.Load() == nil {
					c := m.Channels[j.ch]
					pts := make([]domain.Point, j.to-j.from)
					for k := range pts {
						ts := m.First + int64(j.from+k)*step
						pts[k].Created = ts
						for f := range c.Fields {
							pts[k].SetValue(f, value(j.ch, f, ts))
						}
					}
					out, err := db.Points().Ingest(ctx, store.IngestBatch{Channel: c.ID, Points: pts,
						Now: time.Now().UnixMilli(), Day: "2000-01-01"})
					if err == nil && out.Stored != len(pts) {
						err = fmt.Errorf("channel %d: %d of %d points stored", c.ID, out.Stored, len(pts))
					}
					if err != nil {
						failed.CompareAndSwap(nil, &err)
					}
					stored.Add(int64(out.Stored))
				}
				block.Done()
			}
		})
	}
	t0 := time.Now()
	lastReport := t0
	total := int64(cfg.channels) * int64(cfg.points)
	for from := 0; from < cfg.points && failed.Load() == nil && ctx.Err() == nil; from += cfg.block {
		to := min(from+cfg.block, cfg.points)
		block.Add(cfg.channels)
		for ch := range cfg.channels {
			jobs <- job{ch, from, to}
		}
		block.Wait() // every channel's block is stored before the next one starts
		if time.Since(lastReport) > 10*time.Second {
			lastReport = time.Now()
			n := stored.Load()
			fmt.Fprintf(os.Stderr, "sizing: seeded %d of %d rows (%.0f rows/s), working directory %s\n",
				n, total, float64(n)/time.Since(t0).Seconds(), human(dirSize(workDir)))
		}
	}
	close(jobs)
	wg.Wait()
	if p := failed.Load(); p != nil {
		return m, *p
	}
	if err := ctx.Err(); err != nil {
		return m, context.Cause(ctx)
	}
	elapsed := time.Since(t0)
	closed = true
	if err := db.Close(); err != nil {
		return m, err
	}
	fi, err := os.Stat(filepath.Join(dataDir, sqlite.FileName))
	if err != nil {
		return m, err
	}
	rows := stored.Load()
	m.Seed = &seedResult{Channels: cfg.channels, Rows: rows, Seconds: elapsed.Seconds(),
		RowsPerSec: float64(rows) / elapsed.Seconds(), DBBytes: fi.Size(), BytesPerRow: float64(fi.Size()) / float64(rows)}
	return m, saveManifest(workDir, m)
}

// value is field f (0-based) of channel ch at ts (epoch ms): a sensor-like
// reading with daily and yearly cycles and noise, rounded as devices send
// it. It is a pure function, so the blocks may be generated in any order.
func value(ch, f int, ts int64) float64 {
	const day, year = 86_400_000.0, 365.25 * 86_400_000.0
	local := float64(ts + 9*3_600_000) // the instance zone, Asia/Tokyo (no DST)
	d := math.Mod(local, day) / day    // 0 = midnight
	y := math.Mod(float64(ts), year) / year
	n := noise(ch, f, ts)
	off := float64(ch % 7)
	switch f {
	case 0: // temperature, °C
		return round(18+0.5*off+7*math.Sin(2*math.Pi*(y-0.3))+4*math.Sin(2*math.Pi*(d-0.375))+0.3*n, 1)
	case 1: // relative humidity, %
		return round(max(15, min(98, 60-10*math.Sin(2*math.Pi*(d-0.375))+8*math.Sin(2*math.Pi*(y-0.4))+2*n)), 1)
	case 2: // pressure, hPa
		return round(1013+6*math.Sin(2*math.Pi*float64(ts)/(5*day))+0.4*n, 1)
	case 3: // CO2, ppm: higher in office hours on weekdays
		hour := d * 24
		weekday := (int64(local/day) + 4) % 7 // 1970-01-01 was a Thursday
		v := 420 + 15*n
		if weekday >= 1 && weekday <= 5 && hour >= 9 && hour < 18 {
			v += 350 * math.Sin(math.Pi*(hour-9)/9)
		}
		return round(v, 0)
	default: // battery voltage, V: a 60-day discharge cycle
		cycle := math.Mod(float64(ts), 60*day) / (60 * day)
		return round(4.15-0.6*cycle+0.01*n, 2)
	}
}

// noise is a deterministic value in [-2, 2], triangular around 0: two
// outputs of a PCG seeded with the point's coordinates.
func noise(ch, f int, ts int64) float64 {
	var p rand.PCG
	p.Seed(uint64(ts), uint64(ch)<<8|uint64(f))
	a, b := p.Uint64(), p.Uint64()
	return (float64(a>>11)/(1<<53) + float64(b>>11)/(1<<53) - 1) * 2
}

func round(v float64, digits int) float64 {
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}
