// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build race

package importer_test

// raceDetector shortens the large-file tests, which the race detector
// slows down twentyfold.
const raceDetector = true
