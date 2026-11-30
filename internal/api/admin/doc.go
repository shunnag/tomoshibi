// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package admin serves the administrator endpoints of /api/t1: users,
// invitations, runtime settings (pinned values read-only), channel and
// board import with chosen ids (SPEC 2.11), system information, backups and
// the SMTP test. Admin listings never contain user keys (S-10). Milestone M2
// (A7). Deferred: the unclaimed-devices (adopt) list and the audit log.
//
// Dependency direction: imports api/httpx, core, importer, backup, config, domain.
package admin
