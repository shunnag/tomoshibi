// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package deps pins every third-party runtime dependency planned for
// milestones M1-M4 so that "go mod tidy" and "go mod vendor" keep them even
// before the packages that use them exist. Later implementers therefore never
// need to edit go.mod, and the offline (vendored) build already contains
// every package they will import.
//
// Owner rules: the orchestrator owns this file and go.mod. Do not import this
// package from product code; it exists only to anchor the module graph.
// Each blank import names the exact sub-package a milestone will use, because
// "go mod vendor" copies only imported packages.
package deps

import (
	// M1 W5: pure-Go SQLite driver (database/sql driver name "sqlite").
	_ "modernc.org/sqlite"

	// M2 A1: argon2id password hashing.
	_ "golang.org/x/crypto/argon2"
	// M2 A1: constant-time helpers beyond crypto/subtle are not needed;
	// M4 N2 and M2 A7: XChaCha20-Poly1305 for secrets at rest.
	_ "golang.org/x/crypto/chacha20poly1305"
	// M5 P2 (pinned now so the TLS work needs no go.mod change).
	_ "golang.org/x/crypto/acme/autocert"

	// M4 N2: host name normalisation for outbound webhook policy.
	_ "golang.org/x/net/idna"

	// M1 W10: terminal password prompt for "tomoshibi user create".
	_ "golang.org/x/term"

	// M1 W10: bootstrap configuration file <data>/tomoshibi.toml.
	_ "github.com/pelletier/go-toml/v2"

	// M4 N2: SMTP delivery for the "email" notification service.
	_ "github.com/wneessen/go-mail"

	// compat-tests: YAML vector files (also compiled into "tomoshibi probe").
	_ "go.yaml.in/yaml/v3"
)
