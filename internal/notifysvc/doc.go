// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package notifysvc manages notification targets and delivers
// notifications (SPEC 2.8, 4.11; DESIGN 13.2, 13.3).
//
// Service is the target management of the native API: targets belong to
// one account (administrators may manage any), their parameters (webhook
// URL, address, token) are encrypted at rest with a key derived from the
// instance secret and are never returned in full; the test action delivers
// a fixed message at once and reports the remote result.
//
// Worker delivers the persistent outbox: three attempts with backoff
// (notify.RetryPolicy), at most one dispatch per target every ten seconds
// (notify.ReadyAt), HTTP requests through notify.PinnedTransport (DNS
// resolved once, the connection pinned to a checked address, no
// redirects, 10 s, 64 KiB) and e-mail through mailer.Mailer. Logs never
// contain target parameters.
//
// Dependency direction: imports notify and its subpackages, mailer, core
// (clock, settings, errors), auth (the throttled error), store
// (interfaces), config and domain; never api, wire or a store engine.
package notifysvc
