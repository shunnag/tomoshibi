<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Settings

Tomoshibi has two tiers of settings (DESIGN 15, `internal/config`):

- **Bootstrap settings** are needed before the database opens: listeners, TLS, timeouts, connection
  limits, the data directory, logging. They take effect at start. They are defined in
  `internal/config/bootstrap.go` (`DefaultBootstrap`).
- **Runtime settings** are stored in the database (table `settings`), edited in the admin settings page
  and take effect on the next request without a restart. They are defined, with kind, default, range and
  documentation, in the registry `internal/config/registry.go`.

`tomoshibi config defaults` prints every setting of both tiers with its default; the registry is the
source of truth for runtime keys. `tomoshibi config show` prints the effective configuration (below).

## Where settings come from

Precedence, highest first: **flag > environment variable > file > default** (`internal/config/load.go`).

- **Flags** of `tomoshibi serve` (table below; `tomoshibi serve -h`). Bootstrap settings only.
- **Environment variables** `TOMOSHIBI_<KEY>`: the key upper-cased with `.` replaced by `_`, for example
  `TOMOSHIBI_SERVER_PUBLIC_URL`, `TOMOSHIBI_HTTP_LISTEN`, `TOMOSHIBI_TLS_MODE`,
  `TOMOSHIBI_NOTIFY_ALLOW_PRIVATE`. Lists (`http.listen`, `http.trusted_proxies`, `tls.domains`) are
  comma-separated: `TOMOSHIBI_TLS_DOMAINS=a.example.org,b.example.org`. Booleans are `true`/`false`
  (also `1`/`0`, `yes`/`no`, `on`/`off`). **An empty variable counts as unset**, so that an unset
  `${VAR}` in a Compose file falls back to the file or the default.
- **The file** `tomoshibi.toml` (TOML): the one named with `--config FILE` (it must exist), or else
  `<data>/tomoshibi.toml` when it exists, where `<data>` is the data directory of `--data`,
  `TOMOSHIBI_STORAGE_DATA_DIR` or the default. Sections and keys are those of `tomoshibi config defaults`
  (`[http]` `listen = [":8080"]`, `[ingest]` `max_body_bytes = 4194304`); a list key also takes a single
  string. The file in the data directory cannot set `storage.data_dir` to another directory (it was found
  through it); use `--data`, the variable or `--config`. Relative paths are relative to the working
  directory.
- **Defaults** of a bare binary. The container image sets `TOMOSHIBI_HTTP_LISTEN=:8080`,
  `TOMOSHIBI_HTTP_TLS_LISTEN=:8443` and `TOMOSHIBI_STORAGE_DATA_DIR=/data` (deploy/README.md).

**Pinned runtime settings.** A runtime setting given in the file or the environment (flags exist for
bootstrap settings only) is *pinned*: it overrides a value stored in the database (which is kept and
applies again once the pin is removed), the admin settings page shows it read-only with its source, and
`PATCH /admin/settings` answers `409` for it. A pinned `smtp.password` is kept in memory as given
(only values saved in the admin page are encrypted at rest); it is never shown. The offline commands
(`user create|password`, `channel ...`, `device-key add`, `export csv`) apply the pins of the environment
and of `<data>/tomoshibi.toml` too, and find the data directory through `TOMOSHIBI_STORAGE_DATA_DIR` when
`--data` is not given.

