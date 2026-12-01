// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Command sizing measures Tomoshibi at the scale of one ordinary company
// (the load model of the design: about 200 channels, 20 to 100 million rows
// a year). It seeds a fresh data directory through the store API, starts
// the real server binary on it and measures over HTTP: the start-up time,
// device and chart reads with warm and cold caches, single-point ingest
// while reads run, an admin backup and the memory of the server process.
// See README.md in this directory.
//
// It is a developer tool and not one of the commands of the shipped binary:
//
//	make build
//	go run ./bench/sizing -dir /tmp/tomoshibi-sizing -json /tmp/sizing.json
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"
)

// markerName marks a directory made by this tool; only such a directory is
// ever removed.
const markerName = ".tomoshibi-sizing"

type config struct {
	dir          string
	bin          string
	channels     int
	points       int
	interval     time.Duration
	block        int
	startRuns    int
	coldRuns     int
	warmChannels int
	warmReps     int
	ingestRate   int
	ingestFor    time.Duration
	readers      int
	maxBytes     int64
	keep         bool
	reuse        bool
	jsonOut      string
}

func parseFlags() config {
	var c config
	flag.StringVar(&c.dir, "dir", filepath.Join(os.TempDir(), "tomoshibi-sizing"), "working directory (data directory, logs); created, and removed at the end unless -keep")
	flag.StringVar(&c.bin, "bin", "bin/tomoshibi", "server binary to measure (make build)")
	flag.IntVar(&c.channels, "channels", 200, "channels to seed")
	flag.IntVar(&c.points, "points", 100_000, "points per channel")
	flag.DurationVar(&c.interval, "interval", 5*time.Minute, "time between the points of a channel")
	flag.IntVar(&c.block, "block", 288, "points of one channel per store ingest while seeding (channels are interleaved in time)")
	flag.IntVar(&c.startRuns, "start-runs", 5, "server starts with the database in the OS cache")
	flag.IntVar(&c.coldRuns, "cold-runs", 10, "server starts after the database was evicted from the OS cache, each with first reads")
	flag.IntVar(&c.warmChannels, "warm-channels", 20, "channels the warm reads rotate over")
	flag.IntVar(&c.warmReps, "warm-reps", 3, "warm passes over the warm channels per read kind")
	flag.IntVar(&c.ingestRate, "ingest-rate", 20, "single-point posts per second during the ingest phase")
	flag.DurationVar(&c.ingestFor, "ingest-for", time.Minute, "length of the ingest phase")
	flag.IntVar(&c.readers, "readers", 4, "readers that read without pause during the ingest phase")
	flag.Int64Var(&c.maxBytes, "max-bytes", 8<<30, "abort when the working directory grows beyond this many bytes")
	flag.BoolVar(&c.keep, "keep", false, "keep the working directory at the end")
	flag.BoolVar(&c.reuse, "reuse", false, "measure an existing seeded working directory (kept with -keep) instead of seeding")
	flag.StringVar(&c.jsonOut, "json", "", "write every sample and summary as JSON to this file (outside -dir)")
	flag.Parse()
	return c
}

func main() {
	cfg := parseFlags()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	res, err := run(ctx, cfg)
	if res != nil {
		printSummary(os.Stdout, res)
		if cfg.jsonOut != "" {
			if b, jerr := json.MarshalIndent(res, "", "  "); jerr == nil {
				if werr := os.WriteFile(cfg.jsonOut, append(b, '\n'), 0o644); werr != nil {
					fmt.Fprintln(os.Stderr, "sizing: write results:", werr)
				}
			}
		}
	}
	if !cfg.keep {
		if removed, rerr := removeWorkDir(cfg.dir); rerr != nil {
			fmt.Fprintln(os.Stderr, "sizing: remove working directory:", rerr)
		} else if removed {
			fmt.Fprintln(os.Stderr, "sizing: removed", cfg.dir)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "sizing:", err)
		stop()
		os.Exit(1)
	}
}

// prepareWorkDir creates dir with its marker. A directory left by an
// earlier run (marker present) is emptied unless reuse; any other
// non-empty directory is refused.
func prepareWorkDir(dir string, reuse bool) error {
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case len(entries) == 0:
	default:
		if _, err := os.Stat(filepath.Join(dir, markerName)); err != nil {
			return fmt.Errorf("%s is not empty and was not made by this tool", dir)
		}
		if reuse {
			return nil
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	if reuse {
		return fmt.Errorf("-reuse: %s holds no earlier run", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, markerName), []byte("working directory of bench/sizing; safe to delete\n"), 0o600)
}

// removeWorkDir removes dir when it carries the marker of this tool and
// reports whether it did; a missing dir is not an error.
func removeWorkDir(dir string) (bool, error) {
	if _, err := os.Stat(filepath.Join(dir, markerName)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if _, derr := os.Stat(dir); errors.Is(derr, fs.ErrNotExist) {
				return false, nil
			}
			return false, fmt.Errorf("%s has no marker %s; not removed", dir, markerName)
		}
		return false, err
	}
	return true, os.RemoveAll(dir)
}

// dirSize returns the bytes of the regular files below dir; files that
// vanish during the walk are skipped.
func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// guardDisk samples the size of dir twice a second, keeps the peak in peak
// and cancels the run when it exceeds limit.
func guardDisk(ctx context.Context, cancel context.CancelCauseFunc, dir string, limit int64, peak *atomic.Int64) {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n := dirSize(dir)
			if n > peak.Load() {
				peak.Store(n)
			}
			if n > limit {
				cancel(fmt.Errorf("working directory holds %d bytes, more than -max-bytes %d", n, limit))
				return
			}
		}
	}
}
