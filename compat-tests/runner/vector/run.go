// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package vector

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"sync"
	"time"
)

// ErrFixturesUnsupported is returned by Target.Prepare when the target cannot
// establish a vector's pre-state (e.g. a remote server in TCP mode).
var ErrFixturesUnsupported = errors.New("target cannot load pre-state")

// Target is the server under test.
type Target interface {
	// Prepare gives the target a fresh, empty server state and loads g,
	// which may be nil. It returns ErrFixturesUnsupported (possibly wrapped)
	// when g.NeedsState() and the target cannot load state. Finish is called
	// after every Prepare, also a failed one.
	Prepare(ctx context.Context, g *Given) error
	// Dial opens one client connection.
	Dial(ctx context.Context) (net.Conn, error)
	// Advance moves the server's fake clock forward.
	Advance(d time.Duration) error
	// Finish releases the state created by Prepare.
	Finish() error
}

// Outcome is the result class of one vector.
type Outcome string

// Outcomes.
const (
	Pass  Outcome = "PASS"
	Fail  Outcome = "FAIL"
	Skip  Outcome = "SKIP"
	XFail Outcome = "XFAIL" // an optional vector failed; does not fail the run
)

// Result is the outcome of one vector.
type Result struct {
	Vector   *Vector
	Outcome  Outcome
	Step     int // 1-based step that failed, 0 if none
	Messages []string
	Duration time.Duration
}

// Options tune a run.
type Options struct {
	// TransportOnly checks only the transport invariants (CheckTransport)
	// and runs stateful vectors without their pre-state.
	TransportOnly bool
	// Timeout bounds the wait for each response (default 10 s).
	Timeout time.Duration
}

// Run executes v against t.
func Run(ctx context.Context, v *Vector, t Target, opts Options) (res Result) {
	start := time.Now()
	res = Result{Vector: v, Outcome: Pass}
	defer func() {
		res.Duration = time.Since(start)
		if res.Outcome == Fail && v.Optional {
			res.Outcome = XFail
		}
	}()
	if opts.Timeout == 0 {
		opts.Timeout = 10 * time.Second
	}
	g := v.Given
	if opts.TransportOnly {
		g = nil
	}
	if err := t.Prepare(ctx, g); err != nil {
		_ = t.Finish() // release whatever Prepare created
		if errors.Is(err, ErrFixturesUnsupported) {
			res.Outcome, res.Messages = Skip, []string{err.Error()}
			return res
		}
		res.Outcome, res.Messages = Fail, []string{"prepare: " + err.Error()}
		return res
	}
	defer func() {
		if err := t.Finish(); err != nil && res.Outcome == Pass {
			res.Outcome, res.Messages = Fail, []string{"finish: " + err.Error()}
		}
	}()
	for i := range v.Steps {
		s := &v.Steps[i]
		if s.AdvanceMs != 0 {
			if err := t.Advance(time.Duration(s.AdvanceMs) * time.Millisecond); err != nil {
				return failed(res, i+1, "advance clock: "+err.Error())
			}
		}
		c, err := t.Dial(ctx)
		if err != nil {
			return failed(res, i+1, "dial: "+err.Error())
		}
		resp, err := Exchange(c, &s.Request, opts.Timeout)
		_ = c.Close()
		if err != nil {
			return failed(res, i+1, err.Error())
		}
		if msgs := Check(&s.Expect, resp, opts.TransportOnly); len(msgs) > 0 {
			res.Outcome, res.Step, res.Messages = Fail, i+1, msgs
			return res
		}
	}
	return res
}

func failed(res Result, step int, msg string) Result {
	res.Outcome, res.Step, res.Messages = Fail, step, []string{msg}
	return res
}

// Exchange sends the request of r over c (honouring segmentation, pauses and
// wait_for_continue) while concurrently collecting the response, then waits
// until the server closes the connection or timeout elapses.
func Exchange(c net.Conn, r *Request, timeout time.Duration) (*Response, error) {
	built, err := r.Build()
	if err != nil {
		return nil, err
	}
	segs, err := r.Segments(built)
	if err != nil {
		return nil, err
	}
	if r.WaitForContinue {
		// Head first, then the body once "100 Continue" arrived (or after 1 s).
		segs = []Segment{{Data: built.Head}, {Data: built.Body}}
	}
	col := newCollector(c, timeout)
	start := time.Now()
	_ = c.SetWriteDeadline(start.Add(timeout))
	for i, s := range segs {
		if _, werr := c.Write(s.Data); werr != nil {
			// The server may legitimately answer and close before reading
			// everything (413, 400); the response decides.
			break
		}
		if s.PauseAfterMs > 0 {
			time.Sleep(time.Duration(s.PauseAfterMs) * time.Millisecond)
		}
		if r.WaitForContinue && i == 0 {
			col.waitFor(continueRE, time.Second)
		}
	}
	raw, closed := col.wait()
	resp, perr := Parse(raw)
	if resp == nil {
		resp = &Response{Raw: raw}
	}
	resp.Closed = closed
	resp.Elapsed = time.Since(start)
	if perr != nil {
		return resp, fmt.Errorf("response: %w", perr)
	}
	return resp, nil
}

var continueRE = regexp.MustCompile(`^HTTP/1\.[01] 100 `)

type collector struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	done   chan struct{}
	closed bool
}

func newCollector(c net.Conn, timeout time.Duration) *collector {
	col := &collector{done: make(chan struct{})}
	_ = c.SetReadDeadline(time.Now().Add(timeout))
	go func() {
		defer close(col.done)
		p := make([]byte, 32*1024)
		for {
			n, err := c.Read(p)
			col.mu.Lock()
			col.buf.Write(p[:n])
			col.mu.Unlock()
			if err != nil {
				var ne net.Error
				col.mu.Lock()
				col.closed = errors.Is(err, io.EOF) || !errors.As(err, &ne) || !ne.Timeout()
				col.mu.Unlock()
				return
			}
		}
	}()
	return col
}

func (col *collector) waitFor(re *regexp.Regexp, d time.Duration) {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		col.mu.Lock()
		ok := re.Match(col.buf.Bytes())
		col.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-col.done:
			return
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (col *collector) wait() ([]byte, bool) {
	<-col.done
	col.mu.Lock()
	defer col.mu.Unlock()
	return append([]byte(nil), col.buf.Bytes()...), col.closed
}
