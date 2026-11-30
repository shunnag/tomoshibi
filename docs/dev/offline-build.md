<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Offline builds for sandboxed implementers

Some implementers (Codex) run without network access. Everything they need is prepared beforehand
on a machine with network access:

```sh
make offline-prep    # go mod vendor (vendor/, git-ignored) + npm ci in web/ (web/node_modules)
```

Then, without network:

```sh
GOPROXY=off GOFLAGS=-mod=vendor GOCACHE=$PWD/.cache/go-build go build ./...
GOPROXY=off GOFLAGS=-mod=vendor GOCACHE=$PWD/.cache/go-build go test ./internal/...
cd web && npm run typecheck && npm run lint && npm test
```

Measured on 2026-11-30 (ADR 0002): `vendor/` is 148 MB, so it is generated, never committed. Both Go
commands succeed with `GOMODCACHE` set to an empty directory, i.e. nothing outside the repository is
needed. `GOCACHE` inside the repository (`.cache/`, git-ignored) keeps the build cache writable in a
sandbox.

Rules:

- Do not edit go.mod or go.sum. Every dependency planned for M1-M4 is already required and vendored
  (`internal/deps`). If a task really needs a new module, stop and report it.
- When `vendor/` exists, plain `go build` uses it by default; after go.mod changes upstream, run
  `make offline-prep` again (Go reports "inconsistent vendoring" otherwise).
- Tests that need loopback sockets (the S1 spike, TCP mode) skip themselves when listening fails;
  the in-process vector runner needs no socket.
- `npm ci` itself needs the network; run it during `make offline-prep`.