**Errors and warnings.** Every value is parsed for its type (integer, boolean, list, enum, range of the
registry) and the bootstrap settings are checked together (minimum timeouts, `host:port` addresses,
CIDR prefixes, `tls.mode`, `server.public_url`, `log.*`). Any error stops the start (exit status 2)
with one message per problem in Japanese and English that names the key, the value as given and its
source: the file and line, the environment variable or the flag, for example
`http.read_timeout_s = "10" (environment variable TOMOSHIBI_HTTP_READ_TIMEOUT_S): must be at least 30`.
Secret values are never quoted. **Unknown keys** in the file (with their line) and unknown `TOMOSHIBI_`
variables are logged as warnings and ignored; the variables of the Compose files (`TOMOSHIBI_IMAGE`,
`TOMOSHIBI_DOMAIN`, `TOMOSHIBI_EMAIL`) and of the tests (`TOMOSHIBI_BIN`, `TOMOSHIBI_PERF`,
`TOMOSHIBI_TEST_LOOPBACK_TARGETS`, which only the e2e build of `make e2e` (build tag `e2e`, `bin/tomoshibi-e2e`) reads) are not settings and are not reported. Settings without effect in this
version (`admin.listen`, `log.access`, `setup.admin_email`, `setup.admin_password_file`) warn when set.
An address of `http.listen` or `http.tls_listen` given by flag, variable or file is explicit: when it
cannot be bound the server stops instead of falling back to `:8080` or `:8443`.

**`tomoshibi config show [--config FILE] [serve flags]`** prints the effective configuration as a TOML
document with the source of every value in a comment (`# environment variable TOMOSHIBI_HTTP_LISTEN`,
`# /data/tomoshibi.toml line 3`, `# flag --listen`, `# default`; pinned runtime settings say
`(pinned)`). Secrets are printed as `"(redacted)"`. It does not open the database, so it works while
the server runs; runtime settings that are not pinned show their default, and the admin settings page
shows the stored values. In a container: `docker compose exec tomoshibi /usr/local/bin/tomoshibi config show`.

## Logging and storage

| Key | Flag | Default | Meaning |
|---|---|---|---|
| `log.level` | `--log-level` | `info` | `debug`, `info`, `warn` or `error`. |
| `log.format` | `--log-format` | `text` | `text` (key=value) or `json` (one object per line). |
| `storage.data_dir` | `--data` | `./tomoshibi-data` | Data directory (database, `secrets.key`, backups, certificates). |
| `storage.sqlite_synchronous` | none | `normal` | SQLite `synchronous` mode: `normal` or `full` (slower, survives power loss of the last commits). |
| `storage.sqlite_readers` | none | 4 | Read-only SQLite connections. |
| `storage.engine` | none | `sqlite` | Only `sqlite` exists (PostgreSQL is deferred, docs/ROADMAP.md). |

This page also explains the settings that protect the device path (`/api/v2`) from overload and abuse
(security review M1, hardening before internet exposure).

## Bootstrap settings of the device path

| Key | Flag | Default | Meaning |
|---|---|---|---|
| `http.read_timeout_s` | `--read-timeout-s` | 60 | Reading a request head and its body; minimum 30 (slow devices, SPEC T15). |
| `http.write_timeout_s` | `--write-timeout-s` | 60 | Writing each reply, counted from the moment it starts; minimum 10 (SPEC A5). |
| `http.max_connections` | `--max-connections` | 2048 | Open connections at a time. When the cap is reached, the oldest connection that is idle in keep-alive or has not sent a complete request head is closed to admit the new one; when there is none, the oldest connection whose reply has made no write progress for 5 s (a client that stopped reading) is closed instead of holding its slot until `http.write_timeout_s`. Only when every connection is busy with a request and making progress does the server wait. A Warn line is logged at most once a minute. |
| `http.max_connections_per_ip` | `--max-connections-per-ip` | 64 | Open connections from one client address; a connection beyond it is closed at once (Warn, at most once a minute). 0 = no limit. Trusted proxies are exempt. Raise it for a large NAT that shares one address. |
| `http.idle_timeout_s` | `--idle-timeout-s` | 30 | Keep-alive idle timeout. Only web UI connections stay open between requests; `/api/v2` replies always close. |
| `http.trusted_proxies` | `--trusted-proxy` (repeatable) | none | Reverse proxies (addresses or CIDR prefixes) whose connections carry forwarded traffic: no raw-space repair, no per-source connection limit, and the client address of their requests is the right-most untrusted `X-Forwarded-For` hop. See [reverse-proxy.md](reverse-proxy.md). |
| `storage.min_free_bytes` | `--min-free-bytes` | 268435456 (256 MiB) | Disk guard: while the data volume has less free space, an ingest request with a valid write key is answered `507 Insufficient Storage` (reason phrase and LF, as every error body) and stores nothing; reads, annotations and deletes keep working. A Warn line is logged at most once a minute. 0 = off. Free space is read with `statfs` on Linux and macOS and with `GetDiskFreeSpaceExW` on Windows; the Windows code is built but has not been run on a Windows host yet, so the guard is unverified there. Other systems have no guard. The same free-space floor (plus the 64 MiB upload limit) is required before a CSV data import is received, and before every chunk of rows its commit stores (507 and a rollback otherwise). A backup needs the size of the database plus this floor free on the backup directory's volume (manual: 507; scheduled: old scheduled backups are rotated away first when that frees enough, otherwise it is skipped and the admin system page warns). Replaces the unused `storage.min_free_mb`. |

