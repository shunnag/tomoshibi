// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Command runner replays the compatibility vectors (docs/dev/vectors.md)
// and prints a PASS/FAIL table.
//
//	go run ./compat-tests/runner                       in-process mode (no socket)
//	go run ./compat-tests/runner -addr 127.0.0.1:8080  TCP mode against a running server
//	go run ./compat-tests/runner -tls                  in-process over TLS (self-signed certificate)
//
// In-process mode builds the real server stack (internal/app) on a fresh
// temporary data directory per vector, loads the vector's pre-state through
// the store and a controllable clock, and talks to it over an in-memory
// pipe. TCP mode cannot load pre-state: stateful vectors are skipped unless
// -transport-only is given, which runs every request and checks only the
// transport invariants of SPEC 1.1.
//
// With -tls every connection is TLS: in-process, the server side is the
// TLS connection of the self-signed mode (internal/tlsx) under the same
// wire layer as the HTTPS listener; in TCP mode the runner dials TLS. The
// runner does not verify the certificate (this flag is for testing only).
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	_ "time/tzdata"

	"github.com/shunnag/tomoshibi/compat-tests/runner/vector"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("runner", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("vectors", "compat-tests/vectors", "directory with vector files")
	addr := fs.String("addr", "", "TCP mode: host:port of a running server (default: in-process)")
	only := fs.String("run", "", "regular expression selecting vector ids")
	transportOnly := fs.Bool("transport-only", false, "check only the transport invariants; ignore pre-state")
	allowFail := fs.Bool("allow-fail", false, "exit 0 even when vectors fail (exploration only; make vectors and CI are strict)")
	parallel := fs.Int("parallel", runtime.GOMAXPROCS(0), "vectors run concurrently (in-process mode)")
	timeout := fs.Duration("timeout", 10*time.Second, "wait for each response")
	verbose := fs.Bool("v", false, "print every failure message")
	useTLS := fs.Bool("tls", false, "talk TLS (in-process: self-signed listener; the certificate is not verified, testing only)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	vs, err := vector.LoadDir(*dir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if *only != "" {
		re, err := regexp.Compile(*only)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		var sel []*vector.Vector
		for _, v := range vs {
			if re.MatchString(v.ID) {
				sel = append(sel, v)
			}
		}
		vs = sel
	}
	mode := "in-process"
	newTarget := func() vector.Target { return newInProcess(*useTLS) }
	if *addr != "" {
		mode = "tcp " + *addr
		newTarget = func() vector.Target { return tcpTarget{addr: *addr, tls: *useTLS} }
		*parallel = 1
	}
	if *useTLS {
		mode += ", TLS"
	}
	opts := vector.Options{TransportOnly: *transportOnly, Timeout: *timeout}
	results := make([]vector.Result, len(vs))
	sem := make(chan struct{}, max(1, *parallel))
	var wg sync.WaitGroup
	start := time.Now()
	for i, v := range vs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = vector.Run(context.Background(), v, newTarget(), opts)
		}()
	}
	wg.Wait()
	sort.SliceStable(results, func(i, j int) bool { return results[i].Vector.ID < results[j].Vector.ID })

	fmt.Fprintf(stdout, "Tomoshibi compatibility vectors (%s, %d vectors, %s)\n\n", mode, len(vs), time.Since(start).Round(time.Millisecond))
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "RESULT\tVECTOR\tSTEP\tDETAIL")
	counts := map[vector.Outcome]int{}
	for _, r := range results {
		counts[r.Outcome]++
		step, detail := "", ""
		if r.Step > 0 {
			step = fmt.Sprint(r.Step)
		}
		if len(r.Messages) > 0 {
			detail = firstLine(r.Messages[0], 110)
			if len(r.Messages) > 1 {
				detail += fmt.Sprintf(" (+%d more)", len(r.Messages)-1)
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Outcome, r.Vector.ID, step, detail)
	}
	_ = tw.Flush()
	fmt.Fprintf(stdout, "\nPASS %d  FAIL %d  XFAIL %d  SKIP %d\n", counts[vector.Pass], counts[vector.Fail], counts[vector.XFail], counts[vector.Skip])
	if *verbose {
		for _, r := range results {
			if r.Outcome == vector.Fail || r.Outcome == vector.XFail {
				fmt.Fprintf(stdout, "\n%s %s (%s) step %d:\n", r.Outcome, r.Vector.ID, r.Vector.File, r.Step)
				for _, m := range r.Messages {
					fmt.Fprintf(stdout, "  - %s\n", m)
				}
			}
		}
	}
	if counts[vector.Fail] > 0 && !*allowFail {
		return 1
	}
	return 0
}

func firstLine(s string, n int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > n {
		s = s[:n] + "..."
	}
	return s
}
