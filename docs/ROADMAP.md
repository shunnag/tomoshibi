<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Roadmap

Milestones follow DESIGN.md section 22; this file records the scope decisions made by the project
owner and the orchestrator, and what each milestone delivered. State: M0 to M3 and the HTTPS work
are done; v0.1.0, the first release, was published on 2026-12-01.

## M0 Foundations (done)

Repository skeleton, frozen contracts (`internal/store`, `internal/domain`, `internal/core`,
`internal/compat` and its sub-packages, `internal/config`, `api/openapi.yaml`), SQLite migration
0001, conformance-suite skeleton, compatibility vector format with 85 seed vectors and the runner,
wire spike S1 (docs/adr/0001-wire-layer.md), toolchain pins (docs/adr/0002-toolchain.md), web
workspace, offline build path, CI.

## M1 Wire-compatible collector (done)

Work packages of DESIGN 22 with these adjustments: W1 builds the request-head repair listener of ADR
0001 instead of a custom responder; W4 writes the full `storetest` suite against the SQLite engine
(no in-memory engine); W5 completes `internal/store/sqlite`; W6 `internal/core` Device; W7
`internal/compat` handlers; W3a-d the four compat sub-packages; W8 the remaining vectors, device
simulators and TCP runner; W9 client lab; W10 config loading, `serve`, CLI commands, `probe`; W11
Docker image and compose quick start.

Delivered: the head-repair listener and the rest of `internal/wire` (ADR 0001, "What M1 built"), the
SQLite engine with the full `storetest` suite, `internal/core` Device, the class-K handlers and the
compat sub-packages, the vectors with the device simulators and the TCP runner mode, the client lab
(docs/dev/lab.md), `tomoshibi serve` with its flags, the container image, the Compose quick start and
the release tooling. Of W10, configuration loading from file and environment (built in the release
round below) and `probe` were not built in M1.

## M1b Amendments after the M1 gate (done)

The SPEC owner added amendments A1-A6 at the top of SPEC.md after the M1 gate:

- A1: error bodies end with one LF while `compat.trailing_newline` is on;
- A2: the 204 preflight carries no `Content-Length` (built in M1);
- A3: the channel object has the archived member set and order; `thresh` and `prop` are owner-only;
- A4: the collector decisions made in M1 are accepted as the SPEC;
- A5: rejection counters are flushed periodically instead of one write per rejected request, and
  every response gets a write deadline (`http.write_timeout_s`);
- A6: CLI commands that change data work only while the server is stopped.

Also in M1b: the offline commands `user create`, `channel create|import|list`, `device-key add` and
`export csv` (A6); the public wire-protocol description with the amendments
([docs/spec/wire-protocol.md](spec/wire-protocol.md)); the Japanese migration guide
([docs/ja/migration.md](ja/migration.md)).

## M2 Vertical slice (done)

The first web UI against the real binary: first-run setup with the one-time setup code, login,
channels with their keys, the channel board, CSV download and logout (`make e2e`), and the monitor
engine with the request builders of the notification services.

## M3 Product (done)

Integrated from four packages:

- charts: every chart type of SPEC 4.7 (twelve data charts plus number, location and photo tiles),
  the chart samples page, aggregation and point edits;
- boards: board editor (placement, resizing, keyboard), chart settings dialog, board settings,
  sharing (private, members, public), view tokens, kiosk links, the public gallery, single tiles;
- admin: users, roles, invitations, reset links, sign-up modes, runtime settings, channel import with
  the original ids and keys (web and CLI), CSV import into a channel, system page, backups;
- monitors: alive and data monitors, notification targets (Slack-compatible webhooks, JSON webhooks
  with Discord, Teams and ntfy presets, e-mail, LINE Messaging API), test sends and delivery log,
  legacy URLs.

The e2e tour (`web/e2e/tour.spec.ts`) shoots every page with synthetic data.

## HTTPS (done)

The built-in HTTPS listener (`internal/tlsx`) with the `acme` (Let's Encrypt), `files` and
`selfsigned` modes; `/api/v2` behaves the same over TLS (`make vectors-tls`); the Compose HTTPS
overlay and the VPS and LAN HTTPS guides.

## Release preparation (current round)

- Configuration from `tomoshibi.toml` and `TOMOSHIBI_*` environment variables (precedence: flags,
  environment, file, defaults; runtime keys given there are pinned in the admin settings page).
- Restore of a backup archive, and a proof that a backup made through the admin API restores into an
  empty data directory (`make restore-proof`).
- Notification targets: private destinations only when an administrator allows them; loopback,
  link-local, metadata, unspecified and multicast addresses always refused.
- CI and release checks.
- Documentation: README (Japanese first, with screenshots in `docs/images`), the Japanese guides
  (quick starts for Docker, Windows, Raspberry Pi and VPS, migration, usage, operations, FAQ), and a
  Markdown link checker in `make lint`.
- UI polish: a compact header menu on narrow screens; chart options grouped by axis.

Later milestones follow DESIGN 22, minus the items below.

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

- Resolved: SPEC T10 asked for `Content-Length: 0` on the 204 preflight, which `net/http` removes
  (ADR 0001); amendment A2 dropped it.
- TypeScript 7 waits for typescript-eslint support (ADR 0002).
