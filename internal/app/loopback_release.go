// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build !e2e

package app

import "log/slog"

// allowLoopbackTargets is false in release builds: the test hook that
// admits notification targets on the loopback address exists only with
// the e2e build tag (loopback_e2e.go, "make e2e").
func allowLoopbackTargets(*slog.Logger) bool { return false }
