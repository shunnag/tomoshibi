<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# ADR 0002: Toolchain and dependency pins

- Status: accepted (M0)
- Date: 2026-11-30
- Context: DESIGN 5.1-5.3 lists versions read from the registries on 2026-11-30 that had never been
  built together. The M0 override requires pinning by actually building and recording every change.

## Method

Every version below exists in its registry (checked with `go list -m -versions` and
`npm view`) and was exercised together on 2026-11-30 on macOS 27.3 arm64 (go1.27.4, Node 26.13.1,
npm 11.20.0): `go build`, `go vet`, `go test ./...`, golangci-lint, cross builds of five targets with
`CGO_ENABLED=0`, `go mod vendor` plus a build and test with `GOPROXY=off` and an empty module
cache; `npm ci`, ESLint, `tsc`, Vitest, `vite build`, `openapi-typescript` type generation and
`redocly lint`.

## Go

| Item | Pin | Note |
|---|---|---|
| Toolchain | `go 1.27` in go.mod, built with go1.27.4 | no `toolchain` line (an offline sandbox cannot fetch one); CI uses `actions/setup-go` with `go-version-file: go.mod` |
| `ignore ./web` | go.mod directive (Go 1.25+) | npm packages ship `.go` files (`flatted` does); without it `go vet ./...` and `go test ./...` descend into `web/node_modules` |
| modernc.org/sqlite | v1.63.0 | as designed; pulls modernc.org/libc v1.80.1, mathutil v1.7.1, memory v1.12.1, github.com/google/uuid v1.6.0, github.com/dustin/go-humanize v1.1.0, github.com/mattn/go-isatty v0.0.24, github.com/ncruces/go-strftime v1.1.0, github.com/remyoudompheng/bigfft (pseudo-version) |
| golang.org/x/crypto | v0.59.0 | argon2, chacha20poly1305, acme/autocert |
| golang.org/x/net | v0.63.0 | idna |
| golang.org/x/term | v0.48.0 | |
| golang.org/x/sys, golang.org/x/text | v0.50.0, v0.44.0 | indirect, at the designed versions |
| github.com/pelletier/go-toml/v2 | v2.4.3 | |
| github.com/wneessen/go-mail | v0.8.2 | |
| github.com/getkin/kin-openapi | v0.153.0 | tests only; loads and validates the OpenAPI **3.1** document (`api/apispec_test.go`) |
| go.yaml.in/yaml/v3 | v3.0.6 | **added**: the vector files are YAML and `tomoshibi probe` will compile the runner into the product. This is the maintained continuation of gopkg.in/yaml.v3 (MIT and Apache-2.0) |
| github.com/kardianos/service | not pinned | Windows service install is deferred (docs/ROADMAP.md) |
| github.com/jackc/pgx/v5 | not pinned | PostgreSQL is deferred |

`internal/deps` blank-imports exactly the sub-packages M1-M4 will use, so `go mod tidy` keeps them
and `go mod vendor` copies them; `internal/deps/deps_test.go` does the same for the kin-openapi
packages used by contract tests.

Developer tools: golangci-lint **v2.15.0** (`make tools` installs it into `bin/tools`; configuration
`.golangci.yml`, linters "standard" plus misspell and unconvert); govulncheck v1.10.0 (CI, run with
`go run`, informative). `go-licenses` is **replaced** by `scripts/notices` (our own generator for
THIRD_PARTY_NOTICES with the licence allow-list of DESIGN 20), because go-licenses does not cover the
npm side and needs network access at check time. GoReleaser, nFPM, cosign and syft are M5 work and not
pinned yet.

## Web (web/package.json, exact versions, web/package-lock.json committed)

| Package | Pin | Note |
|---|---|---|
| react, react-dom | 19.3.1 | |
| react-router | 8.5.3 | |
| @tanstack/react-query | 5.108.4 | |
| echarts | 6.1.0 | Apache-2.0; its NOTICE is reproduced in THIRD_PARTY_NOTICES |
| leaflet, @types/leaflet | 1.9.4, 1.9.23 | |
| radix-ui | 1.8.1 | |
| lucide-react | 1.84.0 | the "1.84.x line" of DESIGN 5.2 |
| vite, @vitejs/plugin-react | 8.4.0, 6.3.0 | |
| **typescript** | **6.0.3** (designed: 7.0.2) | **dropped by one major.** `npm install` with 7.0.2 fails (ERESOLVE): typescript-eslint 8.74.0 requires `typescript >=4.8.4 <6.1.0` (no newer typescript-eslint major exists) and openapi-typescript 7.13.0 declares `typescript ^5.x`. With 6.0.3 every step works; openapi-typescript's peer range is satisfied through an `overrides` entry in package.json (`"openapi-typescript": {"typescript": "$typescript"}`), so a plain `npm ci` works without flags. Revisit when typescript-eslint supports TypeScript 7 |
| vitest, happy-dom | 5.1.2, 21.0.4 | |
| @testing-library/react, @testing-library/dom | 16.3.3, 10.4.2 | dom added: required peer of @testing-library/react |
| @playwright/test | 1.65.1 | installed; browsers are not downloaded in M0 (E2E is M3) |
| eslint, @eslint/js, typescript-eslint, eslint-plugin-react-hooks, globals | 10.16.0, 10.0.1, 8.74.0, 7.1.1, 17.14.0 | flat config `web/eslint.config.js`, type-aware rules |
| prettier | 3.10.1 | |
| openapi-typescript | 7.13.0 | generates `web/src/api/schema.d.ts` (committed, with SPDX header added by `web/scripts/add-spdx.mjs`) |
| @redocly/cli | 2.84.0 | `npm run lint:openapi`: 0 errors, 0 warnings |
| license-checker-rseidelsohn | 5.0.1 | available as `npm run licenses`; `make lint` uses scripts/notices |
| @types/react, @types/react-dom, @types/node | 19.3.3, 19.3.0, 26.6.11 | @types/node added for type-checking vite.config.ts |

npm 11.20 reports that `fsevents@2.3.3` (optional, macOS only) has install scripts that are not
approved; nothing in the build needs them.

## Node and CI

- Node 26.13.1 (local and CI `actions/setup-node`), npm 11.20.0.
- GitHub Actions pinned by commit: actions/checkout v7.0.1 `3d3c42e5aac5ba805825da76410c181273ba90b1`,
  actions/setup-go v7.1.0 `d8cbb8045d7f43706b9177cceb36c1f91a6644d5`, actions/setup-node v7.1.0
  `949feb2413d6458794dcd2491c4babbbce0c15c1`.
- Runners (override 4): `ubuntu-latest` and the self-hosted label `shunnag-arm64` (macOS arm64). No
  GitHub-hosted Windows or macOS jobs; Windows is covered by the cross build only.

## Not pinned in M0

Container base and test images (distroless, golang, node, caddy, nginx, Pebble, MicroPython) are pinned
by digest when `deploy/` and the client lab are built (M1 W9/W11); the proxy matrix and the .deb tool
chain are deferred.

## Offline builds (DESIGN conflict 23, spike S3)

`go mod vendor` produces 148 MB of `vendor/` (2,422 Go files; the pure-Go SQLite driver dominates),
above the 50 MB threshold of DESIGN conflict 23, so `vendor/` stays git-ignored and is generated by
`make offline-prep` before a sandboxed task. Measured: with `GOMODCACHE` pointing to an empty
directory, `GOPROXY=off GOFLAGS=-mod=vendor go build ./...` and `go test ./internal/...` succeed.
See docs/dev/offline-build.md.
