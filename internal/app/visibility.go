// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/limit"
)

// errorLog receives net/http's server error log (accept errors such as
// running out of file descriptors, TLS handshake failures, malformed
// requests) and writes it at Warn, at most one line per kind of message
// and minute, with the number of lines held back.
type errorLog struct {
	log     *slog.Logger
	sampler limit.Sampler
}

func (e *errorLog) Write(p []byte) (int, error) {
	msg := strings.TrimSpace(string(p))
	if ok, n := e.sampler.Allow(messageKind(msg), time.Now()); ok {
		e.log.Warn("http server: "+msg, "suppressed", n)
	}
	return len(p), nil
}

// messageKind is the first three words of a net/http log line ("http:
// Accept error:", "http: TLS handshake"), which name the kind without the
// addresses that follow.
func messageKind(msg string) string {
	f := strings.Fields(msg)
	return strings.Join(f[:min(len(f), 3)], " ")
}

// recoverPanics logs a panic of h at Error with its stack and closes the
// connection without an answer (net/http would otherwise log it only to
// its error log). http.ErrAbortHandler, the deliberate silent close, is
// passed on unchanged.
func recoverPanics(log *slog.Logger, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v)
			}
			log.Error("panic while serving a request; connection closed", "panic", fmt.Sprint(v),
				"method", r.Method, "path", r.URL.Path, "stack", string(debug.Stack()))
			panic(http.ErrAbortHandler)
		}()
		h.ServeHTTP(w, r)
	})
}
