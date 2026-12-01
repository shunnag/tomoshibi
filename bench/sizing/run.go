// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

type residency struct {
	Before     float64 `json:"before"` // share of database pages in the OS cache before eviction (-1 = unknown)
	After      float64 `json:"after"`
	EvictError string  `json:"evictError,omitempty"`
}

type memory struct {
	AfterStart     int64 `json:"afterStartBytes"`
	AfterWarmReads int64 `json:"afterWarmReadsBytes"`
	AfterIngest    int64 `json:"afterIngestBytes"`
	AfterBackup    int64 `json:"afterBackupBytes"`
	Peak           int64 `json:"peakBytes"` // largest resident set of the measured run (getrusage)
}

type results struct {
	Machine   machineInfo        `json:"machine"`
	Server    string             `json:"server"`
	Started   time.Time          `json:"started"`
	Channels  int                `json:"channels"`
	Points    int                `json:"pointsPerChannel"`
	Interval  string             `json:"interval"`
	Seed      *seedResult        `json:"seed"`
	StartWarm series             `json:"startWarmCache"` // process start to the first 200 of /healthz
	StartCold series             `json:"startColdCache"`
	Residency []residency        `json:"coldResidency"`
	Kinds     []string           `json:"kinds"`
	Cold      map[string]*series `json:"cold"` // one first read per kind and cold run, each on a channel not read before
	Warm      map[string]*series `json:"warm"`
	Ingest    *ingestResult      `json:"ingest"`
	Backup    *backupResult      `json:"backup"`
	Memory    memory             `json:"memory"`
	DBBytes   int64              `json:"dbBytesAtEnd"`
	PeakDir   int64              `json:"peakWorkDirBytes"`
}

