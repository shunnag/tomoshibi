// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package monitorsvc runs the receive and data monitors of SPEC 2.9 and
// 4.11 over a store: Service manages them for the native API (owners and
// administrators of a channel), Runner evaluates them. The rules,
// evaluation, latch and messages are the pure core in internal/monitor.
//
// Runner evaluates data monitors, and re-arms receive monitors, after
// every accepted ingest request that stored points (AfterIngest, called
// once the points are committed). The evaluation runs beside the request
// and the device reply waits for it at most EvalBound; it is serialised
// per channel with every other change of that channel's monitors. A
// scheduler checks the receive monitors at their due time and at least
// every monitor.CheckInterval (at most 60 s late). Fired events go to the
// notification outbox through Runner.Enqueue; delivery never runs on the
// ingest path.
//
// Dependency direction: imports monitor, notify, core (clock, settings,
// errors), store (interfaces), config and domain; never api, wire or a
// store engine.
package monitorsvc
