// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package wire owns the bytes of /api/v2 (DESIGN 8, ADR 0001): listeners,
// the request-head repair in front of net/http, dispatch of /api/v2 targets
// before any http.ServeMux, the net/http adapter that calls the pure
// handlers of internal/compat, lingering close, deadlines and the connection
// cap.
//
// M0 state: only the baseline adapter (HTTPHandler) exists, so that the
// skeleton server answers /api/v2 with correct framing. Milestone M1 work
// packages W1 (request-head repair listener, pipe tests, fuzzing) and W2
// (listeners, deadlines, connection cap, lingering close) own and may
// rewrite this package following ADR 0001.
//
// Dependency direction: wire imports compat (types and handlers) and the
// standard library; it never imports api, webui or a store.
package wire