func run(parent context.Context, cfg config) (_ *results, err error) {
	if err := prepareWorkDir(cfg.dir, cfg.reuse); err != nil {
		return nil, err
	}
	bin, err := filepath.Abs(cfg.bin)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(bin); err != nil {
		return nil, fmt.Errorf("server binary: %w (run make build)", err)
	}
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	var peak atomic.Int64
	go guardDisk(ctx, cancel, cfg.dir, cfg.maxBytes, &peak)
	res := &results{Machine: machine(), Server: binVersion(bin), Started: time.Now().UTC().Truncate(time.Second),
		Cold: map[string]*series{}, Warm: map[string]*series{}}
	defer func() {
		res.PeakDir = max(peak.Load(), dirSize(cfg.dir))
		if err == nil && ctx.Err() != nil {
			err = context.Cause(ctx)
		}
	}()
	dataDir := filepath.Join(cfg.dir, "data")
	dbPath := filepath.Join(dataDir, sqlite.FileName)
	logPath := filepath.Join(cfg.dir, "server.log")

	var m manifest
	if cfg.reuse {
		if m, err = loadManifest(cfg.dir); err != nil {
			return res, err
		}
	} else {
		logf("seeding %d channels x %d points into %s", cfg.channels, cfg.points, dataDir)
		if m, err = seed(ctx, cfg, cfg.dir, dataDir); err != nil {
			return res, err
		}
		logf("seeded %d rows in %.1f s (%.0f rows/s); database %s (%.1f bytes/row)", m.Seed.Rows, m.Seed.Seconds,
			m.Seed.RowsPerSec, human(m.Seed.DBBytes), m.Seed.BytesPerRow)
	}
	res.Seed, res.Channels, res.Points, res.Interval = m.Seed, len(m.Channels), m.Points, m.Interval
	kinds := readKinds(m)
	for _, k := range kinds {
		res.Kinds = append(res.Kinds, k.Key)
	}
	nCold := cfg.coldRuns * len(kinds)
	if len(m.Channels) < nCold+cfg.warmChannels+1 {
		return res, fmt.Errorf("%d channels are too few: %d cold runs need %d, the warm reads %d, and the ingest at least 1",
			len(m.Channels), cfg.coldRuns, nCold, cfg.warmChannels)
	}
	cold := m.Channels[:nCold]
	warm := m.Channels[nCold : nCold+cfg.warmChannels]
	var ingest []int
	for i := nCold + cfg.warmChannels; i < len(m.Channels); i++ {
		ingest = append(ingest, i)
	}

	var cur *server
	defer func() {
		if cur != nil {
			cur.stop()
		}
	}()
	start := func() (*clients, error) {
		s, err := startServer(ctx, bin, dataDir, logPath)
		if err != nil {
			return nil, err
		}
		cur = s
		return newClients(s.base), nil
	}
	stop := func() int64 {
		p := cur.stop()
		cur = nil
		return p
	}

	// 1. Starts with the database in the OS cache; the first one also
	// creates the default charts (first view of each default board).
	for i := range max(1, cfg.startRuns) {
		cl, err := start()
		if err != nil {
			return res, err
		}
		res.StartWarm.add(cur.ready)
		if i == 0 {
			if err := cl.login(ctx, m.Owners...); err != nil {
				return res, err
			}
			if err := prepareCharts(ctx, cl, &m); err != nil {
				return res, err
			}
			if err := saveManifest(cfg.dir, m); err != nil {
				return res, err
			}
		}
		stop()
	}
	logf("warm-cache starts: p50 %.0f ms", res.StartWarm.Stats.P50)

	// 2. Cold runs: evict the database from the OS cache, start, read once
	// per kind, each on a channel that no earlier run has read.
	for r := range cfg.coldRuns {
		rs := residency{Before: residentFraction(dbPath)}
		for _, p := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
			if err := evict(p); err != nil && rs.EvictError == "" {
				rs.EvictError = err.Error()
			}
		}
		rs.After = residentFraction(dbPath)
		res.Residency = append(res.Residency, rs)
		cl, err := start()
		if err != nil {
			return res, err
		}
		res.StartCold.add(cur.ready)
		if err := cl.login(ctx, m.Owners...); err != nil {
			return res, err
		}
		for k, kind := range kinds {
			if err := cl.record(ctx, res.Cold, kind, cold[r*len(kinds)+k]); err != nil {
				return res, err
			}
		}
		stop()
	}
	logf("cold runs done: start p50 %.0f ms", res.StartCold.Stats.P50)

	// 3. Warm reads: one pass to load the pages, then cfg.warmReps passes.
	cl, err := start()
	if err != nil {
		return res, err
	}
	res.Memory.AfterStart = cur.rss()
	if err := cl.login(ctx, append([]string{m.Admin}, m.Owners...)...); err != nil {
		return res, err
	}
	discard := map[string]*series{}
	for _, kind := range kinds {
		for _, c := range warm {
			if err := cl.record(ctx, discard, kind, c); err != nil {
				return res, err
			}
		}
	}
	for _, kind := range kinds {
		for range cfg.warmReps {
			for _, c := range warm {
				if err := cl.record(ctx, res.Warm, kind, c); err != nil {
					return res, err
				}
			}
		}
	}
	res.Memory.AfterWarmReads = cur.rss()
	logf("warm reads done")

	// 4. Single-point ingest while readers read without pause.
	logf("ingest: %d posts/s for %v with %d readers", cfg.ingestRate, cfg.ingestFor, cfg.readers)
	ir := ingestUnderReads(ctx, cfg, cl, m, kinds, ingest, warm)
	res.Ingest = &ir
	res.Memory.AfterIngest = cur.rss()
	if ctx.Err() != nil {
		return res, context.Cause(ctx)
	}

	// 5. Admin backup.
	logf("backup")
	br, err := runBackup(ctx, cl, m.Admin, cfg.dir, dbPath)
	res.Backup = &br
	if err != nil {
		return res, err
	}
	res.Memory.AfterBackup = cur.rss()
	res.Memory.Peak = stop()
	if fi, err := os.Stat(dbPath); err == nil {
		res.DBBytes = fi.Size()
	}
	return res, nil
}

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "sizing: %s %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(format, args...))
}

type machineInfo struct {
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	CPUs     int    `json:"cpus"`
	CPU      string `json:"cpu,omitempty"`
	MemBytes int64  `json:"memBytes,omitempty"`
	Go       string `json:"go"`
}

func machine() machineInfo {
	mi := machineInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU(), Go: runtime.Version()}
	mi.CPU, mi.MemBytes = cpuAndMemory()
	return mi
}
