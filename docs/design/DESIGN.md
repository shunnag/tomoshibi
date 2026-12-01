<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Tomoshibi: final design (DESIGN.md)

Status: FINAL design, output of the design panel judge. Date: 2026-11-30. Language: English (product UI and user guide: Japanese first).
Inputs: SPEC.md (revision 2, authoritative behaviour; published as docs/spec/SPEC.md), and three design proposals
(operator-first, compatibility-first, company-scale; not published). All three proposals were written before SPEC.md existed.

## About this published edition

Original design record from the start of the project (2026-11-30). Where it differs from [docs/adr/](../adr/),
[docs/ROADMAP.md](../ROADMAP.md) or the code, those take precedence. Several parts described here were not built (see
"Deferred" in docs/ROADMAP.md): the custom responder of the wire layer (ADR 0001 built a request-head repair listener
in its place), the in-memory store engine `memstore`, adopt mode, the class-R alias, server-sent events (SSE), `.deb`
packages, the Windows service, the audit log, uploads, the PostgreSQL engine, OIDC sign-in and API tokens.

"SPEC x.y" means a section of [docs/spec/SPEC.md](../spec/SPEC.md); references such as "DESIGN 11.2" in the code and
the other documents point to this file. Edits made for publication: local paths were removed (the inputs line above,
section 0 item 4, section 21 item 1), so were personal details and remarks about how the original service was staffed
(section 23 risk 12, section 24 items 1 and 11), and two notes point to the project owner's decision of 2026-12-01 in
[CLEANROOM.md](../../CLEANROOM.md) (section 21 item 7, section 24 item 1). Section and item numbers are unchanged;
nothing else was changed.


## 0. Precedence and reading rules

1. **SPEC.md wins on behaviour** (wire contract, data model, limits, UI semantics, security alternatives S-01..S-16).
   Where this document repeats a SPEC rule it cites the SPEC id (T1, I7, C5a, C-34, S-07 ...) and adds nothing.
2. **DESIGN.md wins on architecture** (language, packages, schema, native API, config names, artifacts, milestones).
3. Where DESIGN narrows or extends the SPEC, the item is listed in section 2.1 and, where a human must confirm it, in section 24.
4. Implementers receive SPEC.md, this file and `api/openapi.yaml` only. They never open the research archive
   nor the nine investigator notes (section 21).
5. Version numbers below were read from the Go module proxy, the npm registry, GitHub releases and Docker Hub on
   2026-11-30. Anything marked "pin in M0" was not checked and must be pinned (and its licence checked) in milestone M0.
6. Statements about third-party behaviour (Go `net/http`, proxies, cloud front ends, SQLite driver on ARM) are
   hypotheses until the named M0 spike or test records a result. Nothing in this document was compiled or run.

---

## 1. Panel verdict

### 1.1 Scores (1-10)

