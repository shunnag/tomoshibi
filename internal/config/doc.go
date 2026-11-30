// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package config defines Tomoshibi's two configuration tiers (DESIGN 15):
//
//   - Bootstrap settings, needed before the database opens: flag >
//     environment variable TOMOSHIBI_<KEY> (the key upper-cased, "." as
//     "_") > tomoshibi.toml (--config, or else <data>/tomoshibi.toml) >
//     default. A fresh install needs none. They take effect at start.
//   - Runtime settings, stored in the database (table settings) and edited
//     in the admin UI. A value given in the file or the environment pins
//     one: it applies and the admin UI shows it read-only. The registry in
//     this package is the single source of their keys, kinds, defaults,
//     compat-strict values and documentation; "tomoshibi config defaults"
//     and the reference documentation are generated from it.
//
// Load reads the file, the environment and the flags (load.go) and names
// the source of every value; "tomoshibi config show" prints the result
// (WriteEffective).
//
// Owner rules: adding or renaming a key is an orchestrator decision (keys
// are a stable interface within a major version, DESIGN 17.2). Deferred
// keys (docs/ROADMAP.md) are deliberately absent.
// Dependency direction: imports the standard library and the TOML parser
// (github.com/pelletier/go-toml/v2) only; any package may import config.
package config
