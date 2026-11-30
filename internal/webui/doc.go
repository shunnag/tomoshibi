// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package webui serves the single-page application: the production bundle
// of web/ (built by "make web" and copied to internal/webui/dist) embedded
// with go:embed, or a stub page when the bundle is absent so that Go-only
// work still builds and runs (DESIGN 12.1).
//
// Owner rules: the bundle itself is owned by web/; this package only serves
// it (immutable caching for hashed assets, index.html fallback for client
// routes, security headers of DESIGN 11.4).
// Dependency direction: standard library only.
package webui
