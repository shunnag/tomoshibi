// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build !e2e

package app

import "testing"

// TestNoLoopbackHookInReleaseBuilds: the test hook that admits
// notification targets on the loopback address exists only in builds with
// the e2e tag (make e2e); a release build ignores the variable.
func TestNoLoopbackHookInReleaseBuilds(t *testing.T) {
	t.Setenv("TOMOSHIBI_TEST_LOOPBACK_TARGETS", "1")
	a := newApp(t, Options{})
	if a.mon.worker.AllowLoopback {
		t.Fatal("a release build admits loopback notification targets")
	}
}
