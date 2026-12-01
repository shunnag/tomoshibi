# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# Container image of Tomoshibi (DESIGN 16.1): web build, Go build, distroless
# runtime. Build from the repository root:
#
#   docker build -f deploy/docker/Dockerfile -t tomoshibi:dev .
#   docker buildx build -f deploy/docker/Dockerfile \
#     --platform linux/amd64,linux/arm64,linux/arm/v7 .
#
# The web and Go stages always run on the build machine's own platform and the
# Go stage cross-compiles (CGO_ENABLED=0), so images for other architectures
# build without emulation. Keep RUN instructions out of the runtime stage for
# the same reason. Base images are pinned by their multi-arch index digest
# (recorded in deploy/README.md).

ARG NODE_IMAGE=node:26.13.1-trixie-slim@sha256:abe7e5a82b61a8ef67b315b85497c9e65173387ccf2f4a029248184b8e020be5
ARG GO_IMAGE=golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280
ARG RUNTIME_IMAGE=gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

# --- 1. web: the SPA bundle (web/dist) ---
FROM --platform=$BUILDPLATFORM ${NODE_IMAGE} AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm \
    npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# --- 2. build: the Go binaries for the target platform ---
FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY . .
# go:embed takes the bundle from internal/webui/dist, as "make web" arranges.
COPY --from=web /src/web/dist/ ./internal/webui/dist/
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    export CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" && \
    if [ "$TARGETARCH" = arm ]; then export GOARM="${TARGETVARIANT#v}"; fi && \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/bin/tomoshibi ./cmd/tomoshibi && \
    go build -trimpath -ldflags "-s -w" -o /out/bin/tomoshibi-healthcheck ./deploy/docker/healthcheck && \
    install -d -m 0700 /out/rootfs/data

# --- 3. runtime: distroless static, non-root (uid/gid 65532 "nonroot") ---
FROM ${RUNTIME_IMAGE}
ARG VERSION=dev
LABEL org.opencontainers.image.title="Tomoshibi" \
      org.opencontainers.image.description="Self-hosted IoT data collector and dashboard, compatible with the Ambient device API" \
      org.opencontainers.image.licenses="MIT OR Apache-2.0" \
      org.opencontainers.image.source="https://github.com/shunnag/tomoshibi" \
      org.opencontainers.image.version="${VERSION}"
COPY --from=build /out/bin/ /usr/local/bin/
# The data directory (mode 0700) must belong to the runtime user: an empty
# named volume takes over this owner and mode when it is first mounted.
COPY --from=build --chown=65532:65532 /out/rootfs/ /
COPY LICENSE-MIT LICENSE-APACHE NOTICE THIRD_PARTY_NOTICES /usr/share/doc/tomoshibi/
USER 65532:65532
VOLUME ["/data"]
# 8080: plain HTTP (published as host port 80); 8443: HTTPS while tls.mode is
# not off (published as host port 443; deploy/compose/compose.https.yaml).
EXPOSE 8080 8443
# The probe stands in for "tomoshibi healthcheck" (DESIGN 4.3) until the
# server has that subcommand; see deploy/docker/healthcheck. Without a URL
# it follows TOMOSHIBI_HTTP_LISTEN (the port of its first address), so a
# changed listen port keeps the container healthy.
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 \
    CMD ["/usr/local/bin/tomoshibi-healthcheck"]
# The container's addresses and data directory as environment variables
# (docs/dev/settings.md): without them the binary would try port 80 first.
# They stay overridable: environment in the Compose file, or flags, which
# outrank the environment. The offline commands (user create, ...) find
# /data through TOMOSHIBI_STORAGE_DATA_DIR as well.
ENV TOMOSHIBI_HTTP_LISTEN=:8080 \
    TOMOSHIBI_HTTP_TLS_LISTEN=:8443 \
    TOMOSHIBI_STORAGE_DATA_DIR=/data
ENTRYPOINT ["/usr/local/bin/tomoshibi"]
CMD ["serve"]
