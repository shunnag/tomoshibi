// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
)

// Result line protocol shared by every harness (compat-tests/lab/README.md):
// lines of standard output that start with LinePrefix carry one JSON
// object, either a plan or a result.
const LinePrefix = "@@LAB "

// Outcomes of a scenario.
const (
	Pass  = "PASS"
	Fail  = "FAIL"
	Skip  = "SKIP"
	Error = "ERROR" // the lab itself failed: build, DNS, connect, timeout, crash
	XFail = "XFAIL" // an optional scenario failed (best-effort behaviour, e.g. SPEC T12a)
)

type labLine struct {
	Client   string   `json:"client"`
	Version  string   `json:"version"`
	Plan     []string `json:"plan"`
	Scenario string   `json:"scenario"`
	Result   string   `json:"result"`
	HTTP     int      `json:"http"`
	Ms       *int64   `json:"ms"`
	Detail   string   `json:"detail"`
	// Optional marks a scenario of best-effort behaviour: FAIL becomes XFAIL.
	Optional bool `json:"optional"`
}

type row struct {
	client, version, scenario, result, detail string
	http                                      int
	ms                                        *int64
}

func cmdReport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	allow501 := fs.Bool("allow-501", false, "a FAIL whose server status was 501 does not fail the run (handlers not implemented yet)")
	expect := fs.String("expect", "", "comma-separated client names that must have reported")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var in []io.Reader
	for _, name := range fs.Args() {
		f, err := os.Open(name)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		defer func() { _ = f.Close() }()
		in = append(in, f)
	}
	var expected []string
	if *expect != "" {
		expected = strings.Split(*expect, ",")
	}
	rows, err := collect(io.MultiReader(withNewlines(in)...), expected)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	return printReport(stdout, rows, *allow501)
}

// withNewlines makes sure the last line of one file does not run into the
// first line of the next.
func withNewlines(in []io.Reader) []io.Reader {
	var out []io.Reader
	for _, r := range in {
		out = append(out, r, strings.NewReader("\n"))
	}
	return out
}

// collect reads result lines; planned scenarios without a result and
// expected clients without any line become ERROR rows.
func collect(r io.Reader, expected []string) ([]row, error) {
	var rows []row
	plans := map[string][]string{}
	versions := map[string]string{}
	var order []string
	seen := map[string]bool{}
	done := map[string]bool{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		i := strings.Index(line, LinePrefix)
		if i < 0 {
			continue
		}
		var l labLine
		if err := json.Unmarshal([]byte(line[i+len(LinePrefix):]), &l); err != nil {
			rows = append(rows, row{client: "?", scenario: "?", result: Error, detail: "unreadable result line: " + clip(line, 120)})
			continue
		}
		if !seen[l.Client] {
			seen[l.Client] = true
			order = append(order, l.Client)
		}
		if l.Version != "" {
			versions[l.Client] = l.Version
		}
		if l.Plan != nil {
			plans[l.Client] = append(plans[l.Client], l.Plan...)
			continue
		}
		switch l.Result {
		case Pass, Fail, Skip, Error:
		default:
			l.Detail = fmt.Sprintf("unknown result %q; %s", l.Result, l.Detail)
			l.Result = Error
		}
		if l.Optional && l.Result == Fail {
			l.Result = XFail
		}
		done[l.Client+"\x00"+l.Scenario] = true
		rows = append(rows, row{client: l.Client, version: l.Version, scenario: l.Scenario, result: l.Result,
			http: l.HTTP, ms: l.Ms, detail: l.Detail})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for _, c := range order {
		for _, s := range plans[c] {
			if !done[c+"\x00"+s] {
				rows = append(rows, row{client: c, version: versions[c], scenario: s, result: Error,
					detail: "planned but no result (harness stopped early?)"})
			}
		}
	}
	for _, c := range expected {
		if c != "" && !seen[c] {
			rows = append(rows, row{client: c, scenario: "(run)", result: Error, detail: "no result lines at all"})
		}
	}
	// Group by client in first-seen order, keeping each client's row order.
	rank := map[string]int{}
	for _, c := range append(order, expected...) {
		if _, ok := rank[c]; !ok {
			rank[c] = len(rank)
		}
	}
	key := func(c string) int {
		if k, ok := rank[c]; ok {
			return k
		}
		return len(rank)
	}
	sort.SliceStable(rows, func(i, j int) bool { return key(rows[i].client) < key(rows[j].client) })
	return rows, nil
}

// printReport prints the table and returns the exit status: 1 when any row
// is ERROR, or FAIL unless allow501 and the failing status was 501.
func printReport(w io.Writer, rows []row, allow501 bool) int {
	clients := map[string]bool{}
	for _, r := range rows {
		clients[r.client] = true
	}
	fmt.Fprintf(w, "Tomoshibi client lab (DESIGN 19.1 layer 3): %d clients, %d scenarios\n\n", len(clients), len(rows))
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "CLIENT\tVERSION\tSCENARIO\tRESULT\tHTTP\tMS\tDETAIL")
	counts := map[string]int{}
	fail501, failOther := 0, 0
	for _, r := range rows {
		counts[r.result]++
		if r.result == Fail {
			if r.http == 501 {
				fail501++
			} else {
				failOther++
			}
		}
		httpCol, msCol := "-", "-"
		if r.http != 0 {
			httpCol = fmt.Sprint(r.http)
		}
		if r.ms != nil && *r.ms >= 0 {
			msCol = fmt.Sprint(*r.ms)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.client, clip(r.version, 36), r.scenario, r.result, httpCol, msCol,
			clip(r.detail, 140))
	}
	_ = tw.Flush()
	fmt.Fprintf(w, "\nPASS %d  FAIL %d (HTTP 501: %d, other: %d)  XFAIL %d  SKIP %d  ERROR %d\n",
		counts[Pass], counts[Fail], fail501, failOther, counts[XFail], counts[Skip], counts[Error])
	status := 0
	switch {
	case counts[Error] > 0:
		fmt.Fprintln(w, "ERROR rows mean the lab itself did not work (build, network, harness); see the logs.")
		status = 1
	case failOther > 0:
		status = 1
	case fail501 > 0 && !allow501:
		status = 1
	}
	if fail501 > 0 && allow501 {
		fmt.Fprintln(w, "FAIL rows with HTTP 501 are tolerated (-allow-501): the /api/v2 handlers answer 501 until milestone M1 implements them.")
	}
	return status
}

func clip(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}
