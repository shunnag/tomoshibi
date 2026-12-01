// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// cpuAndMemory returns the CPU model and the installed memory in bytes
// where the system tells them (macOS sysctl, Linux /proc).
func cpuAndMemory() (string, int64) {
	switch runtime.GOOS {
	case "darwin":
		cpu, _ := exec.Command("sysctl", "-n", "machdep.cpu.brand_string").Output()
		mem, _ := exec.Command("sysctl", "-n", "hw.memsize").Output()
		n, _ := strconv.ParseInt(strings.TrimSpace(string(mem)), 10, 64)
		return strings.TrimSpace(string(cpu)), n
	case "linux":
		var cpu string
		var mem int64
		if f, err := os.Open("/proc/cpuinfo"); err == nil {
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				if k, v, ok := strings.Cut(sc.Text(), ":"); ok && strings.TrimSpace(k) == "model name" {
					cpu = strings.TrimSpace(v)
					break
				}
			}
			_ = f.Close()
		}
		if f, err := os.Open("/proc/meminfo"); err == nil {
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				if v, ok := strings.CutPrefix(sc.Text(), "MemTotal:"); ok {
					kib, _ := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "kB")), 10, 64)
					mem = kib * 1024
					break
				}
			}
			_ = f.Close()
		}
		return cpu, mem
	}
	return "", 0
}

// human formats a byte count with a binary unit.
func human(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func printSummary(w io.Writer, r *results) {
	mi := r.Machine
	fmt.Fprintf(w, "\nTomoshibi sizing: %s\n", r.Server)
	fmt.Fprintf(w, "machine: %s/%s, %s, %d CPUs, %s memory, %s\n", mi.OS, mi.Arch, mi.CPU, mi.CPUs, human(mi.MemBytes), mi.Go)
	fmt.Fprintf(w, "data: %d channels x %d points every %s\n", r.Channels, r.Points, r.Interval)
	if s := r.Seed; s != nil {
		fmt.Fprintf(w, "seed: %d rows in %.1f s (%.0f rows/s); database %s, %.1f bytes/row\n",
			s.Rows, s.Seconds, s.RowsPerSec, human(s.DBBytes), s.BytesPerRow)
	}
	row := func(name string, s *series) {
		if s == nil || s.Stats.N == 0 {
			return
		}
		st := s.Stats
		extra := ""
		if s.Items > 0 {
			extra = fmt.Sprintf("  %d items, %s", s.Items, human(int64(s.Bytes)))
		}
		fmt.Fprintf(w, "  %-44s n=%-3d p50 %8.1f  p95 %8.1f  max %8.1f ms%s\n", name, st.N, st.P50, st.P95, st.Max, extra)
	}
	fmt.Fprintln(w, "start until /healthz answers:")
	row("database in the OS cache", &r.StartWarm)
	row("database evicted from the OS cache", &r.StartCold)
	for _, rs := range r.Residency {
		if rs.EvictError != "" {
			fmt.Fprintf(w, "  eviction failed: %s\n", rs.EvictError)
			break
		}
	}
	if len(r.Residency) > 0 {
		fmt.Fprintf(w, "  resident share of the database before/after eviction (first run): %.2f / %.2f\n", r.Residency[0].Before, r.Residency[0].After)
	}
	for _, phase := range []struct {
		name string
		m    map[string]*series
	}{{"cold reads (first read after an evicted start, one channel each):", r.Cold}, {"warm reads:", r.Warm}} {
		fmt.Fprintln(w, phase.name)
		for _, k := range r.Kinds {
			if s := phase.m[k]; s != nil {
				row(s.Label, s)
			}
		}
	}
	if in := r.Ingest; in != nil {
		st := in.Latency.Stats
		fmt.Fprintf(w, "ingest: %d posts at %d/s over %d channels: p50 %.1f  p99 %.1f  max %.1f ms, %d errors %s\n",
			in.Posts, in.Rate, in.Channels, st.P50, st.P99, st.Max, in.Errors, in.FirstError)
		rl := in.ReadLatency
		fmt.Fprintf(w, "  meanwhile %d readers: %d reads (%.0f/s), p50 %.1f  p95 %.1f  max %.1f ms, %d errors\n",
			in.Readers, in.Reads, in.ReadsPerSec, rl.P50, rl.P95, rl.Max, in.ReadErrors)
	}
	if b := r.Backup; b != nil {
		fmt.Fprintf(w, "backup: %.1f s, archive %s (%.0f%% of the database %s), peak extra disk %s, reply cut: %v %s\n",
			b.Seconds, human(b.Bytes), 100*b.Ratio, human(b.DBBytes), human(b.PeakExtraBytes), b.ReplyCut, b.ReplyError)
	}
	mm := r.Memory
	fmt.Fprintf(w, "server memory (RSS): after start %s, after warm reads %s, after ingest %s, after backup %s, peak %s\n",
		human(mm.AfterStart), human(mm.AfterWarmReads), human(mm.AfterIngest), human(mm.AfterBackup), human(mm.Peak))
	fmt.Fprintf(w, "working directory: peak %s\n", human(r.PeakDir))
}
