# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# Developer entry points. See README.md ("Development") and docs/dev/.

GO      ?= go
NPM     ?= npm
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
BIN     := bin/tomoshibi
TOOLS   := $(CURDIR)/bin/tools
GOLANGCI_LINT_VERSION := v2.15.0

# Cross-compile targets (build only): GOOS/GOARCH[/GOARM].
CROSS_TARGETS := linux/amd64 linux/arm64 linux/arm/7 windows/amd64 darwin/arm64

# "make vectors" is strict: any FAIL fails the target (XFAIL of optional
# vectors does not). VECTORS_FLAGS passes extra runner flags (e.g. -v).
VECTORS_FLAGS ?=

export CGO_ENABLED := 0

.PHONY: all build test test-go test-web lint web web-deps vectors cross offline-prep tools notices clean

all: build

## web-deps: install web/node_modules from the lockfile (npm ci)
web-deps: web/node_modules/.package-lock.json

web/node_modules/.package-lock.json: web/package.json web/package-lock.json
	cd web && $(NPM) ci --no-audit --no-fund
	@touch $@

## web: build the SPA (web/dist) and copy it to internal/webui/dist for go:embed
web: web-deps
	cd web && $(NPM) run build
	rm -rf internal/webui/dist
	mkdir -p internal/webui/dist
	cp -R web/dist/. internal/webui/dist/
	touch internal/webui/dist/.gitkeep

## build: bin/tomoshibi with the embedded SPA
build: web
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/tomoshibi

## test: go vet, go test ./..., web lint + typecheck + unit tests
test: test-go test-web

test-go:
	$(GO) vet ./...
	$(GO) test ./...

test-web: web-deps
	cd web && $(NPM) run lint
	cd web && $(NPM) run typecheck
	cd web && $(NPM) test

## lint: formatting, golangci-lint, SPDX headers, clean-room scan, OpenAPI lint, web formatting, licences
lint: web-deps
	@out=$$(gofmt -l cmd internal compat-tests api scripts); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi
	$(GO) vet ./...
	@if [ -x "$(TOOLS)/golangci-lint" ]; then $(TOOLS)/golangci-lint run ./...; \
	elif command -v golangci-lint >/dev/null 2>&1; then golangci-lint run ./...; \
	else echo "golangci-lint not installed (run: make tools); skipped"; fi
	./scripts/check-spdx.sh
	./scripts/check-cleanroom.sh
	cd web && $(NPM) run format:check
	cd web && $(NPM) run lint:openapi
	$(GO) run ./scripts/notices -check

