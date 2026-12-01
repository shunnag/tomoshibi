// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package apispec embeds api/openapi.yaml, the contract of the native API
// /api/t1 (DESIGN 10.2), so that the server can serve it and tests can
// validate requests and responses against it (kin-openapi, test-only).
//
// Owner rules: the orchestrator owns openapi.yaml; it is frozen per
// milestone. Dependency direction: standard library only.
package apispec
