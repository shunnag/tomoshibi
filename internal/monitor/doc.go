// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package monitor validates and evaluates receive and data monitors (SPEC
// 2.9, 4.11). The scheduler supplies a clock and stored monitor state on
// each tick or accepted ingest. It persists latch changes and enqueues
// the localized events returned by the engine.
package monitor
