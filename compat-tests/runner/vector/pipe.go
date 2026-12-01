// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package vector

import (
	"io"
	"net"
	"os"
	"sync"
	"time"
)

// Pipe returns the two ends of an in-memory connection that, unlike
// net.Pipe, buffers writes, supports read deadlines and a half-close
// (CloseWrite), so that a server's "close the write side, then drain"
// sequence reaches the client as an immediate EOF. The in-process runner
// uses it; it opens no socket.
func Pipe() (client, server net.Conn) {
	a, b := newHalf(), newHalf()
	return &pipeConn{r: a, w: b, local: addr("client"), remote: addr("server")},
		&pipeConn{r: b, w: a, local: addr("server"), remote: addr("client")}
}

type addr string

func (a addr) Network() string { return "pipe" }
func (a addr) String() string  { return string(a) }

// half is one direction of the pipe.
type half struct {
	mu       sync.Mutex
	cond     *sync.Cond
	buf      []byte
	eof      bool // writer closed its side
	gone     bool // reader closed: writes fail
	deadline time.Time
	timer    *time.Timer
}

func newHalf() *half {
	h := &half{}
	h.cond = sync.NewCond(&h.mu)
	return h
}

func (h *half) read(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for len(h.buf) == 0 {
		switch {
		case h.gone:
			return 0, io.ErrClosedPipe
		case h.eof:
			return 0, io.EOF
		case !h.deadline.IsZero() && !time.Now().Before(h.deadline):
			return 0, os.ErrDeadlineExceeded
		}
		h.cond.Wait()
	}
	n := copy(p, h.buf)
	h.buf = h.buf[n:]
	return n, nil
}

func (h *half) write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.eof || h.gone {
		return 0, io.ErrClosedPipe
	}
	h.buf = append(h.buf, p...)
	h.cond.Broadcast()
	return len(p), nil
}

func (h *half) setDeadline(t time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.deadline = t
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if !t.IsZero() {
		h.timer = time.AfterFunc(time.Until(t), func() {
			h.mu.Lock()
			h.cond.Broadcast()
			h.mu.Unlock()
		})
	}
	h.cond.Broadcast()
}

func (h *half) close(gone bool) {
	h.mu.Lock()
	if gone {
		h.gone = true
	} else {
		h.eof = true
	}
	h.cond.Broadcast()
	h.mu.Unlock()
}

type pipeConn struct {
	r, w          *half
	local, remote net.Addr
}

func (c *pipeConn) Read(p []byte) (int, error)  { return c.r.read(p) }
func (c *pipeConn) Write(p []byte) (int, error) { return c.w.write(p) }

// CloseWrite half-closes the connection: the peer reads EOF.
func (c *pipeConn) CloseWrite() error {
	c.w.close(false)
	return nil
}

// Close closes both directions.
func (c *pipeConn) Close() error {
	c.w.close(false)
	c.r.close(true)
	return nil
}

func (c *pipeConn) LocalAddr() net.Addr  { return c.local }
func (c *pipeConn) RemoteAddr() net.Addr { return c.remote }

func (c *pipeConn) SetDeadline(t time.Time) error {
	c.r.setDeadline(t)
	return nil
}

func (c *pipeConn) SetReadDeadline(t time.Time) error {
	c.r.setDeadline(t)
	return nil
}

// SetWriteDeadline is a no-op: writes never block.
func (c *pipeConn) SetWriteDeadline(t time.Time) error { return nil }
