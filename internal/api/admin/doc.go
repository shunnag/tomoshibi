// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package admin serves the administrator endpoints of /api/t1: users
// (list, create, change, delete; the last active administrator is kept),
// password-reset and invitation links, runtime settings (validated by the
// registry, secrets sealed, bootstrap values read-only), the SMTP test,
// system information, backups and the channel import with chosen ids and
// keys (SPEC 2.11). Admin listings never contain user keys (S-10). Every
// route answers 401 without a session and 403 to non-administrators.
//
// Deferred: GET /admin/channels, the board import, the unclaimed-devices
// (adopt) list and the audit log.
//
// Dependency direction: imports api/httpx, auth, backup, config, core,
// domain, importer, mailer, store.
package admin
