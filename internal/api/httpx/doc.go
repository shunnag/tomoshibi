// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package httpx holds the shared plumbing of /api/t1: RFC 9457 problem
// documents, request decoding with size limits, the CSRF and Origin checks
// of DESIGN 11.2 (server.public_url or the request's own origin), session
// resolution to a domain.Actor, and response helpers. Milestone M2 (A2).
// Server-sent events are deferred (the UI polls with after_seq).
//
// Dependency direction: imports auth, domain, core (errors and interfaces)
// and store (its contract errors, e.g. *store.QuotaError, which core
// passes through).
package httpx
