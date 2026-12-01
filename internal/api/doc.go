// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package api is the root of the native API /api/t1 used by the SPA
// (DESIGN 10.2), described by api/openapi.yaml (OpenAPI 3.1, the frozen
// contract). One sub-package per resource group so that each has one owner:
// httpx (problem+json, CSRF/origin checks, JSON helpers, session middleware),
// account, channels, boards, monitors, notifyapi, admin.
//
// Conventions: JSON; ids are numbers; timestamps ISO-8601 UTC with
// milliseconds; errors are RFC 9457 problem documents with a stable "code";
// quota errors are 409 {"code":"quota_exceeded","limit":..,"max":..};
// PATCH merges; session cookie only; state-changing calls need the header
// X-Tomoshibi-Request: 1, a JSON content type and a same-origin Origin.
// No CORS headers.
//
// Milestones M2 (A2-A4, A7) and M4 (N3). Dependency direction: api
// sub-packages import core, auth, domain and httpx; never wire, compat or a
// store engine.
package api
