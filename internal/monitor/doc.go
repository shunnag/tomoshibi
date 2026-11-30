// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package monitor runs the receive monitor and the data monitor (SPEC 2.9,
// 4.11, C-24): a checker tick of 30 s for receive monitors, evaluation after
// every accepted ingest for data rules, the latch state machine, and
// enqueuing of notifications. Engine state lives in the monitors table.
// Milestone M4 (N1), tested with a fake clock.
//
// Dependency direction: imports core.Clock, store (interfaces), domain.
package monitor
