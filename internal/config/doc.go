// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package config defines Tomoshibi's two configuration tiers (DESIGN 15):
//
//   - Bootstrap settings, needed before the database opens: flag >
//     environment TOMOSHIBI_<SECTION>_<KEY> > <data>/tomoshibi.toml >
//     default. A fresh install needs none.
//   - Runtime settings, stored in the database (table settings), edited in
//     the admin UI, pinnable from the file or environment. The registry in
//     this package is the single source of their keys, kinds, defaults,
//     compat-strict values and documentation; "tomoshibi config defaults"
//     and the reference documentation are generated from it.
//
// M0 state: types, defaults, the registry, validation and the printer.
// Loading the bootstrap file and environment is milestone M1 (W10).
//
// Owner rules: adding or renaming a key is an orchestrator decision (keys
// are a stable interface within a major version, DESIGN 17.2). Deferred
// keys (docs/ROADMAP.md) are deliberately absent.
// Dependency direction: imports the standard library only; any package may
// import config.
package config
