// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package vector defines the compatibility vector format (docs/dev/vectors.md),
// loads vector files, builds the exact request bytes of each step, reads raw
// HTTP responses and checks them against the expectations.
//
// The package is transport-neutral: a Target supplies connections (net.Pipe
// for the in-process mode, TCP for the network mode) and applies pre-state.
// It is shared by the "vectors" runner (compat-tests/runner), the S1 wire
// spike (compat-tests/spike/s1) and, from M1, "tomoshibi probe".
//
// Owner rules: the orchestrator owns this package's format (Format) and the
// files under compat-tests/vectors. Implementers may fix bugs in the runner
// mechanics but never change an expectation to make a vector pass.
// Dependency direction: this package imports only the standard library and
// the YAML decoder; it never imports internal/... packages.
package vector
