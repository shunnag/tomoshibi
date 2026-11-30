// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package app composes the server: it opens the store, builds the services
// and returns one http.Handler (and a connection-level entry point for
// in-process tests). cmd/tomoshibi and the compatibility runner's in-process
// mode both use it, so that the vectors exercise exactly the shipped stack.
//
// Dispatch order (ADR 0001): a target whose path is /api/v2 or below (also
// behind leading slashes, wire.IsAPIPath) goes to the /api/v2 handlers
// before any http.ServeMux sees it (ServeMux would redirect while cleaning
// paths, SPEC T1); then GET /healthz; then /api/t1 (native API, M2);
// everything else is the SPA.
//
// Serve (TCP listeners) and ServeConn (in-process pipes) both run behind
// the wire layer: head repair, connection cap, lingering close.
//
// Owner rules: the orchestrator owns the composition; feature packages are
// wired in by their milestone. Dependency direction: app is the top of the
// internal graph (only cmd and compat-tests import it).
package app