## tools: install pinned developer tools into bin/tools (needs network)
tools:
	GOBIN=$(TOOLS) $(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

## vectors: run every compatibility vector in-process and print the table
vectors:
	$(GO) run ./compat-tests/runner $(VECTORS_FLAGS)

## cross: build-only checks for every release target (CGO_ENABLED=0)
cross:
	@set -e; for t in $(CROSS_TARGETS); do \
		os=$${t%%/*}; rest=$${t#*/}; arch=$${rest%%/*}; arm=""; \
		case "$$rest" in */*) arm=$${rest#*/} ;; esac; \
		out=bin/cross/tomoshibi-$$os-$$arch$${arm:+v$$arm}; [ "$$os" = windows ] && out=$$out.exe; \
		echo "build $$t -> $$out"; \
		GOOS=$$os GOARCH=$$arch GOARM=$$arm $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $$out ./cmd/tomoshibi; \
	done

## offline-prep: vendor Go modules and install web dependencies for a network-less sandbox
offline-prep: web-deps
	$(GO) mod vendor
	@echo "vendor/ ready ($$(du -sh vendor | cut -f1)); see docs/dev/offline-build.md"

## notices: regenerate THIRD_PARTY_NOTICES
notices: web-deps
	$(GO) run ./scripts/notices -o THIRD_PARTY_NOTICES

clean:
	rm -rf bin web/dist .cache
	find internal/webui/dist -mindepth 1 ! -name .gitkeep -exec rm -rf {} +

# --- wire ---
.PHONY: vectors-transport fuzz-wire

FUZZTIME ?= 60s

## vectors-transport: transport invariants of every vector, in-process (VECTORS_ADDR=host:port: over TCP)
vectors-transport:
	$(GO) run ./compat-tests/runner -transport-only $(if $(VECTORS_ADDR),-addr $(VECTORS_ADDR))

## fuzz-wire: fuzz the request-head repair of internal/wire for FUZZTIME
fuzz-wire:
	$(GO) test ./internal/wire -run '^$$' -fuzz FuzzRepairHead -fuzztime $(FUZZTIME)
# --- end wire ---

# --- tls ---
# HTTPS listener (internal/tlsx). vectors-tls replays every vector over TLS
# against the self-signed mode in-process (the runner skips certificate
# verification). test-acme runs the ACME integration test against Pebble
# (PEBBLE_IMAGE) in Docker: certificates through HTTP-01 and TLS-ALPN-01,
# then HTTPS; it removes its containers when done.
PEBBLE_IMAGE ?= ghcr.io/letsencrypt/pebble:2.10.3

.PHONY: vectors-tls test-acme

## vectors-tls: run every compatibility vector in-process over TLS (self-signed) and print the table
vectors-tls:
	$(GO) run ./compat-tests/runner -tls $(VECTORS_FLAGS)

## test-acme: ACME integration test against Pebble in Docker (build tag pebble)
test-acme:
	PEBBLE_IMAGE="$(PEBBLE_IMAGE)" $(GO) test -tags pebble -run TestPebble -count=1 -v ./internal/tlsx
# --- end tls ---

# --- e2e ---
# End-to-end test of the vertical slice (web/e2e): builds bin/tomoshibi-e2e
# with the embedded SPA, installs the Chromium build that Playwright drives
# (downloaded once per user, so the first run needs network access), starts
# the binary on a temporary data directory and drives the UI with it.
# Screenshots of every page go to web/e2e/screenshots/ (git-ignored).
# The e2e binary is built with the build tag e2e, which adds the test hook
# TOMOSHIBI_TEST_LOOPBACK_TARGETS (notification targets on 127.0.0.1 for
# the mock receiver); bin/tomoshibi and release builds never have it.
E2E_BIN := bin/tomoshibi-e2e

.PHONY: e2e e2e-bin e2e-browsers

## e2e-browsers: install Playwright's Chromium (cached in the user's cache directory)
e2e-browsers: web-deps
	cd web && npx playwright install chromium

## e2e-bin: bin/tomoshibi-e2e, the binary with the end-to-end test hooks (build tag e2e)
e2e-bin: web
	$(GO) build -trimpath -tags e2e -ldflags "$(LDFLAGS)" -o $(E2E_BIN) ./cmd/tomoshibi

## e2e: build the e2e binary and run the Playwright end-to-end test
e2e: e2e-bin e2e-browsers
	cd web && TOMOSHIBI_BIN="$(CURDIR)/$(E2E_BIN)" npx playwright test
# --- end e2e ---

# --- lab ---
# Client lab (compat-tests/lab, docs/dev/lab.md): unmodified client libraries
# against a server container on an isolated Docker network. Needs Docker, and
# network access while the images are built. SERVER_BIN=<linux binary> or
# SERVER_IMAGE=<image> selects the server under test (default: this tree).
# Every FAIL row is fatal. LAB_FLAGS=-allow-501 tolerates rows answered 501
# (useful only when testing a server that lacks the /api/v2 handlers).
LAB_FLAGS ?=
SERVER_BIN ?=
SERVER_IMAGE ?=

.PHONY: lab lab-clean

## lab: run the client lab and print the PASS/FAIL table
lab:
	SERVER_BIN="$(SERVER_BIN)" SERVER_IMAGE="$(SERVER_IMAGE)" LAB_FLAGS="$(LAB_FLAGS)" GO="$(GO)" ./compat-tests/lab/run.sh

## lab-clean: remove the lab's containers, network, volume, images and .cache/lab
lab-clean:
	./compat-tests/lab/run.sh clean
# --- end lab ---

# --- deploy ---
# Container image, Compose quick start and release snapshot (deploy/, .goreleaser.yaml).
DOCKER         ?= docker
DOCKER_IMAGE   ?= tomoshibi:dev
DEPLOY_COMPOSE ?= deploy/compose/compose.yaml
GORELEASER     ?= goreleaser

.PHONY: docker compose-up compose-down release-snapshot container-smoke

## docker: build the container image $(DOCKER_IMAGE) for this machine's platform
docker:
	$(DOCKER) build -f deploy/docker/Dockerfile --build-arg VERSION=$(VERSION) -t $(DOCKER_IMAGE) .

## container-smoke: smoke test of the image $(DOCKER_IMAGE) over TCP: health, transport set, seeded vectors
container-smoke:
	GO="$(GO)" ./scripts/container-smoke.sh $(DOCKER_IMAGE)

## compose-up: build if needed and start the Compose setup (http://localhost/)
compose-up:
	$(DOCKER) compose -f $(DEPLOY_COMPOSE) up -d --build

## compose-down: stop the Compose setup; the data volume is kept
compose-down:
	$(DOCKER) compose -f $(DEPLOY_COMPOSE) down

## release-snapshot: local GoReleaser build of every archive into dist/ (nothing is published)
release-snapshot:
	$(GORELEASER) release --snapshot --clean
# --- end deploy ---

# --- docs ---
# Documentation checks and the backup/restore proof (docs/ja/operations.md).
# docs-links checks the relative links, images and #anchors of the Markdown
# files (part of "make lint"; external URLs are not fetched). restore-proof
# backs an instance up through the admin API, restores the downloaded
# archive with the documented command (tomoshibi backup restore) into an
# empty data directory and checks the file modes, logins, device keys, the
# user and device key lookup, the import batch, boards and charts and that
# the notification target still opens, then --force over a populated
# directory (cmd/tomoshibi/restore_proof_test.go); it also restores by the
# manual steps, tar xzf (internal/app/restore_test.go). Both also run in
# "make test". docs-images copies the curated screenshots of the
# e2e tour (web/e2e/screenshots/tour, written by "make e2e") into
# docs/images/, scaled down. Run the tour with TMPDIR=/tmp before it, so
# that the backup page shows a neutral data directory path:
#   make build && cd web && TMPDIR=/tmp TOMOSHIBI_BIN=$PWD/../bin/tomoshibi npx playwright test e2e/tour.spec.ts
DOCS_MD := README.md CONTRIBUTING.md CLEANROOM.md SECURITY.md docs deploy clients compat-tests
DOCS_IMAGES := 01-setup 10-channels 14-import-dialog 15-device-keys 21-board 22-board-edit \
	23-chart-wizard-step1 24-chart-settings 26-share 31-menu-390 41-monitors-data 42-notify \
	62-admin-import 64-admin-backups

.PHONY: docs-links restore-proof docs-images

lint: docs-links

## docs-links: check the relative links and anchors of README.md and docs/
docs-links:
	$(GO) run ./scripts/checklinks $(DOCS_MD)

## restore-proof: backup through the admin API, restore with "tomoshibi backup restore" (and by hand) into an empty data directory, check the server
restore-proof:
	$(GO) test ./cmd/tomoshibi -run '^TestRestoreProof$$' -count=1 -v
	$(GO) test ./internal/app -run '^TestBackupRestore$$' -count=1 -v

## docs-images: copy the curated e2e tour screenshots into docs/images/ (after make e2e)
docs-images:
	$(GO) run ./scripts/docsimages -from web/e2e/screenshots/tour -to docs/images $(DOCS_IMAGES)
# --- end docs ---
