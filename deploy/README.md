<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# deploy

Deployment artifacts (DESIGN 16). User guides: [docs/ja/quickstart-docker.md](../docs/ja/quickstart-docker.md)
and [docs/ja/quickstart-raspberrypi.md](../docs/ja/quickstart-raspberrypi.md).

| Path | What it is |
|---|---|
| `docker/Dockerfile` | multi-stage image: Node build of `web/`, Go cross-build (`CGO_ENABLED=0`, `time/tzdata` embedded by `cmd/tomoshibi`), distroless static runtime |
| `docker/healthcheck/` | `tomoshibi-healthcheck`, the image's HEALTHCHECK probe (stand-in for `tomoshibi healthcheck`, DESIGN 4.3) |
| `compose/compose.yaml` | beginner setup: one service, `80:8080`, named volume `tomoshibi-data`, `restart: unless-stopped`, `TZ=Asia/Tokyo`, bounded logs |
| `compose/compose.https.yaml` | HTTPS overlay: adds `443:8443` and the environment `TOMOSHIBI_TLS_MODE=acme`, `TOMOSHIBI_TLS_DOMAINS=${TOMOSHIBI_DOMAIN}`, `TOMOSHIBI_TLS_EMAIL=${TOMOSHIBI_EMAIL}` (Let's Encrypt); `80:8080` stays for devices and the HTTP-01 challenge |
| `compose/.env.example` | optional `.env` (read by Compose, not passed to the server): `TOMOSHIBI_IMAGE` selects a published image instead of the local build; `TOMOSHIBI_DOMAIN`, `TOMOSHIBI_EMAIL` and `COMPOSE_FILE` for the HTTPS overlay |
| `systemd/tomoshibi.service` | unit for the bare binary: user `tomoshibi`, `StateDirectory=tomoshibi` (`/var/lib/tomoshibi`), `AmbientCapabilities=CAP_NET_BIND_SERVICE`, sandboxing |

Release tooling lives at the repository root: `.goreleaser.yaml` (archives and checksums),
`.github/workflows/release.yml` (tag `v*`: GoReleaser and the multi-arch image to
`ghcr.io/shunnag/tomoshibi`), and the `docker` job of `.github/workflows/ci.yml` (build check, no push).
Planned later (DESIGN 16.2): proxy references, LAN DNS example, Windows zip contents; `.deb`
packages are deferred (docs/ROADMAP.md). The cloud recipe is the Japanese guide
[docs/ja/quickstart-vps.md](../docs/ja/quickstart-vps.md) with the HTTPS overlay.

## Image

- Runs as uid/gid 65532 (distroless `nonroot`); `/data` is created with that owner and mode 0700, so an
  empty named volume takes them over on first mount. A bind mount needs `chown 65532:65532`.
- Listens on 8080 (plain HTTP, published as host port 80). Port 8443 is exposed for HTTPS, served
  while `tls.mode` is not `off` (`TOMOSHIBI_TLS_MODE`, the HTTPS overlay below).
- `ENTRYPOINT /usr/local/bin/tomoshibi`, `CMD serve`, with `ENV TOMOSHIBI_HTTP_LISTEN=:8080`,
  `TOMOSHIBI_HTTP_TLS_LISTEN=:8443` and `TOMOSHIBI_STORAGE_DATA_DIR=/data` (without them the binary would
  try port 80 first). They stay overridable: `environment:` in the Compose file, or flags in
  `command:`, which outrank the environment (DESIGN 15.1). The offline commands find `/data` through the
  same variable, so `--data /data` may be left out of `docker compose run --rm tomoshibi ...`.
- `HEALTHCHECK`: `tomoshibi-healthcheck` every 30 s (start period 30 s). It asks `/healthz` on the port of the
  first address in `TOMOSHIBI_HTTP_LISTEN` (127.0.0.1 unless the address names a host), so changing that
  variable keeps the check working. A listen address given as a flag in `command:` is not visible to it:
  then override the check with `healthcheck: test: ["CMD", "/usr/local/bin/tomoshibi-healthcheck", "http://127.0.0.1:<port>/healthz"]`.
- The build stages run on the build machine's platform and cross-compile, and the runtime stage has no
  `RUN`, so `linux/amd64`, `linux/arm64` and `linux/arm/v7` build anywhere without QEMU.
- Licence files and THIRD_PARTY_NOTICES are copied to `/usr/share/doc/tomoshibi/`.

### Base image pins (multi-arch index digests, read 2026-11-30)

| Stage | Image | Digest |
|---|---|---|
| web | `node:26.13.1-trixie-slim` | `sha256:abe7e5a82b61a8ef67b315b85497c9e65173387ccf2f4a029248184b8e020be5` |
| build | `golang:1.27.4-alpine` (alpine 3.24) | `sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280` |
| runtime | `gcr.io/distroless/static-debian13:nonroot` | `sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5` |

Release actions (pinned by commit in the workflows): goreleaser/goreleaser-action v7.3.0 (GoReleaser
v2.20.3), docker/setup-buildx-action v4.4.1, docker/login-action v4.8.0, docker/metadata-action v6.2.0,
docker/build-push-action v7.4.0.

## Commands

```sh
make docker            # docker build -f deploy/docker/Dockerfile -t tomoshibi:dev .
make container-smoke   # smoke test of tomoshibi:dev: /healthz, transport vectors, seeded vectors over TCP
make compose-up        # docker compose -f deploy/compose/compose.yaml up -d --build
make compose-down      # stop; the volume tomoshibi-data is kept ("down -v" deletes it)
make release-snapshot  # goreleaser release --snapshot --clean: six archives and checksums in dist/
```

## Settings

Every setting can be given as an environment variable `TOMOSHIBI_<KEY>`: the key upper-cased with `.`
replaced by `_` (`server.public_url` is `TOMOSHIBI_SERVER_PUBLIC_URL`; lists such as `tls.domains` are
comma-separated). Put them in the `environment:` section of `compose/compose.yaml` (samples are there)
or of a `compose.override.yaml`; `.env` is read by Compose only. A file `/data/tomoshibi.toml` in the
volume is read too. Settings of the admin settings page given this way are pinned (applied, shown
read-only). `docker compose exec tomoshibi /usr/local/bin/tomoshibi config show` prints the effective
values and where each comes from (secrets redacted). Reference: [docs/dev/settings.md](../docs/dev/settings.md).

## HTTPS overlay

`compose/compose.https.yaml` turns on the built-in HTTPS listener with certificates from Let's Encrypt
(`internal/tlsx`, settings in [docs/dev/settings.md](../docs/dev/settings.md#https-tls)):

```sh
cd deploy/compose
cp .env.example .env          # set TOMOSHIBI_DOMAIN (and TOMOSHIBI_EMAIL)
docker compose -f compose.yaml -f compose.https.yaml config --quiet   # check the merged file
docker compose -f compose.yaml -f compose.https.yaml up -d --build
```

- Ports: `80:8080` from `compose.yaml` stays (devices send plain HTTP to port 80, `/api/v2` is never
  redirected, and the HTTP-01 challenge arrives there); the overlay adds `443:8443` (HTTPS and the
  TLS-ALPN-01 challenge). Both must be reachable from the internet.
- The overlay adds the TLS settings to the environment (`TOMOSHIBI_TLS_MODE=acme`,
  `TOMOSHIBI_TLS_DOMAINS`, `TOMOSHIBI_TLS_EMAIL`, `TOMOSHIBI_HTTP_TLS_LISTEN=:8443`); the image's `CMD` stays.
  Plain-HTTP requests for the web UI are redirected to `https://${TOMOSHIBI_DOMAIN}/` (`server.public_url`
  defaults to it); HSTS stays off.
- The ACME account key and the certificates are kept in the data volume (`/data/acme`, mode 0700), so
  restarts do not request new certificates; backups of the volume contain these private keys.
- An unset `TOMOSHIBI_DOMAIN` makes Compose warn and the server stop with "tls mode acme needs at least
  one domain".
- `COMPOSE_FILE=compose.yaml:compose.https.yaml` in `.env` makes plain `docker compose ...` commands use
  the overlay.

LAN use without a public domain: the self-signed mode (`--tls-mode selfsigned`), described in
[docs/ja/quickstart-docker.md](../docs/ja/quickstart-docker.md#lan-の中で-https-を使う自己署名証明書).

Without `TOMOSHIBI_IMAGE`, the Compose file runs the local image `tomoshibi:dev` and builds it from this
repository when it is missing. The published image (`ghcr.io/shunnag/tomoshibi:latest`, after the first
release) is selected with `TOMOSHIBI_IMAGE` in `deploy/compose/.env`.
