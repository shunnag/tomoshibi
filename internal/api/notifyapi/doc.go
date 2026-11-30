// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package notifyapi serves notification targets, the test button and the
// delivery log of /api/t1 (DESIGN 10.2 group Notifications). Parameters are
// never returned in full. Milestone M4 (N3).
//
// Dependency direction: imports api/httpx, notifysvc, core, domain.
package notifyapi
