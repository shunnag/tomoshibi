// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build e2e

package app

import (
	"log/slog"
	"os"
)

// LoopbackTargetsEnv names the environment variable that admits
// notification targets on this machine's loopback address when it is
// "1". It exists only in builds with the e2e tag ("make e2e" builds
// bin/tomoshibi-e2e so), for the end-to-end test whose mock receiver
// listens on 127.0.0.1; release builds have no such hook (DESIGN 13.3
// refuses loopback targets).
const LoopbackTargetsEnv = "TOMOSHIBI_TEST_LOOPBACK_TARGETS"

// allowLoopbackTargets reports whether LoopbackTargetsEnv admits loopback
// notification targets, with a warning.
func allowLoopbackTargets(log *slog.Logger) bool {
	if os.Getenv(LoopbackTargetsEnv) != "1" {
		return false
	}
	log.Warn("notification targets on the loopback address are allowed (" + LoopbackTargetsEnv + "=1, end-to-end test build)")
	return true
}
