// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import "github.com/shunnag/tomoshibi/internal/importer"

// The key and text rules of SPEC 1.2, 2.1-2.3 and DESIGN 7 live in
// internal/importer, shared with the admin import of the web UI.

// problem is a mistake in the input or the data, reported in Japanese and
// English (importer.Problem).
type problem = importer.Problem

var newProblem = importer.NewProblem