## HTTPS (TLS)

The plain-HTTP listeners (`http.listen`) always serve everything, `/api/v2` included and never
redirected (SPEC T1). With `tls.mode` other than `off`, one more listener (`http.tls_listen`) serves the
same handlers over TLS (`internal/tlsx`). `/api/v2` over TLS behaves byte for byte as over plain HTTP:
the TLS connection sits under the wire layer, so the head repair, the framing and the lingering close
are the same (`make vectors-tls` replays every vector over TLS).

| Key | Flag | Default | Meaning |
|---|---|---|---|
| `tls.mode` | `--tls-mode` | `off` | `off`, `acme` (Let's Encrypt or another ACME CA), `files` (certificate and key files) or `selfsigned` (LAN). |
| `http.tls_listen` | `--tls-listen` | `:443` (container: `:8443`, published as 443) | HTTPS listen address while `tls.mode` is not `off`. When the default cannot be bound (port 443 needs privileges on many systems), `:8443` is used with a warning; an explicit address that cannot be bound is an error. Web UI redirects always target port 443 unless `server.public_url` names another port, so set it (or turn `tls.redirect_ui` off) when clients reach HTTPS on another port. |
| `tls.domains` | `--tls-domain` (repeatable) | none | acme: the DNS names of the certificate (at least one; no IP addresses or wildcards); the first is served to clients that send no SNI and is the default public URL. selfsigned: names and IP addresses of the certificate (default: `localhost`, the host name, `127.0.0.1`, `::1`). Empty values are ignored. |
| `tls.email` | `--tls-email` | none | Contact address of the ACME account (optional). |
| `tls.cert`, `tls.key` | `--tls-cert`, `--tls-key` | none | files: PEM certificate chain and private key. Read at start-up and again on `SIGHUP` (`kill -HUP`, `systemctl reload`); a pair that does not load is logged and the previous one stays in use. |
| `tls.acme_directory` | `--acme-directory` | Let's Encrypt production | ACME directory URL, e.g. `https://acme-staging-v02.api.letsencrypt.org/directory` for trials. |
| `tls.redirect_ui` | `--tls-redirect-ui` | `true` | Plain-HTTP requests for the web UI and the native API (`/api/t1`) are answered `308 Permanent Redirect` (method and body kept) to https, so no login sets a session cookie without `Secure`. Never redirected: the device API `/api/v2` and below (also behind extra leading slashes), `/.well-known/acme-challenge/`, `/healthz`. Over HTTPS (and whenever `server.public_url` is https) only the `__Host-tomoshibi_session` cookie is read. The target host is the host of `server.public_url` when that is an https URL, otherwise the host the request named, without its port. |
| `tls.hsts` | `--tls-hsts` | `false` | Send `Strict-Transport-Security: max-age=31536000` on HTTPS web UI and native-API responses (never on `/api/v2`, ACME challenges, `/healthz` or plain HTTP). Browsers then refuse plain HTTP to the host for a year, also for browser-based senders that post to `http://.../api/v2`; enable it only when no such sender exists (SPEC S-08). |
| `server.public_url` | `--public-url` | acme: `https://<first domain>`; otherwise none | Canonical origin of the web UI (Origin check, redirect target). While it is unset the Origin check compares with the request's own Host: the server logs a warning and the admin system page shows `publicUrlWarning` when a listener other hosts can reach is served, and the first-run setup is accepted only at an IP address literal, `localhost` or this URL's host (problem code `setup_host`). With several acme domains the web UI works on the first one only: plain-HTTP UI requests for the others are redirected to it, and state-changing UI requests sent to another name fail the Origin check. The device API answers on every name. |

Behaviour common to all modes:

- TLS 1.2 and 1.3. TLS 1.2 offers ECDHE key exchange with AES-GCM or ChaCha20-Poly1305 only; TLS 1.3
  suites are Go's. Devices whose TLS stack lacks these (old RSA-only or CBC-only stacks) keep using plain
  HTTP, which always works.
- ALPN offers `http/1.1` only (plus `acme-tls/1` in acme mode): the server speaks HTTP/1.1 on both
  listeners (DESIGN 4).
- Session cookies are `Secure` (with the `__Host-` name) on HTTPS requests; on plain HTTP they are not,
  unless `server.public_url` is an https URL.
- Connections on the TLS listener count against `http.max_connections` and the per-source limit like
  plain ones; the TLS handshake runs within `http.read_timeout_s`.

Modes:

- **acme**: certificates are obtained and renewed by `golang.org/x/crypto/acme/autocert` (renewal 30
  days before expiry). The CA validates through HTTP-01 on the plain listener (port 80 must be reachable
  from the internet) or TLS-ALPN-01 on the TLS listener (port 443). At start-up the certificates are
  requested in the background; "ACME certificate ready" or a warning with the reason is logged. The
  account key and certificates are cached in `<data>/acme` (mode 0700); a directory other than Let's
  Encrypt production gets its own sub-directory, so that staging certificates are never served in
  production. Only the configured domains are ever requested (host policy).
- **files**: the server never writes the files; renew them with your own tool and send `SIGHUP`. SIGHUP is
  handled in files mode only (Unix); in the other modes it still ends the process as before.
- **selfsigned**: an ECDSA P-256 certificate, valid 825 days, is generated into
  `<data>/tls/selfsigned-cert.pem` and `selfsigned-key.pem` (directory 0700, key 0600) and reused at
  every start. It is replaced when the configured names are no longer all covered or when it expires
  within 30 days. Browsers show a warning for it (no CA vouches for it); import
  `selfsigned-cert.pem` on a device to trust it there.

Development: `make vectors-tls` runs the vectors over TLS in-process (the runner does not verify the
certificate); `make test-acme` runs the ACME integration test against Pebble in Docker (both challenge
types, then HTTPS).

## Runtime settings of the device path

| Key | Default | Range | Meaning |
|---|---|---|---|
| `ingest.max_body_bytes` | 2097152 | ≥ 1024 | Largest request body; larger is 413 before anything is read (SPEC I3). |
| `ingest.max_points_per_request` | 10000 | ≥ 3000 | Most points one ingest request may carry (each bulk element counts). More is 413, decided while the body is checked and before the channel is looked up, for JSON and form bodies alike. At least 3000 are always accepted (the original daily limit, Appendix C item 7). |
| `ingest.parse_budget_bytes` | 33554432 (32 MiB) | ≥ 0 | Bytes of `/api/v2` request bodies that may be parsed and processed at the same time across the server. Once its body has arrived in full, a request reserves the body's length; when the budget is spent it waits, at most for the read timeout, and is then closed without an answer. A body that is still arriving holds no budget (a client that declares a large body and stalls cannot block others) and is read into a buffer that grows with what has arrived. 0 = no budget. |
| `ingest.failed_key_throttle` | 60 | ≥ 0 | Wrong-key requests (write, read or user key) one client address may make per minute for one channel (a token bucket per address and channel; the user-key calls `list` and `getchannel` share one bucket per address). Beyond it, a request that repeats one of the pair's recent wrong keys exactly is answered 403 `Forbidden` without a database lookup until the bucket refills (one token every 60/N seconds); any other request, in particular one with a valid key, is checked as usual, so devices behind one NAT address keep working while one of them sends a wrong key, and other channels are not affected. A Warn line names the address and the channel. Behind a trusted proxy the client address comes from `X-Forwarded-For`. Earlier builds registered this key as an unused `off`/`on` switch; such a stored value is ignored (logged) and the default applies. |
| `read.max_rows` | 3000 | ≥ 1 | Row cap of an `n=` read (SPEC 1.7). It also caps the point count `n` of a chart, which is at most 6000 in any case: the chart dialog states the cap next to the field, the server refuses a larger `n` (`too_large`), and a stored chart with a larger `n` (imported) shows the newest `read.max_rows` points. Raise it (up to 6000 for charts) to draw more points per tile. |
| `read.max_rows_range` | 100000 | ≥ 1 | Safety cap of day, range and days reads (newest rows kept). |
| `read.concurrent_large_reads` | 4 | ≥ 0 | Day, range and days reads (selections capped by `read.max_rows_range`) running at the same time; further ones wait while their client is connected and within the write timeout. Rows are encoded straight from the database cursor, and a read whose client goes away stops its query. 0 = no limit. |

## Notification targets

Webhook, Slack, ntfy and LINE deliveries go out through one outbound policy (`internal/notify`, DESIGN
13.3, SPEC S-12):

| Key | Default | Meaning |
|---|---|---|
| `notify.allow_private` | `false` | Allow destinations in private ranges: RFC 1918 (`10/8`, `172.16/12`, `192.168/16`), unique local IPv6 (`fc00::/7`) and the shared range `100.64.0.0/10`, for example a Node-RED webhook on the LAN. Users add their own targets, so turning it on lets them make the server send requests into the local network; the admin settings page says so next to the switch. |

Always refused, whatever the setting: loopback (`127/8`, `::1`), link-local (`169.254/16`, `fe80::/10`), cloud
metadata addresses (`169.254.169.254`, `fd00:ec2::254`, `100.100.100.200`, `168.63.129.16`, the names
`metadata.google.internal` and `metadata.goog`), unspecified (`0.0.0.0/8`, `::`) and multicast or broadcast
addresses, `localhost` names and numeric IPv4 spellings such as `2130706433`. IPv4-mapped (`::ffff:a.b.c.d`),
NAT64 (`64:ff9b::/96`) and IPv4-compatible IPv6 addresses are judged by the IPv4 address they carry.

- A literal address is checked when a target is created or edited (a private one while the setting is off
  is answered with the field error code `private_target`, which the UI explains) and again at every
  delivery.
- A host name is resolved once per delivery; only the addresses the policy admits are kept and the
  connection goes to one of them, never to the name, so a second DNS answer (rebinding) cannot change the
  destination. A name whose addresses are all refused is not connected to.
- Redirects are never followed: a 3xx answer is the result of the delivery ("HTTP 302 (redirects are not
  followed; use the final URL)" in the delivery log) and is not retried. A client that does follow
  redirects through the same transport is refused at the next hop before it connects.
- No proxy from the environment is used; connections are not reused.

## How the limits fit together

- **Before authentication** a request costs at most its body: the body is read only for POST and PUT
  routes and processed inside the parse budget; JSON is checked with one pass and no allocation per
  element, the point count is enforced, and points are built only after the channel and the write key
  were accepted.
- **Connections**: one address gets at most `http.max_connections_per_ip`; silent and idle connections, and
  then connections whose reply has not been read for 5 s, give way when the global cap is reached; head and
  body reads keep their 30 s minimum.
- **Reads** honour the client: a GET whose client disconnects is cancelled (the routes that change data
  still run to the end for clients that half-close after sending, SPEC T15).
- **Keys**: user keys and board view tokens are found through a keyed hash (HMAC-SHA-256 with the instance
  secret `<data>/secrets.key`, created on the first start, mode 0600) and confirmed in constant time;
  channel and device keys are compared in constant time. Losing `secrets.key` loses nothing: a new one is
  made and the hashes are rebuilt from the stored keys at the next start.
- **Logs**: net/http server errors (for example running out of file descriptors) are logged at Warn and
  handler panics at Error with the stack; every repeated warning is rate-limited.
