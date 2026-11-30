// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package channels serves channels, keys, device keys, points, series,
// CSV export and data imports of /api/t1 (DESIGN 10.2 groups Channels,
// Points, Series, Export/import). Milestone M2 (A3).
//
// Dependency direction: imports api/httpx, core, importer, domain.
package channels
