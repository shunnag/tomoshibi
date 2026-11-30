// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package legacyurl maps the URL shapes of the original service that users
// published or bookmarked (SPEC 4.1, DESIGN 10.4) to SPA routes with a
// same-origin 302 that keeps the query string: /bd/board.html?id=N,
// single-tile pages, /ch/... and /usr/... pages (both boardId= and board= on
// the login page).
//
// Milestone M4 (G2). The legacy kiosk login by e-mail and password in the
// URL (SPEC S-03) is deferred (docs/ROADMAP.md): until then such a URL lands
// on the normal login page and its query string is never logged.
//
// Dependency direction: imports domain and core (board visibility); never
// imports api, wire or a store engine.
package legacyurl
