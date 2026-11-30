// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package core holds Tomoshibi's domain services: the ingest pipeline with
// its limits and day counter, reads and their authorisation, channel shapes,
// device-key lookup, id allocation rules, default boards and quotas.
//
// State: the service interfaces and the request and result types are frozen
// contracts. DeviceService (devicesvc.go) implements Device (M1, W6);
// Channels, Points and Boards arrive in M2 (A3, A4).
//
// Split of responsibilities with internal/compat (both are pure with
// respect to the network): compat parses the HTTP-level request (route,
// query parameters, JSON or form body, value coercion I8/I9, location
// validation I12, comment cut I13), calls Device with typed data and encodes
// the result; core applies everything that needs stored state: channel
// existence and keys (I5-I7), the channel's zone rule for "created" and
// start/end (C1-C11 via compat/tsparse), limits (1.6), read selection and
// row caps (1.7) and the channel shapes' data (1.8).
//
// Dependency direction: core imports domain, store (interfaces only),
// config, limit and the pure leaf package compat/tsparse. It never imports
// compat itself, wire, api, webui or a concrete store engine (its external
// tests use the SQLite engine as a fixture).
//
// Owner rules: one implementer per milestone package; changing an interface
// or a request/result type is an orchestrator decision.
package core
