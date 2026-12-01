<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Contributing

Thank you for helping. 日本語でも英語でも構いません。

## Ground rules

- Read [CLEANROOM.md](CLEANROOM.md) first. Work from the specification and this repository only; never
  copy text, code or assets of the original service. Use synthetic ids, keys and addresses in tests.
- References such as "SPEC 1.7", "SPEC C-34" or "SPEC T7" in code and documents point to the behaviour specification
  [docs/spec/SPEC.md](docs/spec/SPEC.md); "DESIGN 11.2" points to the original design record [docs/design/DESIGN.md](docs/design/DESIGN.md).
- Every source file starts with the SPDX header `SPDX-License-Identifier: MIT OR Apache-2.0` and the
  copyright line `Copyright (c) 2026 shunnag` (JSON files are exempt). Contributions are accepted under
  the same dual licence (MIT OR Apache-2.0).
- Code comments and developer documentation are in English; user-facing texts are written in Japanese
  and English (`web/src/i18n`).
- One owner per directory at a time; package documentation (`doc.go`) states each package's purpose,
  owner rules and allowed imports. Only `internal/store/...` contains SQL.
- The compatibility vectors (`compat-tests/vectors`), `api/openapi.yaml` and the specification are
  changed by the maintainers only. Never edit a vector to make a test pass; report the disagreement.

## Development

```sh
make test      # go vet, go test ./..., web lint, type check and unit tests
make build     # bin/tomoshibi with the embedded web UI
make vectors   # compatibility vectors, in-process
make lint      # gofmt, golangci-lint (make tools), SPDX, clean-room scan, OpenAPI lint, licences
make e2e       # end-to-end test of the web UI against the real binary (Playwright; screenshots in web/e2e/screenshots/)
make cross     # build checks for linux/amd64, linux/arm64, linux/arm/v7, windows/amd64, darwin/arm64
```

Requirements: Go 1.27, Node 26 with npm 11. See docs/dev/ for the vector format, the offline build and
the store contract, and docs/adr/ for architecture decisions.

## Pull requests

Keep changes focused, add or update tests, run `make test lint`, and describe compatibility effects
(device-facing behaviour changes need a vector and a note in the release notes).
