// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package imports serves the CSV data import of a channel on /api/t1
// (DESIGN 10.2 group Export / import, 14.2): POST /channels/{ch}/imports
// (multipart upload, answered with a preview), GET /imports/{id},
// POST /imports/{id}/commit and DELETE /imports/{id} (rollback). Channel
// owners and administrators only; others get 404.
//
// Dependency direction: imports api/httpx, importer, core, domain.
package imports