| Criterion | operator-first | compatibility-first | company-scale |
|---|---|---|---|
| Fulfilment of the user's four requirements | 8 | 8 | 7 |
| P0 compatibility | 8 | 9 | 7 |
| Beginner operability | 9 | 7 | 6 |
| Company-scale fitness | 6 | 7 | 9 |
| Security | 8 | 7 | 9 |
| Maintainability | 8 | 7 | 6 |
| Implementability by parallel AI agents | 7 | 9 | 8 |
| Licence cleanliness | 7 | 8 | 9 |
| **Overall (judge's weighting: P0 and the four requirements count double)** | **7.7** | **7.9** | **7.5** |

### 1.2 Rationale per proposal

**operator-first (7.7).** Best answer to "a beginner runs it": one process, no sidecar, zero settings, a data-directory
table per artifact, setup code without a loopback exemption, disk-space fuse, `doctor`, per-channel receive log,
"unmatched posts" with one-click adopt, Windows zip and .deb, docs embedded at `/help`. Owns the wire bytes with its own
front-end and adds an ESP reader model and a real-client harness. Weak points: SQLite only and admin/member only (thin
for a company); its byte-level vectors need a real TCP socket, which the Codex sandbox does not have; implementers are
given the investigator notes (which quote the original frontend), weakening the clean room; Svelte narrows the
contributor and AI-implementer pool; several defaults contradict the later SPEC (T-form zone, 400 body, kiosk URL).

**compatibility-first (7.9, base of the final design).** Strongest and most testable P0 mechanism: peek router plus a
purpose-built one-request responder, with a `net/http` adapter for kept-alive connections; pure-function handlers; a
five-layer harness whose first two layers run over in-memory pipes (Codex-compatible) and whose later layers run real
unmodified clients, proxies and hardware; `probe` shipped in the binary; every contested behaviour is a named switch;
adopt mode and the most complete CSV-dialect importer; explicit [off]/[net] work packages against a frozen OpenAPI
contract. Weak points: adopt mode answers 200 for unknown channels (contradicts SPEC I5) and stores presented keys; a
private CA for the original host name (contradicts SPEC S-16); HTTP/2 branch, DNS helper, two storage engines and six
cloud targets in 1.0 are too much scope; many switches and overlays burden beginners.

**company-scale (7.5).** Best company and security thinking: canonical `server.public_url` (nothing derived from Host),
webhook client with DNS pinning, authz matrix test, audit log, two-engine conformance suite, honest [U] tagging and
"no provider claim from memory", own palettes, vendored dependencies and in-memory listener for offline implementers.
Weak points: P0 rests on `net/http` with the architecture decision deferred to a spike, and demotes missing-Host and
raw-space handling; atomic rejection of a bulk request and default 429 throttles are stricter than the SPEC; workspaces,
OIDC, multi-process PostgreSQL and Teams/Helm before 1.0 delay the thing users need now; more concepts for beginners.

### 1.3 Verdict

Base = **compatibility-first**. SPEC.md overrides every pre-SPEC default in it. Grafted: the operator-first operations
and packaging model, and the company-scale security, conformance and honesty controls. Company-only scope (workspaces,
OIDC, multi-process PostgreSQL) moves behind 1.0.

---

## 2. Conflicts and how they are resolved

| # | Topic | operator-first | compatibility-first | company-scale | SPEC.md | DECISION | Reason |
|---|---|---|---|---|---|---|---|
| 1 | HTTP engine for `/api/v2` | own wire front-end | peek router + own responder + net/http adapter | net/http wrapper, fallback decided by spike | T3, T4, T12a, T17, T18 need byte control | **own responder now** (compat-first mechanism); the M0 spike only documents net/http behaviour for the adapter path | no architecture decision may hang on a spike; T12a is impossible in net/http |
| 2 | HTTP/2 | none in 1.0 | h2 for UI via ALPN | none in 1.0 | T3: no HTTP/2-only device listeners | **ALPN offers http/1.1 only in 1.x** | one code path to prove |
| 3 | Management calls of the original UI under `/api/v2` (class R) | not implemented | not implemented | not implemented | implement same paths/shapes as own resource API, subject to owner review C-35; may be renamed | **one resource service, two mounts**: `/api/t1` always (used by our UI); class-R alias under `/api/v2` behind `compat.legacy_mgmt_api`, shipped **off** until the owner signs C-35 | uses the SPEC's own escape clause; keeps the clean-room basis of P0 free of frontend-derived shapes; the decision stays free because handlers are shared |
| 4 | Cookies on `/api/v2` | never | never | never | R calls may use the session; 1.7 cond. 2 mentions a session | **SPEC narrowed: nothing under `/api/v2` ever reads a cookie.** Alias calls authenticate by userKey (Bearer header or JSON body; query form only with `compat.userkey_in_query`) | keeps S-09 trivially true with `Access-Control-Allow-Origin: *` |
| 5 | Frontend framework | Svelte 5 | React | React + Tailwind + Radix | library-neutral | **React 19 + TypeScript + Vite; CSS Modules with CSS variables; Radix primitives; no Tailwind** | 2 of 3; most reliable for AI implementers and future contributors; fewer build-time moving parts than Tailwind |
| 6 | Storage engines in 1.0 | SQLite only; PG after 1.0 | SQLite + optional PG | SQLite + PG with multi-process | engine-neutral | **SQLite is the only 1.0 release gate.** `Store` interface + `storetest` from M0, validated by SQLite and an in-memory engine. PostgreSQL (single process) is track M7, released as 1.1 unless the owner pulls it forward | Appendix E load (under 10 writes/s, about 100 M rows/year) fits SQLite; a second engine doubles the matrix |
| 7 | Ownership model | users | users, optional sharing | workspaces + roles | per-user ownership, per-user quotas, `user` on the wire | **users own channels/boards (SPEC 2.1)**; roles admin / member / viewer; board visibility private / members / public | workspaces change the meaning of `userKey`, quotas and `user`; not needed for one company |
| 8 | Zone-less T-form timestamps | local | local | local | **UTC** (C6), per-channel `createdZone` (C5a) | SPEC | SPEC |
| 9 | Unparseable `created` / bad element in bulk | 400 | switch, default arrival time | whole request 400 | arrival time, stored, counter (C9); non-object elements skipped | SPEC | data loss is worse than a wrong stamp |
| 10 | Body limit, 400 body, userKey format, password minimum | 1 MiB, "Bad Request", 16 hex, 10 | 1 MiB, -, -, 10 | 1 MiB, "Bad Request", hashed key, 10 | 2 MiB, `Invalid JSON format`, 18 hex generated / 8..48 imported, minimum 8 | SPEC (the user key is stored readable because SPEC 4.4 shows it to its owner) | SPEC |
| 11 | Quota defaults | unlimited / 24 charts | 64 / 64 / 24 | unlimited / 48 | maxCh 100, maxBd 100, 12 charts per board, maxNtf 20, 4 device keys, N 1..10 | SPEC | SPEC |
| 12 | Failed-key throttling | delay per (source, channel) | log only | 429 per (source, channel) on by default | optional, off (S-14) | **count and display always; throttle is opt-in** (`ingest.failed_key_throttle`) | a factory behind one NAT must never be locked out |
| 13 | Adopt mode | in-memory list, one-click adopt | persisted, answers 200, buffers points | aggregate log, no key | unknown channel => 404 (I5) | **adopt mode keeps the 404**; presented keys are held in memory only, masked, admin-only, time-boxed; no point buffering in 1.0 | faithful wire, smallest secret footprint; stock Arduino `send()` ignores the status and simply succeeds after adoption |
| 14 | HTTPS for the original host name with a private CA | no | `cert local-ca` | no | S-16: must not be done without owning the name | **not shipped**; a test-only CA exists inside the client lab | SPEC |
| 15 | Kiosk URL carrying e-mail and password | refused | refused | refused | S-03: per-user opt-in, view-only session; `auth.legacy_kiosk_login` | SPEC, implemented in M4; owner may set the instance default to `forbid` (section 24) | SPEC; existing wall displays keep working untouched |
| 16 | Public boards and read keys | board-scoped endpoints | board-scoped endpoints | board-scoped endpoints | board-scoped **view token** accepted as `readKey` (1.7 cond. 4, S-07) | both: our UI reads through board-scoped `/api/t1` endpoints; the view token is implemented in the P0 read path | 1.7 is normative and independent of class R |
| 17 | Chart aggregation zone | instance zone | instance zone | instance zone | **viewer-local** buckets (4.7) | server-side series endpoint takes `tz` (IANA name sent by the browser; default instance zone) | SPEC |
| 18 | Live updates | polling | SSE + polling | SSE + polling | push within about 1 s when available; polling bounds `ui.poll_min_s`/`ui.poll_max_s` | SSE per board with polling fallback | SPEC 4.6 |
| 19 | ACME library | autocert | certmagic | autocert | - | `golang.org/x/crypto/acme/autocert` | smaller; HTTP-01 on our own port 80 |
| 20 | Container ports | 80/443 in the container | 80/443 with capability | 8080/8443, published as 80/443 | T1 | **8080/8443 inside, published as 80/443** | works for non-root on every runtime |
| 21 | First-run bootstrap | setup code, no loopback exemption | one-time setup link | token in log and data dir | first-run wizard creates the owner | setup URL containing a one-time code, printed to console/log and written to `<data>/setup-code.txt`; no source-address exemption; env pre-seed for unattended installs | operator-first's Docker-gateway argument |
| 22 | DNS helper | P3, off | in binary (miekg/dns) | compose profile | guide: router / Pi-hole / hosts | **1.0: documentation recipes + `compose.lan-dns.yaml` example; no resolver in the binary** | port 53 conflicts and support load; revisit after beta |
| 23 | Offline builds for Codex | prefilled module cache, vendor fallback | same | committed `vendor/` | - | **M0 measurement**: prefilled `GOMODCACHE` with `GOPROXY=off` first; else git-ignored `vendor/` generated before each Codex task; `vendor/` is committed only if it measures under 50 MB | the pure-Go SQLite module carries per-platform generated sources and may be very large |
| 24 | Field/state palettes | docs + third-party table | own 64 table | own palettes | A.1 hex values listed (owner review F.15); A.2 own generated table; A.3 own shades | ship SPEC Appendix A as three replaceable data files; A.1 is an owner decision with company-scale's "own palette in the same hue order" as the fallback | SPEC |
| 25 | Retention predicate | ts and rcv both older | same | same | prune by `created`; rows with `created` before 2000-01-01 by arrival time (2.5) | SPEC | SPEC |
| 26 | PUT on duplicate timestamps | lowest seq | most recent | lowest seq | earliest inserted (1.9) | SPEC | SPEC |
| 27 | Notification transports | webhook, Slack, Discord, e-mail, LINE, ntfy | same | + Teams | `slack`, `webhook`, `email`, `line`; imported `LINE` unusable (2.8) | four services; Discord, Teams and ntfy are payload **presets** of `webhook` | SPEC service list, same user value |
| 28 | Metrics | none | optional listener | Prometheus client | health endpoint (S-15) | `/healthz` on the main listener; optional admin listener `127.0.0.1:9090` with a hand-written Prometheus text page (no client library) | few dependencies |

### 2.1 Deviations from and additions to SPEC.md (complete list)

| Item | Kind | Where |
|---|---|---|
| Nothing under `/api/v2` reads a cookie; a browser session is not a credential there (SPEC 1.7 cond. 2, section 3 class R) | narrowing | conflict 4, 8.4 |
| Class-R alias built only on owner approval and off by default; the same behaviour is always available on `/api/t1` | narrowing (uses the SPEC's escape clause) | conflict 3, 10.3 |
| Quota errors on `/api/t1` are 409 problem documents; 416 + one-member body only on the alias | renamed resource API | 10.2 |
| `auth.signup = closed` by default (the original was open sign-up by mail) | default | 11.2 |
| `public.gallery = off` by default (the SPEC allows disabling it) | default | 11.6 |
| Board visibility `members` and role `viewer` | addition | conflict 7 |
| Status 507 from the disk-space fuse on ingest | addition (not in SPEC 1.11) | 9.5 |
| Adopt mode: write keys presented for unknown channels are held in memory; the wire answer stays 404 | addition | 14.3 |
| Kiosk links `/k/<token>`, uploads, CSV/JSON data import, `after_seq` polling, SSE | additions the SPEC permits | 10.2, 11.5, 14.2 |
| Webhook presets (discord, teams, ntfy) inside service `webhook` | addition | 13.2 |

---

## 3. Grafted ideas and their origin

| From | Idea | Where |
|---|---|---|
| operator-first | one process, no required sidecar, zero-setting start; data-directory table per artifact | 4, 16 |
| operator-first | setup code without address exemption; fallback to :8080 with a loud bilingual warning | 4.2, 11.2 |
| operator-first | disk-space fuse (507), refusal of network file systems, integrity check after unclean stop | 9.5 |
| operator-first | `doctor`, per-channel receive log, instance "unmatched posts" view with one-click adopt | 14.3, 17.3 |
| operator-first | lingering close; replay vectors on Linux, macOS **and Windows** | 8.3, 19 |
| operator-first | Windows zip with double-click start, .deb for Raspberry Pi, docs embedded at `/help` | 16, 18 |
| operator-first | pre-release comparison of the repository against the archive (hashes, long substrings, key patterns) | 21 |
| operator-first | early "collector preview" release after M1 so that devices stop losing data | 22 |
| company-scale | `server.public_url` as the only source of links, cookie scope and Origin checks | 11.2 |
| company-scale | webhook client: DNS pinned per request, no redirects, capped body; policy setting | 13.3 |
| company-scale | `storetest` conformance suite; authz matrix test (endpoint x role) | 9, 19 |
| company-scale | audit log; pinned settings shown read-only in the admin UI; config reference generated from struct tags | 9.3, 15 |
| company-scale | "selection rule" for cloud recipes and no provider claim without a dated test | 16.6 |
| company-scale | in-memory listener / pure-function tests so that Codex can run them; work-package ids | 19, 22 |
| company-scale | CSV "spreadsheet-safe" option; compatibility-report issue template | 10.2, 20 |
| compatibility-first | everything not listed above: the wire responder rules and request leniency of section 8, switches, harness layers, importer dialects, `probe`, dump/load | 8, 14, 19 |


---

## 4. Architecture overview

### 4.1 Process model

One Go binary `tomoshibi`, one data directory, no required external service.

```
 :80 plain (container :8080)      :443 TLS, ALPN http/1.1 only (container :8443)      extra plain listeners (e.g. :4567)
        |                                   |                                                 |
        +-----------------------------------+-------------------------------------------------+
                                            v
                         internal/wire: peek router (reads the request head leniently)
                          |                                              |
            target path starts with /api/v2/                      anything else
                          v                                              v
        wire responder: one request, one buffer,          net/http server (bytes replayed): SPA assets, /api/t1,
        one write, Connection: close, lingering close     legacy URL redirects, /help, /healthz, ACME HTTP-01, /u/ uploads
                          \                                              /   (a later /api/v2 request on a kept-alive
                           v                                            v     connection reaches the same handlers
                 internal/compat: pure handlers (Request) -> (status, content type, body)      through the net/http adapter)
                                            |
                                   internal/core services  ->  internal/store (sqlite | memstore | postgres later)
                                            |
        background goroutines: single DB writer with group commit, monitor engine, notification outbox, live hub (SSE),
        retention pruner, backup scheduler, ACME renewal, session/token reaper
```

### 4.2 Listeners and ports

| Listener | Config key | Default (bare binary) | Default (container) | Serves |
|---|---|---|---|---|
| plain HTTP | `http.listen` (list) | `[":80"]`; if binding fails, `:8080` plus a prominent ja/en warning naming the fix | `[":8080"]`, published as host port 80 | everything; `/api/v2` is never redirected (T1) |
| HTTPS | `tls.listen` | `":443"` when `tls.mode != "off"` | `":8443"`, published as 443 | same handlers, identical `/api/v2` behaviour |
| extra plain | `http.listen` entries | none | none | e.g. `":4567"` for the library development switch (SPEC 1.12, P2) |
| admin | `admin.listen` | off (suggested `127.0.0.1:9090`) | off | `/metrics` (hand-written Prometheus text), `/debug/pprof` |

Host header is never used for routing or security (T2). With TLS on, UI pages requested over plain HTTP are redirected to
HTTPS only when `http.ui_redirect_https = true` (default false); `/api/` and `/.well-known/acme-challenge/` never are.
No HSTS is ever sent (S-08).

### 4.3 Subcommands

`serve` (default), `setup`, `user` (create, reset-password, set-role), `channel` (create, import, list),
`import` (csv, json, manifest), `export` (csv, all), `backup` (create, restore, list), `dump` / `load` (engine-neutral),
`config` (check, init, print-defaults), `doctor`, `probe <base-url>`, `healthcheck`, `service` (install, uninstall,
start, stop), `version`.

---

## 5. Technology choices and starting versions

### 5.1 Backend (Go)

| Purpose | Choice | Version (2026-11-30) | Licence |
|---|---|---|---|
| Toolchain | Go, `CGO_ENABLED=0`, `go 1.27` in go.mod, `time/tzdata` embedded | go1.27.4 (`brew install go`; CI: actions/setup-go) | BSD-3 |
| SQLite driver | `modernc.org/sqlite` (pure Go) | v1.63.0 | BSD-3 |
| Crypto | `golang.org/x/crypto`: argon2id, acme/autocert, chacha20poly1305 | v0.59.0 | BSD-3 |
| Supplementary | `golang.org/x/net` (idna), `golang.org/x/sys`, `golang.org/x/term`, `golang.org/x/text` | v0.63.0, v0.50.0, v0.48.0, v0.44.0 | BSD-3 |
| Config file | `github.com/pelletier/go-toml/v2` | v2.4.3 | MIT |
| Service install (Windows service, systemd, launchd) | `github.com/kardianos/service` | v1.3.0 | zlib |
| SMTP | `github.com/wneessen/go-mail` | v0.8.2 | MIT |
| OpenAPI validation in tests only | `github.com/getkin/kin-openapi` | v0.153.0 | MIT |
| PostgreSQL (track M7 only) | `github.com/jackc/pgx/v5` | v5.13.0 | MIT |
| Routing, logging, JSON, CSV, HTTP client, TLS | standard library (`net/http` `ServeMux` patterns, `log/slog`) | - | - |

Not used: web frameworks, ORMs, viper, a Prometheus client library, certmagic, miekg/dns, zstd (dumps use gzip).
Dev tools: golangci-lint v2.15.0, govulncheck (`golang.org/x/vuln` v1.10.0), `go-licenses` v2.0.1, GoReleaser v2.20.3,
nFPM v2.49.0, cosign v3.1.6, syft v1.57.2.

Rejected languages (all three proposals agree): Rust (slower iteration for parallel AI implementers, heavier cross
builds; kept as fallback only if spike S1 shows Go cannot own the socket, which nobody expects), Node/Bun/Deno (runtime
decides framing; no robust single binary for Pi/Windows), Python (no single binary).

### 5.2 Frontend

| Purpose | Choice | Version (2026-11-30) | Licence |
|---|---|---|---|
| UI | `react`, `react-dom` | 19.3.1 | MIT |
| Routing | `react-router` | 8.5.3 | MIT |
| Server state | `@tanstack/react-query` | 5.108.4 | MIT |
| Charts | `echarts` (tree-shaken imports, canvas renderer) | 6.1.0 | Apache-2.0 (NOTICE reproduced) |
| Maps | `leaflet` (+ `@types/leaflet` 1.9.23), bundled, own SVG markers | 1.9.4 | BSD-2 |
| Accessible primitives (dialog, menu, popover, select, tabs, tooltip) | `radix-ui` | 1.8.1 | MIT |
| Icons | lucide (React package of the 1.84.x line; pin in M0) | 1.84.0 | ISC |
| Build | `vite` + `@vitejs/plugin-react` | 8.4.0 / 6.3.0 | MIT |
| Language | `typescript` (strict) | 7.0.2 | Apache-2.0 |
| Unit tests | `vitest`, `@testing-library/react`, `happy-dom` | 5.1.2 / 16.3.3 / 21.0.4 | MIT |
| E2E | `@playwright/test` | 1.65.1 | Apache-2.0 |
| Lint/format | `eslint`, `typescript-eslint`, `eslint-plugin-react-hooks`, `prettier` | 10.16.0 / 8.74.0 / 7.1.1 / 3.10.1 | MIT |
| API types | `openapi-typescript` (types generated from `api/openapi.yaml`), `@redocly/cli` (lint) | 7.13.0 / 2.84.0 | MIT |
| Licence check | `license-checker-rseidelsohn` | 5.0.1 | BSD-3 |

Styling: CSS Modules + CSS custom properties (light/dark), system fonts, no web fonts, no CDN, no analytics.
i18n: an in-repo typed dictionary (`web/src/i18n/ja.ts`, `en.ts`) with a key-parity test; no i18n framework.
Node for builds: 26.13.x (present on the dev host). **M0 acceptance**: TypeScript 7, Vite 8, ESLint 10 and
typescript-eslint 8 must lint, type-check and build a hello-world page together; otherwise the one offending tool is
dropped by one major and the lockfile records it.

Rejected: Google Charts (must be loaded from Google's servers: no offline or on-prem use), uPlot (no gauge/boxplot/range
bars), Chart.js (plugins for half the types), Plotly (size), Highcharts/amCharts (licence), MapLibre GL (needs a
tile/style pipeline), Svelte (conflict 5), Tailwind, server-rendered templates.

### 5.3 Container and test images (pin by digest in M0)

Build stages: official `golang` 1.27.4 image (tag to confirm in M0) and `node:26.13.1`. Runtime: distroless static,
non-root (exact tag and digest: pin in M0). Test only: `caddy:2.11.9`, `nginx:1.30.8-alpine`, Pebble v2.10.3 (ACME test
CA), MicroPython v1.29.0 unix port (client lab), `postgres:17.12` (M7). GitHub Actions pinned by commit hash:
actions/checkout v7.0.1, actions/setup-go v7.1.0, actions/setup-node v7.1.0, docker/setup-qemu-action v4.4.0.

---

## 6. Repository layout (`shunnag/tomoshibi`)

```
tomoshibi/
  cmd/tomoshibi/               entry point and subcommands (thin; wires packages)
  internal/
    wire/                      peek router, lenient request reader, fixed-format responder, lingering close, net/http adapter
    compat/                    /api/v2 class-K handlers as pure functions; route table; view-token check
      jsnum/  qsform/  tsparse/  encode/     ECMAScript number printing, bracket forms, timestamp grammar, ordered JSON encoders
    legacyapi/                 class-R alias under /api/v2 (thin mapping onto internal/api services; off by default)
    legacyurl/                 SPEC 4.1 URL shapes -> SPA routes; kiosk URL login (S-03)
    core/                      domain services: channels, keys, ingest pipeline, limits, day counter, reads, boards, charts,
                               id allocator, default-board logic, quotas, live hub
    store/                     Store interface, storetest/ (conformance), memstore/ (in-memory engine for tests),
                               sqlite/ (driver, writer, migrations/), postgres/ (M7)
    api/                       /api/t1: httpx/ (problem+json, CSRF, SSE), and one sub-package per resource group so each has one
                               owner: account/ channels/ boards/ monitors/ notifyapi/ admin/
    auth/                      passwords, sessions, tokens (activation, reset, invite), roles, policy, kiosk links
    monitor/                   receive monitor, data monitor, latch state machine
    notify/                    slack/ webhook/ email/ line/ + outbound policy client + outbox worker
    importer/                  channel/key/board manifest import, CSV dialects, JSON, batches, adopt list
    backup/                    snapshot, restore, dump/load, export-all
    config/                    bootstrap config, runtime settings registry (struct tags -> docs), profiles
    tlsx/                      TLS modes, autocert, self-signed
    doctor/                    local diagnostics; probe (layer-1 runner compiled into the product)
    obs/                       slog setup, redaction, metrics text, receive-log ring buffers
    palette/                   field.json, state.json, heat.json (replaceable data files, SPEC Appendix A)
    webui/                     go:embed of web/dist (or a stub page when the bundle is absent)
    docsui/                    go:embed of rendered docs served at /help
  api/openapi.yaml             native API contract (frozen per milestone)
  web/                         React app: src/app, src/features/{setup,auth,channels,devkeys,boards,charts/<type>,map,monitors,
                               notify,gallery,admin,kiosk,help}, src/api (generated types), src/i18n, e2e/
  compat-tests/                vectors/ (YAML), sim/ (device parser simulators), runner/ (in-process + TCP),
                               lab/ (compose + scripts that fetch unmodified clients at pinned revisions; nothing vendored),
                               arduino-host/ (our own host shim of the Arduino network/String API), proxy/ (Caddy, nginx)
  clients/                     our own client helpers and examples (Arduino, MicroPython, Python, curl), dual-licensed
  deploy/                      docker/Dockerfile, compose/, systemd/, deb/, windows/, cloud/, proxy/
  docs/ja/  docs/en/           user documentation (ja is primary)
  spec/                        SPEC.md, DESIGN.md, COMPAT-MATRIX.md, open-questions.md, decisions/ (ADRs), hardware-pass.md
  bench/                       load generator, dataset builder, budgets
  .github/workflows/           ci.yml, compat.yml, e2e.yml, nightly.yml, release.yml
  LICENSE-MIT  LICENSE-APACHE  NOTICE  THIRD_PARTY_NOTICES  CLEANROOM.md  SECURITY.md  CONTRIBUTING.md  Makefile
```

Rules: dependencies point downward only (`cmd -> wire/api/legacy* -> compat/core -> store`); `wire`, `compat` and
`core` never import `api`, `webui` or a concrete store; only `store/*` contains SQL; `compat` handlers and everything
under `compat/*` do no I/O. **One implementer per directory at a time.** The orchestrator owns `spec/`,
`compat-tests/vectors/` and `api/openapi.yaml`; implementers may not edit them to make a test pass. Copyright holder
in every notice: `shunnag`. SPDX expression: `MIT OR Apache-2.0`. The research archive is never part of the repository.

---

## 7. Identifiers and keys (SPEC 1.2, 2.11, C-34)

- Five native id kinds - channel, board, chart, user, notification target - each allocated from `ids.native_start`
  (default 1,000,000) upward by table `id_alloc`, never reused, skipping ids taken by imports. Everything below is
  reserved for imported legacy ids. Channel ids must stay below 2^31. A conflicting import is rejected, never renumbered.
- `writeKey`/`readKey`: generated as 16 lower-case hex from the OS random source; imported: at most 17 bytes of
  printable ASCII without quote, backslash, ampersand or whitespace (warning when not 16 hex).
- `userKey`: generated as 18 lower-case hex; imported 8..48 characters of `[A-Za-z0-9_-]`; the importer warns when
  key + id digits + host length exceeds the 69-byte budget of SPEC 1.2. Created lazily (first visit of the key page or
  import), regenerable, shown masked with reveal/copy.
- `devKey`: 1..20 bytes, at most 4 per channel, unique per user; matched raw, then percent-decoded, then
  case-insensitively; `+` is never a space (T12, 1.8).
- Board view token (S-07): 16 lower-case hex per public board, stored on the board, regenerated each time the board
  becomes public, accepted in the `readKey` parameter only while that board is public and only for channels that the
  board charts.
- All keys are compared in constant time. Keys and the user key are stored readable (the UI must show them); the
  database and backups are therefore as sensitive as a password file, and the docs say so.

---

## 8. Wire layer: how P0 is guaranteed

### 8.1 Class-K route table (the only routes the P0 promise covers)

| Method | Path (each with or without one trailing slash, T11) | SPEC |
|---|---|---|
| POST | `/api/v2/channels/<ch>/data`, `/dataarray`, `/urldataarray` | 1.3-1.6 |
| PUT | `/api/v2/channels/<ch>/data` | 1.9 |
| GET | `/api/v2/channels/<ch>/data` | 1.7 |
| GET | `/api/v2/channels/<ch>` | 1.8 |
| GET | `/api/v2/channels/` with `userKey` [+ `devKey` [+ `level=1`]] | 1.8 |
| DELETE | `/api/v2/channels/<ch>/data` | 1.10 |
| OPTIONS | any `/api/v2` path | T10 |
| any | anything else under `/api/v2` (when the class-R alias is off) | 404 `Not Found` (T16) |

### 8.2 Request side (`internal/wire` reader)

Implements T2, T3, T11-T13, T17 and T18: HTTP/1.0 and 1.1; any or no Host; header
names in any case; CRLF or bare LF line ends; raw `:` in the query; raw space in the target on our own listener
(T12a: method = first token, version = last token when it looks like `HTTP/x.y`); absolute-form targets normalised;
exactly Content-Length body bytes however segmented; chunked request bodies decoded; `Expect: 100-continue` answered
once; body trimmed of ASCII whitespace and BOM by the handler (I2); POST/PUT without Content-Length = empty body.
Limits: request head 16 KiB; body `ingest.max_body_bytes` (413 beyond, connection closed after the reply); head and
body read deadline `http.read_timeout_s` (default 60, minimum 30); `http.max_connections` (default 2048).

### 8.3 Response side (`internal/wire` responder), rules by construction

- Status line `HTTP/1.1 <code> <reason>` for every request version (T3).
- Headers in fixed order: `Content-Type`, `Content-Length`, `Access-Control-Allow-Origin: *`, `Connection: close`,
  `Date`. Never `Transfer-Encoding`, `Content-Encoding`, `Location`, `Set-Cookie`, `Server`, `X-Powered-By`, HSTS (T4, T9, T15).
- Head and body assembled in one buffer and issued with **one write call** for bodies up to 64 KiB; larger read results
  are written head + first chunk together, then the rest without pauses.
- JSON bodies: compact, single line, member order from `compat/encode` (never `encoding/json` map order), numbers by
  `jsnum`, strings escaped as ECMAScript `JSON.stringify` does (no HTML escaping), one trailing LF when
  `compat.trailing_newline` is on (T6, T7). `OK` and error bodies never get a newline (T8).
- After the write: shutdown of the write side, drain unread input for up to 2 s, close (lingering close), so trailing
  bytes from sloppy clients never become a TCP reset that destroys the reply.
- Time to first byte for ingest: p99 under 100 ms on a Raspberry Pi 4 (budget; T14).

The **net/http adapter** calls the same pure handlers for a `/api/v2` request that arrives on a kept-alive connection
opened by a UI request or by a reverse proxy; it sets Content-Length and `Connection: close` explicitly and writes
once. Stock devices always open a fresh connection and therefore always get the wire responder.

### 8.4 Handler semantics

Exactly SPEC sections 1.3-1.11: evaluation order I7; value coercion I8/I9; sparse points I10; location validation I12;
comment cut at 64 code points I13; empty points stored I14; `created` rules C1-C11 including the per-channel
`createdZone`; cross-shape leniency (1.4, 1.5, C-18); non-object bulk elements skipped; partial store at the daily cap;
read precedence, row caps and member order R1-R9; owner/public channel shapes with the member order of SPEC 2.2;
`level=1` reply exactly `{"writeKey":"<key>","ch":"<id>"}`; PUT updates the earliest-inserted row at that
millisecond; DELETE keeps the day counter. Authorisation on reads follows 1.7 with one narrowing (conflict 4): a
browser session is not a credential on `/api/v2`.

Compatibility switches (all runtime settings, each with vectors for every value): `compat.trailing_newline` (on),
`compat.zoneless_t` (`utc`), `compat.daily_cap_status` (`429`), `compat.public_board_implies_public_channel` (off),
`compat.userkey_in_query` (off; affects class-R alias only), `compat.legacy_mgmt_api` (off). No other behaviour
switch is added; contested behaviours that the SPEC settled (unparseable `created`, non-numeric values, no-selector
read) are not configurable.

### 8.5 Guarantee = rules + harness + probe

A release cannot be cut with a red P0 vector (section 19). The same vector runner is compiled into the product as
`tomoshibi probe <base-url>`, which replays the device requests over raw sockets against the user's own deployment and
prints a pass/fail table in Japanese or English; the migration guide tells users to run it before repointing devices.


---

## 9. Storage

### 9.1 Engine

SQLite, WAL mode, one file `<data>/tomoshibi.db`, pure-Go driver. Pragmas: `journal_mode=WAL`,
`synchronous=NORMAL` (`storage.sqlite_synchronous`: `normal` | `full`), `foreign_keys=ON`, `busy_timeout=5000`,
`auto_vacuum=INCREMENTAL` (set before the first table), `journal_size_limit=67108864`, `cache_size=-32000`,
`temp_store=MEMORY`. One dedicated writer connection owned by one goroutine; a pool of 4 read-only connections
(`storage.sqlite_readers`). All timestamps are INTEGER epoch milliseconds UTC.

Write path: every mutation is a closure sent to the writer goroutine, which batches whatever arrived within 5 ms (or
500 points) into one transaction (group commit). An ingest request is answered **after** its transaction commits: 200
means stored. Monitor evaluation, live-hub publication and default-board creation run after the commit, off the
request path. A lock file enforces one process per data directory.

Rejected (unanimous): MongoDB (SSPL, second daemon), InfluxDB/ClickHouse/TimescaleDB as requirements, DuckDB, embedded
KV stores, flat files. PostgreSQL: track M7 (conflict 6).

### 9.2 Points

```sql
CREATE TABLE points (
  ch    INTEGER NOT NULL,            -- channel id
  ts    INTEGER NOT NULL,            -- "created", epoch ms UTC; any value from year 0001 to 9999, 1970-era values are normal
  seq   INTEGER NOT NULL,            -- instance-wide insertion counter: tie-break and row address
  rcv   INTEGER NOT NULL,            -- arrival time, epoch ms (day counter, retention of pre-2000 rows, monitors)
  d1 REAL, d2 REAL, d3 REAL, d4 REAL, d5 REAL, d6 REAL, d7 REAL, d8 REAL,   -- NULL = not sent
  lat REAL, lng REAL,                -- both or neither
  cmnt  TEXT,                        -- NULL = none; at most 64 code points
  hide  INTEGER,                     -- NULL = never set, 0 / 1 once set by a PUT (SPEC R6, C-15)
  batch INTEGER,                     -- NULL = device or UI; else import_batches.id
  PRIMARY KEY (ch, ts, seq)
) WITHOUT ROWID;
```

- The primary key is the only index. Read order `ts DESC, seq DESC` (R1). PUT targets `MIN(seq)` at that `ts` (1.9).
- Expected 60-110 bytes per row; 100 M rows about 6-11 GB. This is a benchmark budget (section 19.4), not a promise.
- Retention (SPEC 2.5): when `retention.days` (instance) or the channel override is set, a nightly job deletes, per
  channel and in bounded batches, rows with `ts < cutoff AND ts >= 2000-01-01`, and rows with
  `ts < 2000-01-01 AND rcv < cutoff`; then incremental vacuum. Default: keep forever.
- "Delete all data" is a batched primary-key range delete; it clears `last_point`, keeps `lastpost` and the day counter (1.10).
- No rollup tables in 1.0; the series endpoint aggregates on read.

### 9.3 Metadata schema (SQLite dialect; migration 0001)

```sql
CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER NOT NULL, updated_by INTEGER);
CREATE TABLE id_alloc (kind TEXT PRIMARY KEY, next INTEGER NOT NULL);   -- 'channel','board','chart','user','notify'

CREATE TABLE users (
  id INTEGER PRIMARY KEY,                    -- uid; native ids from ids.native_start
  email TEXT NOT NULL COLLATE NOCASE UNIQUE,
  name TEXT NOT NULL DEFAULT '',             -- display name, at most 32
  password_hash TEXT,                        -- argon2id PHC string; NULL = cannot log in with a password
  weak_password INTEGER NOT NULL DEFAULT 0,  -- admin-set 6-7 character legacy password (S-03)
  role TEXT NOT NULL DEFAULT 'member',       -- 'admin' | 'member' | 'viewer'
  state TEXT NOT NULL DEFAULT 'active',      -- 'pending' | 'active' | 'disabled'
  user_key TEXT UNIQUE,                      -- NULL until generated or imported
  kiosk_url_login INTEGER NOT NULL DEFAULT 0,
  paid INTEGER NOT NULL DEFAULT 0,           -- imported metadata only
  prop TEXT NOT NULL DEFAULT '[]',
  max_ch INTEGER, max_bd INTEGER, max_ntf INTEGER,   -- NULL = instance default; 0 = unlimited
  locale TEXT NOT NULL DEFAULT 'ja',
  created INTEGER NOT NULL, last_login INTEGER
);
CREATE TABLE user_tokens (                   -- activation, reset, invite, email change; single use
  token_hash BLOB PRIMARY KEY, kind TEXT NOT NULL, user_id INTEGER, payload TEXT,
  expires INTEGER NOT NULL, used_at INTEGER
);
CREATE TABLE sessions (
  id_hash BLOB PRIMARY KEY,
  user_id INTEGER REFERENCES users(id) ON DELETE CASCADE,   -- NULL for kiosk_link sessions (anonymous viewer)
  kind TEXT NOT NULL DEFAULT 'full',         -- 'full' | 'kiosk_view' (view-only, S-03) | 'kiosk_link'
  board_id INTEGER REFERENCES boards(id) ON DELETE CASCADE, -- set for kiosk_link sessions: the only board they may read
  created INTEGER NOT NULL, last_seen INTEGER NOT NULL, expires INTEGER NOT NULL, ip TEXT, ua TEXT
);

CREATE TABLE channels (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id),
  write_key TEXT NOT NULL, read_key TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '', descr TEXT NOT NULL DEFAULT '',      -- 80 / 256
  fields TEXT NOT NULL,                      -- JSON array of 8 {name,color}; color "1".."12", default = field number
  thresh TEXT NOT NULL DEFAULT '{}',         -- {dN: number}; timeline threshold, default 0.5
  public INTEGER NOT NULL DEFAULT 0,         -- key-less API read (1.7 cond. 3)
  showlocation INTEGER NOT NULL DEFAULT 0,
  lat REAL NOT NULL DEFAULT 0, lng REAL NOT NULL DEFAULT 0,           -- [0,0] = unset
  photoid TEXT NOT NULL DEFAULT '', phototitle TEXT NOT NULL DEFAULT '', photo_upload INTEGER,
  bd INTEGER,                                -- default board; NULL only after the owner deleted it
  prop TEXT NOT NULL DEFAULT '[]',
  created_zone TEXT NOT NULL DEFAULT 'auto', -- 'auto' | 'local' | 'utc' (C5a)
  min_interval_ms INTEGER, daily_cap INTEGER, retention_days INTEGER,  -- NULL = instance value
  created INTEGER NOT NULL, modified INTEGER NOT NULL
);
CREATE INDEX channels_user ON channels(user_id);
CREATE TABLE channel_state (                 -- derived, rebuildable; updated in the ingest transaction
  ch INTEGER PRIMARY KEY REFERENCES channels(id) ON DELETE CASCADE,
  lastpost INTEGER NOT NULL DEFAULT 0,       -- arrival of the last accepted ingest; 0 = never (epoch-zero string on the wire)
  last_point TEXT,                           -- JSON of the newest-arrived point incl. synthetic 24-hex _id; NULL = no data
  day TEXT NOT NULL DEFAULT '', day_count INTEGER NOT NULL DEFAULT 0,   -- instance-zone date of the API call (C-16)
  bad_created INTEGER NOT NULL DEFAULT 0,    -- C9 diagnostics counter
  rejected TEXT NOT NULL DEFAULT '{}'        -- counts by reason (too_fast, daily_cap, bad_key, too_large)
);
CREATE TABLE device_keys (
  user_id INTEGER NOT NULL, dev_key TEXT NOT NULL, ch INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
  pos INTEGER NOT NULL, PRIMARY KEY (user_id, dev_key)
);
CREATE INDEX device_keys_ch ON device_keys(ch);

CREATE TABLE boards (
  id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id),
  ch INTEGER,                                -- channel the board was auto-created for
  name TEXT NOT NULL DEFAULT '', descr TEXT NOT NULL DEFAULT '',
  visibility TEXT NOT NULL DEFAULT 'private',-- 'private' | 'members' | 'public' (wire "public" = visibility 'public')
  view_token TEXT,                           -- S-07; set while public
  bgimage TEXT NOT NULL DEFAULT '', bg_upload INTEGER,
  chart_height INTEGER NOT NULL DEFAULT 3,   -- one height per board, minimum 2
  first_time INTEGER NOT NULL DEFAULT 0,     -- default charts not generated yet
  auto_untouched INTEGER NOT NULL DEFAULT 0, -- auto-created default board without manual edits (2.11 repointing rule)
  score INTEGER NOT NULL DEFAULT 0,          -- epoch seconds of the latest data arrival (C-20)
  created INTEGER NOT NULL, modified INTEGER NOT NULL
);
CREATE INDEX boards_user ON boards(user_id);
CREATE INDEX boards_gallery ON boards(visibility, score DESC);
CREATE TABLE charts (
  id INTEGER PRIMARY KEY, board_id INTEGER NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL, ch INTEGER NOT NULL,   -- no FK on ch: charts survive channel deletion ("no channel" state)
  infotype TEXT NOT NULL,                    -- 'data' | 'loc' | 'photo'
  type TEXT NOT NULL DEFAULT 'line',
  name TEXT NOT NULL DEFAULT '',
  left_ INTEGER NOT NULL DEFAULT 0, top_ INTEGER NOT NULL DEFAULT 0, width INTEGER NOT NULL DEFAULT 4,
  opts TEXT NOT NULL DEFAULT '{}',           -- superset of type options as stored by SPEC 2.7 (d1..d8, n, datepick, calc, ...)
  created INTEGER NOT NULL, modified INTEGER NOT NULL
);
CREATE INDEX charts_board ON charts(board_id);
CREATE INDEX charts_ch ON charts(ch);
CREATE TABLE kiosk_links (
  id INTEGER PRIMARY KEY AUTOINCREMENT, token_hash BLOB NOT NULL UNIQUE, board_id INTEGER NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
  label TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL, expires INTEGER, revoked_at INTEGER
);

CREATE TABLE notify_targets (
  id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id),
  name TEXT NOT NULL DEFAULT '', service TEXT NOT NULL,   -- 'slack' | 'webhook' | 'email' | 'line' | 'LINE' (imported, unusable)
  preset TEXT NOT NULL DEFAULT 'generic',    -- webhook payload preset: generic | discord | teams | ntfy
  param_enc BLOB NOT NULL,                   -- encrypted with <data>/secrets.key (XChaCha20-Poly1305)
  created INTEGER NOT NULL
);
CREATE TABLE monitors (
  id INTEGER PRIMARY KEY AUTOINCREMENT, ch INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,                        -- 'alive' (at most one per channel) | 'data'
  pos INTEGER NOT NULL DEFAULT 0,            -- index within dmons
  cfg TEXT NOT NULL,                         -- alive: {alive}; data: {field,num,calc,eval,val1,val2}
  notify_id INTEGER, active INTEGER NOT NULL DEFAULT 0, notified INTEGER NOT NULL DEFAULT 0,
  armed_at INTEGER, updated INTEGER NOT NULL
);
CREATE INDEX monitors_ch ON monitors(ch);
CREATE TABLE outbox (
  id INTEGER PRIMARY KEY AUTOINCREMENT, target_id INTEGER NOT NULL, ch INTEGER, kind TEXT NOT NULL, payload TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0, next_try INTEGER NOT NULL, state TEXT NOT NULL DEFAULT 'pending',  -- pending | sent | failed
  last_error TEXT, created INTEGER NOT NULL, sent_at INTEGER
);
CREATE TABLE uploads (
  id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL, mime TEXT NOT NULL, bytes INTEGER NOT NULL,
  sha256 BLOB NOT NULL, file TEXT NOT NULL, created INTEGER NOT NULL          -- file under <data>/uploads, random name
);
CREATE TABLE import_batches (
  id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL, ch INTEGER NOT NULL, sha256 BLOB NOT NULL,
  filename TEXT NOT NULL, rows INTEGER NOT NULL DEFAULT 0, state TEXT NOT NULL, created INTEGER NOT NULL,   -- preview | committed | rolled_back
  UNIQUE (ch, sha256)
);
CREATE TABLE audit_log (
  id INTEGER PRIMARY KEY AUTOINCREMENT, ts INTEGER NOT NULL, actor INTEGER, action TEXT NOT NULL,
  object TEXT NOT NULL DEFAULT '', detail TEXT NOT NULL DEFAULT '{}', ip TEXT
);
```

Not in 0001 (added by later forward-only migrations when the feature lands): `identities` (OIDC), `api_tokens`,
operator messages (P2), CO2-map flags beyond `prop`. Stored text is raw; escaping happens on output; the five HTML
entities are unescaped once on import (C-22).

### 9.4 Store interface

`internal/store.Store` is frozen in M0: grouped sub-interfaces (`Points`, `Channels`, `Boards`, `Users`, `Monitors`,
`Notify`, `Settings`, `Audit`, `Maintenance`) with context-taking methods and no SQL types in signatures.
`storetest` is the conformance suite (ordering with duplicate and out-of-order timestamps, 1970-era rows, range edges,
day counter across instance-zone midnight, retention predicate, id allocation with imports, concurrent writers).
It runs against `memstore` (pure Go, no files: usable in the Codex sandbox) and `sqlite` (temporary directory).

### 9.5 Safety

- Disk fuse: when free space in the data directory drops below `storage.min_free_mb` (default 200) ingest answers
  `507 Insufficient Storage` (text/plain, same framing) and the admin page shows an alert. This is a Tomoshibi addition
  outside the SPEC status table; a full disk would otherwise corrupt nothing but lose everything silently.
- Start-up refuses a data directory on a network file system (best-effort detection, override flag), runs
  `PRAGMA quick_check` after an unclean stop, and refuses a database newer than the binary.
- Automatic snapshot before any migration (kept until the next successful upgrade).

---

## 10. APIs

### 10.1 `/api/v2` class K: section 8. Frozen by the vector suite.

### 10.2 Native API `/api/t1` (used by the SPA; described by `api/openapi.yaml`, OpenAPI 3.1)

Conventions: JSON; ids are JSON numbers; timestamps ISO-8601 UTC with milliseconds; errors are RFC 9457 problem
documents with a stable `code`; quota errors are `409` with `{"code":"quota_exceeded","limit":"maxCh","max":100}`
(the class-R alias maps them to 416 + `{"maxCh":100}`, SPEC 3.6); PATCH merges (SPEC section 3: partial bodies are
merged); no CORS headers; session cookie only; state-changing calls need header `X-Tomoshibi-Request: 1`, a JSON
content type and a same-origin `Origin`/`Sec-Fetch-Site`. Behavioural rules of SPEC sections 2-4 apply (default board
created inside channel creation and exempt from `maxBd`; `POST /boards {name, ch}` idempotent; monitor input typing of
2.9; chart option objects accept `""`, null, numbers and numeric strings interchangeably).

| Group | Endpoints |
|---|---|
| Instance | `GET /meta` (name, version, locales, sign-up mode, setup-needed flag, map tile settings, limits for the UI, feature flags) |
| Setup | `POST /setup` `{code, email, password, name, timezone}` |
| Session | `POST /session` `{email, password}`, `GET /session`, `DELETE /session`, `GET /me/sessions`, `DELETE /me/sessions/{id}` |
| Account | `POST /signup`, `POST /signup/activate` `{token}`, `POST /password/forgot`, `POST /password/reset`, `POST /invites/accept`, `GET/PATCH /me` (name, locale, kiosk_url_login), `POST /me/password`, `POST /me/email`, `POST /me/user-key` (generate/regenerate), `GET /me/user-key` (reveal, audited), `DELETE /me` |
| Channels | `GET /channels`, `POST /channels`, `GET/PATCH/DELETE /channels/{ch}`, `GET /channels/{ch}/keys` (reveal, audited), `POST /channels/{ch}/keys/{read\|write}/regenerate`, `PUT /channels/{ch}/device-keys`, `GET /channels/{ch}/diagnostics` (receive log, counters, last source) |
| Points | `GET /channels/{ch}/points` (`n`, `skip`, `date`, `start`, `end`; rows carry `ts` and `seq`), `PATCH /channels/{ch}/points/{ts}/{seq}` `{cmnt, hide}`, `DELETE /channels/{ch}/points` (all data) |
| Series | `GET /channels/{ch}/series` (`mode=latest\|day\|range`, `n` at most `read.max_rows`, `skip`, `date`, `start`, `end`, `after_seq` for incremental polling, `fields`, `bucket_min=10\|15\|20\|30\|60`, `agg=average\|sum`, `tz` = viewer IANA zone; hidden rows excluded when aggregating; average divides by rows that have the field) |
| Export / import | `GET /channels/{ch}/export.csv` (`start`, `end` or all; `time=utc\|local`; `hide_column`; `spreadsheet_safe`; streamed; file name `data<ch>.csv`; format SPEC 4.8), `POST /channels/{ch}/imports` (multipart; returns a preview), `POST /imports/{id}/commit`, `GET /imports/{id}`, `DELETE /imports/{id}` (rollback) |
| Boards | `GET /boards?scope=my\|members`, `POST /boards`, `GET/PATCH/DELETE /boards/{id}`, `PATCH /boards/{id}/layout` (tile positions and `chartHeight` in one request per gesture), `GET /boards/{id}/events` (SSE: `point`, `monitor`, `ping`), `GET /gallery?page=` (16 per page, by score) |
| Charts | `GET /boards/{id}/charts`, `POST /boards/{id}/charts`, `GET/PATCH/DELETE /charts/{id}`, `GET /charts/{id}/data` (same parameters as Series; authorised by **board** visibility, so anonymous viewers of a public board never need a key) |
| Kiosk | `GET/POST /boards/{id}/kiosk-links`, `DELETE /kiosk-links/{id}`, `POST /kiosk/{token}/session` (exchanges the link for a view session) |
| Monitors | `GET/PUT/DELETE /channels/{ch}/monitors/alive`, `GET/POST /channels/{ch}/monitors/data`, `PATCH/DELETE /channels/{ch}/monitors/data/{index}` |
| Notifications | `GET/POST /notify-targets`, `PATCH/DELETE /notify-targets/{id}`, `POST /notify-targets/{id}/test`, `GET /notify-targets/{id}/log` |
| Uploads | `POST /uploads` (PNG/JPEG/WebP, re-validated by content, at most `uploads.max_bytes`), `DELETE /uploads/{id}`; files are served at `/u/{id}` with a fixed type and `nosniff` |
| Admin | `GET/POST /admin/users`, `PATCH/DELETE /admin/users/{id}`, `POST /admin/users/{id}/reset-link`, `POST /admin/invites`, `GET/PATCH /admin/settings`, `GET /admin/channels`, `POST /admin/import/channels` (one channel or a manifest: id, keys, owner, field names, device keys, user key), `POST /admin/import/boards` (board and chart ids), `GET /admin/unclaimed`, `POST /admin/unclaimed/{ch}/adopt`, `DELETE /admin/unclaimed/{ch}`, `GET /admin/system`, `GET /admin/audit`, `GET/POST /admin/backups`, `GET /admin/backups/{name}`, `POST /admin/smtp/test` |

### 10.3 Class-R alias (`internal/legacyapi`, `compat.legacy_mgmt_api`, default off)

When on, the calls of SPEC 3.1-3.5 marked R are served under `/api/v2` with the SPEC's paths and JSON shapes (ids as
strings, 416 quota bodies, `readKey` injected into chart objects: real key for the owner, view token otherwise) by
mapping onto the same `internal/api` services. Authentication: the user key in `Authorization: Bearer` or the JSON
body; the `?userKey=` query form only with `compat.userkey_in_query`. Never a cookie (conflict 4). Class X
(`GET /user?email=&password=`) is never implemented; P2 rows (`/msgs`, `prop=co2map`) are not implemented in 1.0.
The package is small and is built in M4 only if the owner approves (section 24, decision 1).

### 10.4 Legacy URL shapes (`internal/legacyurl`, SPEC 4.1)

Every path of the SPEC 4.1 table answers with a same-origin 302 that keeps the query string, on the UI path only:

| Original path | SPA route |
|---|---|
| `/bd/board.html?id=N` | `/boards/N` |
| `/bd/chart.html`, `map.html`, `location.html`, `photo.html`, `number.html` with `bd=`, `chart=` [`n`, `date`, `skip`] | `/boards/{bd}/tiles/{chart}` (stand-alone tile; framing per `ui.tile_framing`) |
| `/bd/openBoard.html`, `/ch/publicChannels.html` | `/gallery` |
| `/bd/boards.html`, `/bd/bdSetting.html?id=` | `/boards`, `/boards/{id}/settings` |
| `/ch/channels.html`, `/ch/chSetting.html?id=`, `/ch/devKey.html` | `/channels`, `/channels/{id}/settings`, `/device-keys` |
| `/ch/channel.html?id=` | default board of that channel if the viewer may see it, else the "private" page |
| `/ch/alive.html`, `/ch/dmon.html`, `/ntf/notify.html` | `/monitors/alive`, `/monitors/data`, `/notify` |
| `/usr/login.html` [`boardId=` or `board=`] | `/login?next=/boards/N`; with `email` and `password`: S-03 handler (11.5) |
| `/usr/signup.html`, `mailsent.html`, `forget.html`, `reset.html?t=`, `activate.html?t=`, `update.html`, `msgs.html`, `logout.html` | `/signup`, `/signup/sent`, `/password/forgot`, `/password/reset?t=`, `/activate?t=`, `/profile`, `/profile`, `/logout` |

---

## 11. Authentication and security

### 11.1 Two trust domains

| | Device API `/api/v2` | Web UI and `/api/t1` |
|---|---|---|
| Credential | write key, read key or view token, user key | session cookie (or kiosk link exchanged for a view session) |
| Transport | HTTP and HTTPS, identical | HTTPS recommended; HTTP allowed on a LAN with a standing notice |
| CORS | `*`, never credentials | none |
| Cookies | never read, never set | `HttpOnly`, `SameSite=Lax`; `Secure` and the `__Host-` prefix when the request arrived over TLS |

### 11.2 Accounts, sessions, bootstrap

- Roles: `admin` (instance settings, users, import/adopt, all channels), `member` (own channels, boards, monitors,
  targets; sees boards with visibility `members`), `viewer` (read-only: boards with visibility `members` or `public`).
- Passwords: argon2id (start parameters memory 19 MiB, 2 passes, 1 lane; calibrated for a Raspberry Pi 4 in M2),
  minimum length 8 (SPEC 2.1), rejected when equal to the e-mail address or on a small in-repo deny list; admin may set a
  6-7 character legacy password (flag `weak_password`). Login throttled per account and per source with growing delays,
  no hard lockout. Identical responses for known and unknown addresses (S-05).
- Sign-up: `auth.signup` = `closed` (default: admins create users or copy invitation links), `invite`, `open` (needs
  SMTP; activation link valid 24 h). Without SMTP every flow has a copy-the-link or CLI variant (SPEC 4.3 item 7).
- First run: the server prints a setup URL with a one-time code (valid until used) to console and log and writes it
  to `<data>/setup-code.txt`; `/setup` creates the instance owner and asks for the time zone (default `Asia/Tokyo`)
  and the map tile choice. No exemption by source address. Unattended: `TOMOSHIBI_SETUP_ADMIN_EMAIL` and
  `TOMOSHIBI_SETUP_ADMIN_PASSWORD_FILE`, or `tomoshibi user create --admin`.
- Sessions: 256-bit random token, stored as SHA-256, idle 14 days (`auth.session_idle_h` = 336), absolute 90 days
  (`auth.session_max_h` = 2160), rotated at login, listed and revocable.
- Canonical origin: because any Host is accepted, links in mails and notifications, the cookie scope and the Origin
  check use `server.public_url`. Until it is set (LAN quick start) the UI works on whatever address the browser used
  (Origin compared with the request's own scheme and host), and link-generating features show the link for manual copying.

### 11.3 Device-key hardening

Constant-time comparison; unknown channel and wrong key share the code path up to the status; failed-key counters per
(source, channel) shown to owner and admin; optional throttle `ingest.failed_key_throttle` (off); a request with a
valid key is never throttled; one-click regeneration with a warning that devices must be updated; "last seen from"
per channel, labelled unreliable behind NAT, Docker port mapping or a proxy; access logs redact `readKey`, `userKey`,
`writeKey`, `password`, `email`, `token` query values and never contain bodies (S-02).

### 11.4 Web hardening

CSP: `default-src 'self'`; no inline script; `img-src 'self' data: https:` plus the configured tile host;
`frame-ancestors 'self'`, relaxed to `*` only for stand-alone tile pages of public boards when
`ui.tile_framing = public`; `X-Content-Type-Options: nosniff`; `Referrer-Policy: no-referrer`. No stored value is ever
rendered as HTML; pasted "embed code" is reduced to a validated https URL (S-11); the three share-link rewrites of SPEC
4.10 are pure functions. Secrets at rest (notification parameters, SMTP password) are encrypted with
`<data>/secrets.key` (generated on first start, mode 0600). Admin listings never contain user keys (S-10). Audit log
for logins, key reveal/regeneration, imports, adoption, data deletion, role and settings changes.

### 11.5 Kiosks (S-03)

- Preferred: kiosk link `/k/<128-bit token>` per board, created in board settings, revocable, optional expiry; the
  token is exchanged for a view session bound to that board and removed from the address bar.
- Legacy URL: `/usr/login.html?email=..&password=..&boardId=N`. Instance setting `auth.legacy_kiosk_login` =
  `per_user` (default) or `forbid`; per-user switch off by default. For an opted-in user with correct credentials: a
  `kiosk_view` session (view-only, that user's boards) and a redirect to the board. Otherwise an explanation page
  that never echoes the credentials and, after a normal login, offers the ready-made kiosk link. The handler is
  rate-limited and its query string is never logged.

### 11.6 Public boards

Readable by link without login when `public.boards` is on (default on); gallery listing `public.gallery` (default
**off** for a company instance; SPEC allows disabling); `public.require_login` (intranet mode, default off). Payloads
for non-owners never contain keys, e-mail addresses or channel settings beyond names and colours. A short privacy
warning is shown when publishing (SPEC 4.9).


---

## 12. Frontend

### 12.1 Shape

A single-page app embedded in the binary (`go:embed`, hashed file names, immutable caching; a stub page is embedded
when `web/dist` is absent so Go-only work still builds). It calls `/api/t1` only and never holds a key it does not
display. Japanese is the default locale, English second. All texts, icons, colours of the chrome, marker artwork and
layout are original work; functional vocabulary that users know (channel, board, read key, write key, device key) is
kept. Responsive from phone to wall display; dark mode.

Routes: `/setup`, `/login`, `/signup`, `/activate`, `/password/*`, `/channels`, `/channels/:ch/settings`, `/device-keys`,
`/boards`, `/boards/:id`, `/boards/:id/settings`, `/boards/:id/tiles/:chart`, `/gallery`, `/monitors/alive`,
`/monitors/data`, `/notify`, `/profile`, `/admin/{users,settings,import,adopt,system,audit,backups}`, `/k/:token`, `/help/*`.

### 12.2 Chart types (SPEC 4.7; all twelve plus the number tile)

| `type` | Rendering | Notes |
|---|---|---|
| `line`, `smooth` | ECharts line on a time axis | per-field left/right axis, min/max, log; field colour; legend below; viewer-local time; date shown when the span exceeds a day |
| `column`, `stackedcolumn` | ECharts bar on a time axis, `stack` | |
| `scatter` | ECharts scatter | exactly one x (`"0"`) and one y (`"1"`) field; tooltip = local time + all values; no comments |
| `timeline` | ECharts custom series, one row per field | bar from the first sample >= threshold to the next sample below it; threshold `channel.thresh[dN]`, default 0.5 |
| `state` | ECharts custom series | state = floor(value); 0 draws nothing; 1..64 from `palette/state.json`; above 64 wraps as ((s-1) mod 64)+1 |
| `gauge` | ECharts gauge per selected field | latest value; range default 0..100; green/yellow/red zones in percent of the range |
| `bar` | ECharts bar, one bar per field | latest value printed on the bar |
| `list` | virtualised HTML table | newest first; owner toggles hide and edits the comment (PATCH point) |
| `boxplot` | ECharts boxplot | d1..d5 = min, Q1, median, Q3, max per point; no statistics computed |
| `map` | Leaflet markers | non-hidden located points; popup; ten-step heat colour per SPEC 4.7 arithmetic and `palette/heat.json` |
| `number` | DOM tile | latest value of each selected field (SPEC makes the unfinished original type a real tile) |
| `loc`, `photo` tiles | Leaflet single marker; image | messages when unset |

Common rules: hidden points skipped everywhere except the list; comment markers on the lowest-numbered displayed
series (not on aggregated or scatter charts); count mode (default 300, capped at `read.max_rows`) with older/newer
paging by `skip`, or date mode with a date picker (week starts Monday); viewer-side controls are not persisted and work
for anonymous viewers; validation rules of SPEC 4.7. Aggregation is computed by the server series endpoint in the
viewer's zone (conflict 17). Each chart package = pure option builder (unit-tested with snapshots) + component +
fixture data + one visual test.

### 12.3 Boards (SPEC 4.5)

12-column grid of square cells; per-tile `left`, `top`, `width`; **one height per board** (`chartHeight`); overlap
allowed with `zindex` and `opacity` over an optional background image; owner drag by header and resize from the corner
on wide screens (snap, minimum 2 x 2; a resize changes the board height); pointer-event drag/resize written in-repo;
single-column layout ordered by (`top`, `left`) on narrow screens showing all tiles; at most 12 tiles (quota);
placeholder tile for "add chart"; tile kinds data / location / photo fixed at creation; one failing tile never breaks
the board (error boundary per tile). First-time default charts are created server-side at first data arrival or first
view, whichever comes first: one line chart per field present in the newest point, three per row.

### 12.4 Data flow and refresh (SPEC 4.6)

Initial load through `/api/t1/charts/{id}/data`; live updates by SSE per board (events carry channel id, `seq` and the
new row; tiles showing past data ignore them); when the stream fails, incremental polling with `after_seq` on a
schedule of our own: median of recent arrival intervals, bounded by `ui.poll_min_s` (5) and `ui.poll_max_s` (300);
hidden tabs stop and resynchronise on return; gauge, bar and number tiles load only the newest points.

### 12.5 Maps

Leaflet bundled. Settings `map.tiles` = `osm` | `custom` | `none`, `map.tile_url`, `map.attribution`, `map.max_zoom`,
`map.default_center`. `osm` = the OpenStreetMap standard tile server with attribution; the setup wizard states that it
needs internet access and is subject to that server's usage policy, and offers `none`. `none` (offline sites) draws
markers on a blank canvas with a coordinate grid and scale bar. The CSP image source list is derived from the tile host.

### 12.6 Palettes

`internal/palette/field.json` (12 entries, SPEC A.1), `state.json` (64 entries generated by the rule of SPEC A.2),
`heat.json` (10 entries, SPEC A.3). Each can be overridden by a file in the data directory. Nothing is copied from the
original frontend; A.1 awaits the owner's review (section 24, decision 2).

---

## 13. Monitors and notifications

### 13.1 Monitors (SPEC 2.9, 4.11, C-24)

- Receive monitor: one per channel; interval 1..10080 minutes; fires exactly once when the monitor is on and nothing
  arrived for the interval; the latch clears on the next arrival or on edit/switch; a never-posted channel is measured
  from switch-on; checker tick 30 s (at most 60 s late); optional "data resumed" message. Editing keeps the switch state.
- Data monitor: several rules per channel; field, aggregate (`avg` with alias `average`, `min`, `max`, `sum`) of the
  newest N (1..10) non-hidden points carrying the field, eight conditions, one or two values; evaluated after every
  accepted ingest request (never for imports); fires on entering the condition, re-arms when it clears.
- No paid gating. Engine state lives in `monitors` and is restored at start.

### 13.2 Targets (SPEC 2.8)

| `service` | Mechanism |
|---|---|
| `slack` | Slack-compatible incoming webhook (also Mattermost, Rocket.Chat) |
| `webhook` | HTTP POST of JSON; presets `generic` (optional HMAC-SHA256 signature header), `discord`, `teams`, `ntfy` |
| `email` | SMTP, only when instance SMTP is configured |
| `line` | LINE Messaging API push with the user's own channel access token and recipient id. LINE Notify ended on 2025-03-31 and is not offered; the docs do not quote LINE quotas or prices as facts and link to LINE's own pages |
| `LINE` (imported) | kept, marked unusable, with an explanation |

Message texts are our own, ja/en, with variables (channel name and id, field name, value, condition, time in the
instance zone, board link from `server.public_url`). Every target has a test button that reports the remote result.

### 13.3 Delivery

Persistent outbox; 3 attempts with backoff (10 s, 60 s, 300 s); per-target rate cap (default 1 message per 10 s);
delivery log on the targets page; ingest latency never depends on delivery. Outbound policy (S-12): http/https only;
DNS resolved once and the connection pinned to that address; no redirects; 10 s timeout; response body capped at
64 KiB; loopback, link-local and cloud-metadata addresses always refused; private ranges allowed by default
(`notify.allow_private_targets = true`, since on-prem hooks are legitimate) and refused when the admin turns it off.

---

## 14. Import, adoption and redirection

### 14.1 Channel, key and board import (SPEC 2.11; admin only)

UI wizard, CLI (`tomoshibi channel import --id N --write-key K [--read-key R] [--owner EMAIL] ...`) and a manifest
(CSV or TOML: channel id, name, write key, read key, field names, device keys, owner, user key, board ids, chart ids).
Validation per section 7. A missing read key is generated. Importing a channel creates its default board when none is
imported; a later import of the legacy board repoints `bd` and removes the auto-created board if untouched (2.11).
Conflicts are rejected with a clear message; nothing is renumbered. Nothing in the product ever contacts the original host.

### 14.2 Data import (Tomoshibi addition)

Inputs: (1) CSV files that users downloaded from the original service, in every documented variant: with or without
BOM; CRLF or LF; first header `created` or the older Japanese time header; columns 2-9 are d1..d8 **by position** (header
texts are offered as field names); optional `lat,lng`; optional trailing comment present only on some rows (ragged, never
quoted: everything beyond the expected column count is re-joined as the comment); time cell either ISO UTC or a
locale string with appended milliseconds; (2) JSON arrays as returned by the read API; (3) Tomoshibi's own CSV and
NDJSON exports. The wizard previews the first parsed rows in local and UTC time and asks for the zone (default
instance zone). Imports bypass limits, the day counter, monitors and live push; `lastpost` is not moved. Idempotence:
a file is refused when its SHA-256 is already recorded for the channel; by default a row identical to an existing row
(same channel, timestamp and values) is skipped; a batch can be rolled back by id.

### 14.3 Adopt mode (conflict 13)

`migration.adopt` (default off; the setup wizard offers to enable it for 14 days; `migration.adopt_until` is mandatory
and at most 30 days ahead). While on, a POST for an **unknown channel id** from an allowed source
(`migration.adopt_sources`, default private ranges) is recorded **in memory only** (at most 1000 entries): channel id,
the presented write key, source address, first/last seen, count; read keys and user keys seen in GET/DELETE requests
for the same id are attached. **The wire answer stays the SPEC's 404.** The admin page "devices knocking" shows the
entries with masked keys; one click creates the channel with that id and key (audited), after which the device's next
post succeeds. Points sent before adoption are not buffered. The list is dropped at restart and when the window ends.
The setup wizard compares the address the browser reports with the one the server sees and warns when all clients
appear as one address (Docker Desktop, proxy), because the source filter is then meaningless.

### 14.4 Redirecting devices (guide content; SPEC Appendix B.2)

| Group | Works without reflashing when | Product support |
|---|---|---|
| A: http + host name | the LAN resolver answers the original host name with the instance address | port 80, any Host; router, Pi-hole, AdGuard Home and dnsmasq recipes; `compose.lan-dns.yaml` example; `doctor` checks what the name resolves to |
| B: http + IP literal | the site router routes or NATs that address to the instance | recipe (secondary address + static route, or DNAT); Host is ignored |
| C: https + host name | never transparently (S-16) | per-client one-line base-URL change documented; our own `clients/` helpers |
| D: cloud-originated senders | never by LAN means | public instance with a valid certificate + callback URL edit; the install chooser says a LAN-only instance cannot receive them |
| E: kiosk displays | board id imported; public board or opted-in URL login | section 11.5 |

The guide states plainly that the original host name and address are not ours: if either is reassigned, un-migrated
devices will send their keys to a stranger in clear text, so migrating and rotating keys at the next reflash matters.

---

## 15. Configuration

### 15.1 Two tiers

- **Bootstrap** (flag > environment `TOMOSHIBI_<SECTION>_<KEY>` > `<data>/tomoshibi.toml` > default): needed before
  the database opens. A fresh install needs none.
- **Runtime settings** (table `settings`, edited in the admin UI, audited): everything else. Any runtime setting can
  be pinned from the file or environment and is then shown read-only. `tomoshibi config print-defaults` and the docs
  reference page are generated from the same struct tags.

### 15.2 Bootstrap keys

| Key | Default | Notes |
|---|---|---|
| `storage.data_dir` | .deb: `/var/lib/tomoshibi`; container: `/data`; Windows: `%ProgramData%\Tomoshibi`; bare binary: `./tomoshibi-data` | printed at every start; interactive and service mode share it |
| `storage.engine` | `sqlite` | `postgres` from M7 |
| `storage.sqlite_synchronous`, `storage.sqlite_readers`, `storage.min_free_mb` | `normal`, 4, 200 | |
| `http.listen` | `[":80"]` (container `[":8080"]`) | list; extra plain listeners go here |
| `http.read_timeout_s`, `http.max_connections`, `http.trusted_proxies`, `http.ui_redirect_https` | 60, 2048, `[]`, false | T17 |
| `tls.mode` | `off` | one of `off`, `acme`, `files`, `selfsigned` |
| `tls.listen`, `tls.hosts`, `tls.acme_email`, `tls.cert_file`, `tls.key_file` | `:443` (container `:8443`), -, -, -, - | ACME HTTP-01 answered on our own port 80, TLS-ALPN-01 on 443 |
| `server.public_url` | unset | canonical origin (11.2) |
| `admin.listen` | unset | metrics and pprof |
| `log.level`, `log.format`, `log.access` | `info`, `text`, true | Windows adds a rotating file |
| `setup.admin_email`, `setup.admin_password_file` | unset | unattended bootstrap |

### 15.3 Runtime settings and default limits (SPEC names kept where the SPEC names a key)

| Key | Default | "compat-strict" profile | SPEC |
|---|---|---|---|
| `instance.name`, `instance.timezone`, `instance.default_locale` | `Tomoshibi`, `Asia/Tokyo`, `ja` | | Terms |
| `ids.native_start` | 1000000 | | C-34 |
| `ingest.max_body_bytes` | 2097152 | 102400 | I3 |
| `ingest.min_interval_ms` (per-channel override) | 0 (off) | 5000 | C-07 |
| `ingest.daily_cap` (per-channel override) | 0 (unlimited) | 3000 | C-08 |
| `ingest.failed_key_throttle` | `off` | | S-14 |
| `read.max_rows` | 3000 | 3000 | C-11 |
| `read.max_rows_range` | 100000 | | C-11 |
| `compat.trailing_newline` | on | off | T7 |
| `compat.zoneless_t` | `utc` | | C6 |
| `compat.daily_cap_status` | 429 | | C-08 |
| `compat.public_board_implies_public_channel` | off | | 1.7 |
| `compat.legacy_mgmt_api`, `compat.userkey_in_query` | off, off | | section 3 |
| `quota.max_ch`, `quota.max_bd`, `quota.max_charts`, `quota.max_ntf` (per-user override; 0 = unlimited) | 100, 100, 12, 20 | 8, 12, 12, 20 | 5.1 |
| `quota.devkeys_per_channel` / device key length | 4 / 20 | | 2.3 |
| name lengths (channel, field, board 80; descriptions 256; chart, user, target 32; comment 64 code points) | fixed | | 5.1 |
| `monitor.data_max_n`, `monitor.alive_min_minutes`, `monitor.alive_max_minutes` | 10, 1, 10080 | | 5.1 |
| `retention.days` (per-channel override) | 0 (forever) | | 2.5 |
| `auth.signup`, `auth.password_min`, `auth.session_idle_h`, `auth.session_max_h`, `auth.legacy_kiosk_login` | `closed`, 8, 336, 2160, `per_user` | | 2.1, S-03 |
| `public.boards`, `public.gallery`, `public.require_login` | on, off, off | | 4.9 |
| `ui.tile_framing`, `ui.poll_min_s`, `ui.poll_max_s` | `public`, 5, 300 | | 4.1, 4.6 |
| `map.tiles`, `map.tile_url`, `map.attribution`, `map.max_zoom`, `map.default_center` | chosen in the setup wizard (`osm` or `none`), OSM template, OSM attribution, 19, wizard | | section 4 |
| `smtp.host`, `smtp.port`, `smtp.user`, `smtp.password`, `smtp.from`, `smtp.tls` | unset | | |
| `notify.allow_private_targets` | true | | S-12 |
| `uploads.max_bytes` | 5242880 | | 4.10 |
| `migration.adopt`, `migration.adopt_until`, `migration.adopt_sources` | off, -, `["private"]` | | 14.3 |
| `backup.schedule`, `backup.keep_daily`, `backup.keep_weekly`, `backup.dir` | `daily`, 7, 4, `<data>/backups` | | S-15 |
| `update.check` | off | | contacts GitHub only when enabled |

One switch in the admin UI applies the "compat-strict" profile (SPEC 1.6) for people who want the original limits.

---

## 16. Deployment artifacts

### 16.1 Container image

`ghcr.io/shunnag/tomoshibi`, linux/amd64, linux/arm64, linux/arm/v7; distroless static base, non-root user, volume
`/data`, listens on 8080 and 8443, `HEALTHCHECK` = `tomoshibi healthcheck`. Tags: exact version, minor, `latest` for
stable only, `edge` from main.

### 16.2 Files shipped in `deploy/`

| File | Purpose |
|---|---|
| `docker/Dockerfile` | multi-stage: web build, Go build, distroless runtime |
| `compose/compose.yaml` | beginner path: one service, `80:8080` published, named volume `tomoshibi-data` |
| `compose/compose.https.yaml` | overlay: publishes `443:8443`, sets `TOMOSHIBI_TLS_MODE=acme` and `TOMOSHIBI_TLS_HOSTS` from `.env`; no sidecar |
| `compose/compose.proxy-caddy.yaml` + `proxy/Caddyfile` | reference for people who must share ports: no automatic redirect for `/api/`, catch-all host, no compression, buffering on, upstream HTTP/1.1, read timeouts >= 60 s |
| `compose/compose.proxy-nginx.yaml` + `proxy/nginx.conf` | same for nginx |
| `compose/compose.lan-dns.yaml` + `dns/README.ja.md` | example resolver container answering the original host name with the instance address (image and config: pin in M5) |
| `compose/.env.example` | commented in Japanese and English |
| `systemd/tomoshibi.service` | dedicated user, `StateDirectory=tomoshibi`, `AmbientCapabilities=CAP_NET_BIND_SERVICE`, sandboxing directives |
| `deb/` (nFPM config) | `.deb` for arm64, armhf, amd64 |
| `windows/README.ja.txt`, `windows/start.cmd` | zip contents next to `tomoshibi.exe` |
| `cloud/vps-cloud-init.yaml` | reference VPS recipe (Docker + compose + HTTPS overlay + firewall 80/443) |
| `compose/compose.postgres.yaml` | added in M7 |

A proxy outside the two reference configurations voids the device-compatibility promise until `tomoshibi probe` passes.

### 16.3 Single binary

linux amd64/arm64/armv7, windows amd64/arm64, macOS arm64/amd64; armv6 best effort (decided by spike S2). Checksums,
SBOM, signatures. `tomoshibi` with no arguments serves with zero configuration.

### 16.4 Raspberry Pi and Debian

`.deb` (recommended: no Docker, lowest memory) or Docker. Guide: fixed address, data on USB/SSD rather than the SD
card, scheduled backup to a second device, DNS override step.

### 16.5 Windows

Zip with `tomoshibi.exe` and a short Japanese read-me. Double-click starts the server, prints the address and setup
URL and opens the browser. `tomoshibi service install` (elevated) registers a Windows service using the same
`%ProgramData%\Tomoshibi` directory. `doctor` checks whether port 80 is held by other software and whether the
firewall allows inbound connections. The executable is unsigned in 0.x (section 24, decision 9).

### 16.6 Cloud

Selection rule (company-scale): a plain-HTTP request to port 80 must reach the application unmodified and be answered
without a redirect and with Content-Length framing. Reference recipe for 1.0: **any VPS with the compose file and the
HTTPS overlay**. Container platforms with their own HTTP front end and tunnel/CDN products are listed in the docs only
with a dated `probe` result; until tested they are labelled "untested: suitable only for clients you reconfigure".
Serverless functions are unsupported. Kubernetes manifests are post-1.0.

---

## 17. Operations

### 17.1 Backup and export

- Nightly online snapshot (`VACUUM INTO`, or the driver's online-backup API if spike S2 finds it exposed) plus uploads,
  `tomoshibi.toml` and `secrets.key` into one `.tar.gz` under `backup.dir`; keep 7 daily and 4 weekly; the admin page
  shows the last result and warns after 48 h without success or when disk space is short.
- `tomoshibi backup create --to <path>`, `backup restore <file>` (into an empty data directory only).
- `tomoshibi dump` / `load`: engine-neutral NDJSON per table (gzip): the SQLite-to-PostgreSQL path and the downgrade
  escape hatch. `tomoshibi export all`: per-channel CSV and settings JSON in a zip ("your data is never trapped").
- Docs give three copy-off recipes (USB disk on a Pi, NAS share, rclone to cloud storage).

### 17.2 Upgrades

Forward-only numbered migrations embedded in the binary, applied at start after an automatic snapshot. Semantic
versioning: `/api/v2` behaviour and config keys are stable within a major version; a changed compat default is
announced in a mandatory "compatibility" section of the release notes and is overridable. Docker:
`docker compose pull && docker compose up -d`; Debian/Pi: install the new `.deb`; Windows: replace the exe. CI
upgrades a fixture database of every released version to head and then runs the vectors.

### 17.3 Diagnostics

- `tomoshibi doctor`: ports, what the original host name resolves to from this machine, clock, disk, data-directory
  type, permissions; plain Japanese/English findings with next steps. `tomoshibi probe <url>`: section 8.5.
- Per-channel **receive log** (in-memory ring, last 50 requests, 7 days): time, endpoint, status, reason ("wrong
  write key", "body is not JSON", "too fast"), source, parsed result; keys masked to 4 characters.
- Admin "unmatched posts" / "devices knocking" (14.3) and "system" (version, database size, rows, points per day,
  last backup, listener and TLS state, clock warning).
- `/healthz` (process and database). Logs: `slog` text or JSON to stdout, one line per `/api/v2` request without keys.

---

## 18. Documentation to write (Japanese first, English mirror; embedded at `/help`)

| File (under `docs/ja/`) | Content |
|---|---|
| `index.md` | what Tomoshibi is, "which install fits me" chooser (LAN-only vs public; device groups A-E) |
| `quickstart-raspberrypi.md`, `quickstart-windows.md`, `quickstart-docker.md`, `quickstart-vps-https.md` | one screen each, with screenshots produced by the E2E tests |
| `migration/overview.md` | decision chart by device type; what works without reflashing and what cannot |
| `migration/import-channels.md` | bring your channel id and keys; manifest format; adopt mode |
| `migration/dns-override.md`, `migration/ip-redirect.md` | router, Pi-hole, AdGuard Home, dnsmasq recipes; static route / DNAT recipe; `probe` |
| `migration/change-host.md` | one-line host change per official and third-party client; our `clients/` helpers |
| `migration/import-data.md`, `migration/kiosk.md`, `migration/notifications.md` | CSV import; kiosk link vs legacy URL; LINE Notify replacement |
| `devices/` (`arduino-esp32.md`, `m5stack.md`, `micropython.md`, `raspberrypi-python.md`, `node-red.md`, `curl.md`) | device recipes written from scratch; MicroPython note on `start`/`end` (T12a) |
| `guide/` (`channels.md`, `boards.md`, `charts.md`, `csv.md`, `monitors.md`, `notifications.md`, `public-boards.md`, `users.md`) | feature guide |
| `ops/` (`backup.md`, `upgrade.md`, `move.md`, `https.md`, `reverse-proxy.md`, `security.md`, `troubleshooting.md`, `faq.md`) | operations; threat model in plain words (clear-text keys, trusted networks) |
| `reference/` (`config.md` generated, `api-v2.md`, `api-t1.md` generated from OpenAPI, `limits.md`, `compatibility.md`) | reference; evidence level per behaviour |

Repository documents: `README.md` (ja + en), `CLEANROOM.md`, `SECURITY.md`, `CONTRIBUTING.md`, `NOTICE`,
`THIRD_PARTY_NOTICES` (generated), `spec/COMPAT-MATRIX.md`, `spec/hardware-pass.md`. All text is written fresh; the
original site's documentation is not translated, quoted or closely paraphrased. Wording about the original service is
factual "compatible with" only; no logo, no screenshots of the original.


---

## 19. Test strategy

### 19.1 Compatibility harness (`compat-tests/`), the release gate

| Layer | What | Needs | Gate |
|---|---|---|---|
| 1 Byte-level vectors | YAML: precondition (channels, keys, settings, clock), raw request bytes (optionally split into TCP writes with pauses), assertions on raw response bytes (status-line literal, required and forbidden headers, exact body, number of writes, server-side close, time to first byte) and on stored rows. Two modes from the same files: **in-process** over `net.Pipe` (no socket: runs in the Codex sandbox) and **TCP** on loopback (adds segmentation, write counting, lingering close, teardown) | nothing / loopback sockets | every PR; Linux, macOS, Windows |
| 2 Device parser simulators | our own code written from SPEC section 1 and Appendix C: status search by literal, header skip, single line up to LF, substring extraction of id and key into a 20-byte buffer, the fixed-pattern read parse. Every class-K response of layer 1 is fed through them | nothing | every PR |
| 3 Real clients, unmodified | Docker network where the server owns the original host name and, on an isolated internal network, the legacy IP literal. Clients are fetched at pinned revisions at test time and never committed: official Python module (CPython and MicroPython unix port), both generations of the official Node library, the Node-RED node, the third-party Go client's own live-test suite, the third-party Java client, and the official Arduino library at several tags compiled for the host against `compat-tests/arduino-host` | network + Docker (GitHub-hosted Linux) | nightly; must be green within 24 h of a release; results in `spec/COMPAT-MATRIX.md` |
| 4 Topologies | layers 1-2 over TCP against: bare binary, container image, `compose.yaml`, HTTPS overlay with Pebble, Caddy reference, nginx reference (raw-space case excluded through proxies, T12a) | Docker | merge to main and release |
| 5 Hardware pass | real ESP8266, ESP32 and M5Stack with unmodified sample sketches on old and current library versions through a router DNS override; one IP-literal device behind a static route; measures the read stall with and without the trailing LF (SPEC F.17) | owner's devices | before 1.0; recorded in `spec/hardware-pass.md` |

A failure in layer 3 or 5 outranks any inference in SPEC.md; the outcome is written to `spec/open-questions.md` and the
SPEC is revised by the orchestrator, never by an implementer.

### 19.2 Other tests

- Unit/golden: `jsnum` (10,000 values generated once with a real ECMAScript engine), `qsform`, `tsparse` (all C1-C11
  cases, DST zones for non-Japanese installs), `encode` member order, limits and day counter with a fake clock across
  instance-zone midnight, CSV dialect detector (fixtures written by us), palette generator, share-link rewrites.
- Fuzzing: wire reader, body parsers, timestamp parser, CSV importer (short per PR, long nightly).
- `storetest` on `memstore` and `sqlite` (PostgreSQL in M7).
- Native API: contract tests against `api/openapi.yaml` (kin-openapi); **authz matrix** (endpoint x role x ownership x
  board visibility); session, CSRF, token and kiosk tests; redaction of secrets in logs; SSRF policy tests.
  All use `httptest.NewRecorder` or pipes, never a listening socket, so Codex can run them.
- UI: option-builder snapshot tests per chart type; component tests; Playwright flows (setup, import channel, adopt,
  post with curl, default board appears, edit board, each chart type from a fixed dataset with screenshot comparison,
  CSV export/import round trip, monitor fires to a mock webhook, kiosk link, legacy URLs); an offline run with network
  blocked proves that nothing is fetched from the internet; ja/en key parity.
- Resilience: kill -9 during ingest and during migration; disk full (507); backup/restore round trip; upgrade from
  every released version.

### 19.3 SPEC Appendix C coverage

| Appendix C item | Where tested | Milestone |
|---|---|---|
| 1, 2 framing, Host variants, HTTP/1.0 | layer 1 (both modes) | M1 |
| 3, 4 Arduino read / getchannel algorithms, LF timing, 20-byte buffer | layers 1-2; layer 3 host-compiled library; layer 5 | M1 (5 in M6) |
| 5-12 coercion, `created`, bulk sizes, read modes, errors and limits, PUT, DELETE, CORS | layer 1 | M1 |
| 13 channel shapes and credential combinations | layer 1 | M1 |
| 14 same suite through the reverse proxy and over HTTPS | layer 4 | M5 |
| 15 slow and segmented senders, `Expect: 100-continue` | layer 1 TCP mode; layer 4 | M1, M5 |
| 16 `dataperday` and instance-zone reset | layer 1 with controlled clock | M1 |
| 17 id allocation and import after native objects exist | `storetest` + importer tests (channels M1; boards, charts, users, targets M2) | M1, M2 |
| 18 default board, idempotent `POST /boards {name, ch}`, `maxBd` exemption | `/api/t1` contract tests; repeated on the class-R alias when it is on | M2 (alias M4) |
| 19 monitor input typing | `/api/t1` contract tests; alias when on | M4 |
| 20 URL shapes, `boardId`/`board`, single-tile visibility, kiosk URL login and log redaction | `legacyurl` tests + Playwright | M4 |
| 21 raw space in the target (optional, direct listener) | layer 1 TCP mode | M1 |

### 19.4 Performance budgets (gates for 1.0; `bench/`)

Synthetic 200 channels and 100 M rows. On a Raspberry Pi 4 with SSD (owner hardware; a resource-constrained container
gives indicative numbers earlier): ingest p99 under 100 ms at 20 posts/s; `n=1` under 10 ms; `n=3000` under 150 ms;
one-day read under 150 ms; 30-day hourly aggregation under 1 s; file size at most 110 bytes per row; 24 h soak with
200 simulated devices and 20 viewers without memory growth. Numbers that miss are published, not hidden; the guide
quotes measured values only.

---

## 20. CI and release

| Workflow | Trigger | Runner | Jobs |
|---|---|---|---|
| `ci.yml` | every PR | GitHub-hosted ubuntu and windows; self-hosted macOS arm64 (setup-go/setup-node, nothing preinstalled) | gofmt, vet, golangci-lint, unit + golden + `storetest` + layers 1-2 (in-process and TCP) with the race detector; web lint, type-check, unit tests, build; OpenAPI lint; licence allow-list (Go and npm: MIT, BSD, Apache-2.0, ISC, zlib, Unlicense; GPL/AGPL/SSPL/unknown fail); clean-room and personal-data pattern scan; govulncheck. Target under 8 minutes. **No required check needs the public internet beyond dependency caches** |
| `compat.yml` | PRs touching `wire`, `compat`, `core`, `store`, `compat-tests`; nightly | GitHub-hosted ubuntu (Docker) | layer 3 lab, layer 4 topologies |
| `e2e.yml` | PRs touching `web` or `internal/api`; nightly | GitHub-hosted ubuntu | Playwright, offline run, screenshots artifact |
| `nightly.yml` | schedule | GitHub-hosted ubuntu; self-hosted macOS for the bench smoke | long fuzz, upgrade matrix, dependency audit, performance smoke |
| `release.yml` | tag `vX.Y.Z` | GitHub-hosted ubuntu (+ QEMU) | GoReleaser: binaries, `.deb`, checksums, SBOM (syft), keyless signatures and provenance (cosign); multi-arch image to GHCR; layer 1 re-run against the released artifacts (emulated for ARM); release notes with mandatory "compatibility" and "operator action required" sections |

Docker jobs run on GitHub-hosted Linux; the self-hosted macOS runners are not assumed to have Docker. While the
repository is private, artifacts go to private releases and packages and heavy jobs run nightly to protect the
minutes budget; making the repository public is a switch plus the checklist of M6. Branch protection: `ci` (including
the P0 vectors and the clean-room scan) is required. Versioning: 0.x until the hardware pass and beta close the open
questions; issue templates in Japanese and English including a compatibility report (device, library version, request
bytes if possible) once public.

---

## 21. Clean-room and privacy controls

1. Implementers (Opus and Codex) receive SPEC.md, DESIGN.md and `api/openapi.yaml` only. Task prompts
   forbid opening the research archive and the investigator notes. Vector authors work from SPEC section 1 and Appendix C.
2. No code, CSS, image, documentation text or UI string of the original is copied or closely paraphrased. (REF) marks
   in the SPEC are not requirements. UI strings and message templates are written fresh in Japanese and English.
3. Official and third-party client libraries are test-time inputs only: fetched at pinned revisions into a cache,
   executed unmodified, never committed or redistributed (several carry no licence). `clients/` is written from the
   wire description with our own structure and names.
4. Fixtures, vectors, docs and screenshots use synthetic ids, keys, names, addresses and coordinates only
   (e.g. channel 70001, key `a1b2c3d4e5f60718`).
5. CI scan on every PR: e-mail patterns, 16/18/24-hex strings outside a synthetic allow-list, coordinate pairs in
   fixtures and docs, the legacy IP literal outside `docs/`, `compat-tests/` and `internal/doctor`.
6. Pre-release check on the machine that holds the archive (M6): file hashes of every mirrored asset, long shared
   substrings against mirrored text and code, and the pattern scan, run against the release tree.
7. `CLEANROOM.md` states the method and the provenance honestly, including that parts of the SPEC (management-call
   inventory, some UI semantics, Appendix A.1/A.3) were compiled by the specification team from publicly served
   frontend files (SPEC C-35). The P0 contract does not depend on those parts. Owner/legal review precedes the public flip. (Owner's decision of
   2026-12-01: CLEANROOM.md.)
8. The project never fakes a certificate for a name it does not own and never contacts the original host (S-16).

---

## 22. Milestones for parallel AI implementers

Legend. **[off]** = pure computation, files, `net.Pipe` and `httptest.NewRecorder` only: suitable for Codex (no network,
no sockets) once dependencies are prefetched. **[sock]** = loopback sockets or a browser: Opus. **[net]** = network
and/or Docker: Opus, CI on GitHub-hosted Linux. **[own]** = needs the owner (hardware, accounts, decisions).
Every package has its own directory; never two implementers in one directory at once. Each package is delegated with
OBJECTIVE / SCOPE / CONSTRAINTS / ACCEPTANCE CRITERIA / VERIFICATION COMMANDS; the orchestrator re-runs verification
itself. Opus sub-agents run with effort xhigh.

### M0 Foundations (serial, Opus, [net])

| ID | Work | Output |
|---|---|---|
| F1 | `brew install go`; repository skeleton per section 6; licence files, NOTICE, CLEANROOM.md; `go.mod` with every planned dependency pinned; `web/` workspace with lockfile; Makefile targets `build test vectors lint web`; CI skeleton | green empty pipeline on GitHub-hosted ubuntu/windows and self-hosted macOS |
| F2 | Freeze contracts: `store.Store` + `storetest` skeleton + `memstore`; `compat` request/response structs and route table; vector YAML format, in-process runner and 25 seed vectors; settings registry; `api/openapi.yaml` v0 (M2 scope); SPA route map | reviewed interface files |
| F3 | Golden data: `jsnum` table and `qsform` cases generated once with Node; state palette generated by the A.2 rule | committed data files with generator scripts |
| S1 | Wire spike: responder prototype on the seed vectors; record what `net/http` does with HTTP/1.0, missing Host, raw space and write coalescing (for the adapter path only) | ADR |
| S2 | SQLite spike: cross-build every target; `storetest` smoke on linux/arm64, linux/arm/v7 (QEMU) and windows/amd64; 50 M-row load; online-backup API availability; armv6 decision | ADR + supported-target list |
| S3 | Offline-build measurement: a trivial Codex task must build and run `go test ./internal/compat/...` with `GOPROXY=off` from the prefilled module cache and `npm` type-check from the installed `node_modules`; measure `vendor/` size | ADR: module cache, or git-ignored `vendor/`, or committed `vendor/` if under 50 MB |
| S4 | Frontend spike: toolchain coherence (5.2); ECharts prototypes of timeline, state, gauge and boxplot with 6000 points x 8 rows | ADR + prototype notes |
| S5 | Client-lab spike: Docker network with the host-name alias and the legacy IP literal on a GitHub-hosted Linux runner; host compile of the official Arduino library at one tag against a first shim | ADR |

Acceptance: contracts frozen and reviewed by the orchestrator; five ADRs (S1-S5) written; CI green; the Codex offline path proven
by an actual Codex run; all "pin in M0" items pinned with licences checked.

### M1 Wire-compatible collector (tag `v0.1.0` "collector preview")

| ID | Directory | Work | Mode | Depends | Suggested |
|---|---|---|---|---|---|
| W1 | `internal/wire` | request reader, responder, dispatch; pipe tests; fuzz targets | [off] | F2 | Codex |
| W2 | `internal/wire` (after W1) | listeners, peek hand-over to `net/http`, adapter, lingering close, deadlines, connection cap | [sock] | W1 | Opus |
| W3a-d | `internal/compat/{jsnum,qsform,tsparse,encode}` | four independent packages with golden tests | [off] | F3 | Codex x4 |
| W4 | `internal/store/memstore`, `storetest` | in-memory engine + full conformance suite | [off] | F2 | Codex |
| W5 | `internal/store/sqlite` | schema 0001, writer with group commit, read queries, pragmas, lock file | [off] (files only) | W4 suite | Codex or Opus |
| W6 | `internal/core` | ingest pipeline, limits, day counter, id allocator, reads, channel shapes, default-board record, view-token check (against `memstore`) | [off] | F2 | Opus |
| W7 | `internal/compat` | class-K handlers and route table over W3/W6 interfaces | [off] | F2 | Codex |
| W8 | `compat-tests/vectors`, `sim`, `runner` | full Appendix C vector set (authored by the orchestrator or an Opus agent from the SPEC), simulators, TCP runner | [off], TCP mode [sock] | F2 | Opus |
| W9 | `compat-tests/lab`, `arduino-host` | real-client lab and host shim | [net] | W7 for green | Opus |
| W10 | `internal/config`, `cmd/tomoshibi`, `internal/doctor` | bootstrap config, `serve`, `channel create/import`, `user create`, `export csv`, `probe`, basic `doctor`, read-only status page | [off], `probe` [sock] | W5, W7 | Opus |
| W11 | `deploy/docker`, `deploy/compose/compose.yaml`, `docs/ja/quickstart-docker.md` | image, compose, first quick start | [net] | W10 | Opus |
| B1 | `bench/` | load generator, dataset builder, first SQLite numbers | [sock] | W5, W6 | Opus |

W1, W3a-d, W4, W6, W7 and W8 start in parallel right after M0. **Acceptance**: Appendix C items 1-13, 15-17 (channel
part) and 21 green in-process and over TCP on Linux, macOS and Windows; layer 3 green for every listed client; a user
can start the binary or `docker compose up -d`, import a channel id and keys from the CLI, redirect DNS, keep
collecting and export CSV; `probe` passes against the container; ingest p99 under 100 ms at 20 posts/s in the
constrained container. This milestone alone stops data loss for users and is released as a preview.

### M2 Product core (tag `v0.2.0`)

| ID | Directory | Work | Mode | Suggested |
|---|---|---|---|---|
| A1 | `internal/auth` | passwords, sessions, tokens, setup code, roles, policy, throttling | [off] | Codex, then security review |
| A2 | `internal/api/httpx`, `api/account` | problem+json, CSRF, session/account/setup endpoints | [off] | Codex |
| A3 | `internal/api/channels` | channels, keys, device keys, points, series with `tz` aggregation, CSV export, diagnostics | [off] | Opus |
| A4 | `internal/api/boards` | boards, charts, layout, quotas, default-board charts, gallery, SSE hub | [off] | Opus |
| A5 | `internal/importer` | manifest import (channels, keys, boards, charts, user keys), CSV dialects, JSON, batches, adopt list | [off] | Codex |
| A6 | `internal/backup` | snapshot, restore, dump/load, export all, retention pruner, disk fuse | [off] | Codex |
| A7 | `internal/api/admin`, `internal/palette`, `internal/obs` | admin endpoints, settings registry UI data, audit, receive log, palettes | [off] | Codex |
| X1 | - | security review of `auth`, `wire`, `importer` (top-tier reviewer, effort high) | - | reviewer |

**Acceptance**: OpenAPI contract tests green; authz matrix green; Appendix C items 17 and 18 green; manifest and CSV
import round trip with rollback; backup/restore and dump/load round trip; kill -9 during ingest leaves a consistent
database; the `/api/t1` part of the OpenAPI document frozen for M3.

### M3 Web UI (tag `v0.5.0` beta)

Dependency install and anything that starts a dev server or a browser is [sock]/[net] (Opus); pure option builders and
reducers are [off] (Codex) against types generated from the OpenAPI document and typed fixtures.

| ID | Directory (`web/src/features/...`) | Work |
|---|---|---|
| U1 | `app`, `setup`, `auth`, `i18n` | shell, navigation (SPEC 4.2), setup wizard, account pages |
| U2 | `channels`, `devkeys` | list with masked keys, settings (fields, colours, location picker, photo, public, thresholds, zone, limits), device keys, CSV dialog, diagnostics |
| U3 | `boards` | grid editor, tile chrome, paging/date controls, default board, SSE + polling |
| U4a | `charts/timeseries` | line, smooth, column, stackedcolumn; axes, log, aggregation, comment markers |
| U4b | `charts/scatter`, `charts/boxplot` | |
| U4c | `charts/gauge`, `charts/bar`, `charts/number`, `charts/list` | list with hide/comment editing |
| U4d | `charts/timeline`, `charts/state` | custom series |
| U4e | `map` | map chart, location and photo tiles, tile modes incl. `none` |
| U5 | `admin` | users, settings (pinned values read-only), import wizard, adopt list, system, backups, audit |
| U6 | `web/e2e` | Playwright suite, screenshot pipeline for the docs |

**Acceptance**: the Playwright flow "setup -> import channel -> post with curl -> default board shows the point within
2 s -> edit board -> each chart type matches its screenshot -> CSV export" is green; the offline run fetches nothing
from the internet; ja/en key parity; a 12-tile board with 300 points per tile is interactive in under 2 s on the dev
machine; no (REF) constant of the SPEC was treated as a requirement (review checklist).

### M4 Monitors, notifications, sharing, legacy shapes

| ID | Directory | Work | Mode |
|---|---|---|---|
| N1 | `internal/monitor` | receive and data monitors, latch state machine, fake clock tests | [off] |
| N2 | `internal/notify` | four services, presets, templates, outbox, outbound policy (injected round-tripper); mock HTTP/SMTP servers | [off], mocks [sock] |
| N3 | `internal/api/monitors`, `api/notifyapi`, `web/.../monitors`, `notify` | endpoints and pages, test button, delivery log | [off] + [sock] |
| G1 | `internal/auth` (kiosk), `internal/api/boards`, `web/.../gallery`, `kiosk` | public boards, view token lifecycle, gallery, kiosk links, stand-alone tile pages, `ui.tile_framing` | [off] + [sock] |
| G2 | `internal/legacyurl` | SPEC 4.1 redirects, legacy kiosk URL login (S-03), explanation page | [off] |
| L1 | `internal/legacyapi` | class-R alias (**only after owner decision 1**) | [off] |
| N4 | - | live checks against real Slack, LINE and SMTP accounts | [net][own] |

**Acceptance**: Appendix C items 19 and 20 green; a monitor fires exactly once to a mock webhook and re-arms; SSRF
tests green; the view token is accepted only while its board is public and only for charted channels; security review
of G1/G2/N2.

### M5 Packaging, TLS, documentation (tag `v0.9.0` release candidate)

| ID | Work | Mode |
|---|---|---|
| P1 | release pipeline (GoReleaser, nFPM, multi-arch image, SBOM, signatures) | [net] |
| P2 | `internal/tlsx`: TLS modes, autocert against Pebble sharing port 80 with ingest, self-signed | [net] |
| P3 | proxy reference configs + layer 4 topology job (Appendix C item 14) | [net] |
| P4 | systemd unit and `.deb`; Windows zip, double-click start and `service install`; data-directory rules | [net] |
| P5 | `doctor` complete; `compose.lan-dns.yaml` example; VPS cloud-init recipe | [net] |
| D1 | Japanese docs of section 18 with generated screenshots; D2 English mirror | [off], screenshots [sock] |
| C1 | `clients/`: Arduino, MicroPython and Python helpers with a settable host, examples | [off]; hardware check [own] |

**Acceptance**: layer 4 green for every shipped artifact and both proxies; ACME issuance green against Pebble; `.deb`
installs and serves on port 80 on a clean Debian arm64 and amd64; the Windows zip starts on a clean Windows VM; the
Japanese quick starts are walked through by someone other than their author; docs build is embedded at `/help`.

### M6 Hardening (tag `v1.0.0`; mostly serial)

Performance and soak gates (19.4); long fuzzing; upgrade matrix; security review of the whole diff since M2 by the
top-tier reviewer; hardware pass [own]; walkthrough on a real Raspberry Pi and a Windows PC [own]; private beta with a
few former users [own]; compat defaults finalised from hardware evidence (trailing LF, `level=1` order); pre-release
clean-room comparison (21.6); legal review and public-flip checklist [own].

**Acceptance**: every budget of 19.4 met or its measured value published in the guide; layers 1-4 green on the release
candidate; hardware pass recorded for at least one ESP8266, one ESP32 or M5Stack and one IP-literal client; no open
finding of high severity from the security review; clean-room comparison without hits; owner sign-off on section 24
decisions 1, 2 and 6.

### M7 After the 1.0 gate, on demand

PostgreSQL engine passing `storetest` (single process) with `compose.postgres.yaml` and `dump`/`load` migration (1.1
candidate); OIDC sign-in; API tokens; DNS helper; HTTP/2 for the UI; rollup tables; Kubernetes manifests; operator
messages and other P2 items; MQTT ingest.

Critical path: M0 -> W1/W6/W7 -> A3/A4 -> U3/U4. M4 back-end packages and M5 P1-P4 can start as soon as M2 interfaces
exist. Suggested staffing: 4-6 parallel implementers in M1-M3.

---

## 23. Main risks

| # | Risk | Mitigation |
|---|---|---|
| 1 | Unknown original behaviours guessed wrong (SPEC Appendix F) | switches for the contested ones, real-client lab, hardware pass, compatibility-report template, fast 0.x patch releases |
| 2 | A proxy, tunnel or platform front end re-frames or redirects `/api/v2` | binary owns the ports by default; two tested proxy configs; `probe`; "untested" labels |
| 3 | Devices that no server can rescue (HTTPS to the original name, IP literal without router control, cellular, cloud senders) | honest chooser and decision chart; one-line host change; own client helpers |
| 4 | The original name or address passes to a stranger; un-migrated devices leak keys | stated in the guide; key regeneration; nothing depends on the name |
| 5 | Legal: terms forbidding reverse engineering, unlicensed client libraries, frontend-derived SPEC parts, use of the original's name | section 21; class-R alias off; owner/legal review before the public flip |
| 6 | Hand-written request reader has a security bug | tiny scope (one request per connection), strict limits, fuzzing, security review |
| 7 | SQLite on SD cards (wear, power loss, full disk) and pure-Go driver speed on 32-bit ARM | WAL + group commit, snapshots, disk fuse, SSD advice, spike S2, budgets; PostgreSQL track |
| 8 | Scope (12 chart types, importer dialects, packaging) | M1 preview ships value early; M7 holds everything optional |
| 9 | AI-implementer process: offline sandbox, parallel edit conflicts, tests bent to pass | spike S3, one owner per directory, vectors and SPEC owned by the orchestrator, independent verification |
| 10 | Personal data from the archive leaking into the repository | archive outside the repository, synthetic fixtures, CI scan, pre-release comparison |
| 11 | Unproven front-end toolchain majors; third-party services changing (LINE, OSM tiles) | M0 coherence check; webhook and e-mail as stable baseline; tile settings and tile-less mode |
| 12 | The project depends on a single maintainer | single binary, dual licence, written spec and vectors, full export, CI not dependent on private runners |

---

## 24. Open decisions for the project owner

1. **Clean-room / legal (SPEC C-35, F.14)**: commission a short legal review before the repository becomes public;
   decide whether the class-R alias (original management paths and JSON shapes under `/api/v2`) may ship at all
   (design default: built only on approval, off by default); confirm "compatible with" wording and the use of the
   original service's name in docs. (Owner's decision of 2026-12-01: CLEANROOM.md.)
2. **Palettes (SPEC F.15)**: ship the 12 field colours of SPEC A.1, or an own palette in the same hue order; whether an
   exact legacy 64-colour state table may ever be supplied.
3. **PostgreSQL**: keep it after the 1.0 gate (design) or pull it into 1.0.
4. **Adopt mode**: accept it as a headline migration feature (it holds write keys presented by unknown devices in
   memory during a time-boxed window); whether a later option may buffer points and answer 200 instead of the SPEC's 404.
5. **Legacy kiosk URL login (S-03)**: instance default `per_user` (SPEC) or `forbid`.
6. **Shipped defaults**: relaxed limits (SPEC) with the compat-strict profile; `auth.signup = closed`;
   `public.gallery = off`; map tiles asked in the wizard (OSM or none); narrowing "no cookie on `/api/v2`".
7. **Hardware for the hardware pass and walkthroughs**: ESP8266, ESP32, M5Stack with old and current library versions,
   one IP-literal client, a router that allows DNS override and static routes, a Raspberry Pi 4 with SSD and one with
   an SD card, a Windows PC; optionally an LTE device.
8. **Test accounts**: Slack webhook, LINE Official Account (Messaging API), SMTP relay, a domain and small VPS for a
   live ACME test.
9. **Distribution**: how preview users obtain `v0.1.0` while the repository is private; when to make it public;
   Windows code signing; an apt repository; beta-tester recruitment among former users.
10. **DNS helper**: keep it as documentation plus a compose example (design) or build a resolver into the binary.
11. **Governance**: a second maintainer with release rights before 1.0 (no single point of failure in maintenance).
12. **Compat defaults after evidence**: confirm `compat.trailing_newline = on` and `compat.zoneless_t = utc` once the
    hardware pass and beta reports are in.
