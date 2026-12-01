// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package legacyurl maps the URL shapes of the original service that users
// published or bookmarked (SPEC 4.1, DESIGN 10.4) to SPA routes with a
// same-origin 302 that keeps the query string: /bd/board.html?id=N,
// single-tile pages, /ch/... and /usr/... pages (both boardId= and board= on
// the login page).
//
// The legacy kiosk login by e-mail and password in the URL (SPEC S-03) is
// deferred (docs/ROADMAP.md): such a URL lands on the normal login page
// (with the board to return to), the credentials are dropped and its query
// string is never logged.
//
// Dependency direction: imports domain only; the viewer, channel lookup
// and board visibility (core.BoardService) are passed in as functions.
// It never imports api, wire or a store engine.
package legacyurl
