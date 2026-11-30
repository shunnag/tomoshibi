// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package compat implements the class-K routes of /api/v2 (DESIGN 8.1, SPEC
// section 1) as pure functions: a Request (already read from the wire)
// goes in, a Response (status, content type, body) comes out. Handlers do no
// network I/O; they parse, call the core.Device service and encode.
//
// Sub-packages: jsnum (ECMAScript number printing), qsform (query strings
// and bracket forms), tsparse (timestamp grammar of C1-C11) and encode
// (ordered JSON encoders). They are leaves: pure, no I/O, standard library
// and domain only.
//
// M0 state: the request/response types, the route table and Match, the
// fixed responses (errors, OPTIONS) and the dispatcher are implemented; the
// handler bodies return 501 until milestone M1 (work package W7).
//
// Dependency direction: compat imports core (interfaces and types), domain,
// config and its sub-packages. It never imports wire, api, webui or a store.
// Owner rules: one implementer at a time; the vectors under
// compat-tests/vectors are the acceptance test and are never edited to pass.
package compat
