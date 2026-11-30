<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Roadmap

Milestones follow DESIGN.md section 22; this file records the scope decisions made for M0 by the
project owner and the orchestrator.

## M0 Foundations (this change)

Repository skeleton, frozen contracts (`internal/store`, `internal/domain`, `internal/core`,
`internal/compat` and its sub-packages, `internal/config`, `api/openapi.yaml`), SQLite migration
0001, conformance-suite skeleton, compatibility vector format with 85 seed vectors and the runner,
wire spike S1 (docs/adr/0001-wire-layer.md), toolchain pins (docs/adr/0002-toolchain.md), web
workspace, offline build path, CI.

## M1 Wire-compatible collector (next)

Work packages of DESIGN 22 with these adjustments: W1 builds the request-head repair listener of ADR
0001 instead of a custom responder; W4 writes the full `storetest` suite against the SQLite engine
(no in-memory engine); W5 completes `internal/store/sqlite`; W6 `internal/core` Device; W7
`internal/compat` handlers; W3a-d the four compat sub-packages; W8 the remaining vectors, device
simulators and TCP runner; W9 client lab; W10 config loading, `serve`, CLI commands, `probe`; W11
Docker image and compose quick start.

## M2-M7

As DESIGN 22, minus the items below.

## Deferred

Decided by the project owner/orchestrator; not built or stubbed in M0:

- In-memory store engine (`memstore`); `storetest` runs against SQLite on a temporary directory.
- Adopt mode and `/admin/unclaimed` (devices knocking for unknown channels).
- Class-R management alias under `/api/v2` (`internal/legacyapi`, `compat.legacy_mgmt_api`,
  `compat.userkey_in_query`).
- Legacy kiosk login by e-mail and password in the URL (SPEC S-03), the per-user opt-in, the
  `kiosk_view` session kind, `auth.legacy_kiosk_login` and the weak-password flag. Kiosk links stay.
- Server-sent events; the UI polls with `after_seq`.
- .deb packages; Windows service install (`kardianos/service` is not pinned).
- Audit log (`audit_log` is not in migration 0001; no `/admin/audit`).
- Uploads: photos and background images are URLs only (`uploads` table, `photo_upload`,
  `bg_upload`, `uploads.max_bytes`, `/uploads` endpoints are absent).
- Performance gates and `bench/`.
- Reverse-proxy test matrix (`compat-tests/proxy`, layer 4 topologies through proxies).
- English mirror of the documentation (`docs/en`).
- PostgreSQL engine, OIDC sign-in, API tokens.

## Open questions carried forward

- SPEC T10 asks for `Content-Length: 0` on the 204 preflight; `net/http` removes it (ADR 0001).
- TypeScript 7 waits for typescript-eslint support (ADR 0002).
