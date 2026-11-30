<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Settings

Tomoshibi has two tiers of settings (DESIGN 15, `internal/config`):

- **Bootstrap settings** are needed before the database opens: listeners, timeouts, connection limits,
  the data directory. Precedence: flag > environment `TOMOSHIBI_<SECTION>_<KEY>` > `<data>/tomoshibi.toml` >
  default. Today only the flags are read; the file and the environment follow (docs/ROADMAP.md). They are
  defined in `internal/config/bootstrap.go` (`DefaultBootstrap`).
- **Runtime settings** are stored in the database (table `settings`) and take effect on the next request
  without a restart. They are defined, with kind, default, range and documentation, in the registry
  `internal/config/registry.go`.

`tomoshibi config defaults` prints every setting of both tiers with its default; the registry is the
source of truth for runtime keys. This page explains the settings that protect the device path
(`/api/v2`) from overload and abuse (security review M1, hardening before internet exposure).

## Bootstrap settings of the device path

| Key | Flag | Default | Meaning |
|---|---|---|---|
| `http.read_timeout_s` | `--read-timeout-s` | 60 | Reading a request head and its body; minimum 30 (slow devices, SPEC T15). |
| `http.write_timeout_s` | `--write-timeout-s` | 60 | Writing each reply, counted from the moment it starts; minimum 10 (SPEC A5). |
| `http.max_connections` | `--max-connections` | 2048 | Open connections at a time. When the cap is reached, the oldest connection that is idle in keep-alive or has not sent a complete request head is closed to admit the new one; only when every connection is busy with a request does the server wait. A Warn line is logged at most once a minute. |
| `http.max_connections_per_ip` | `--max-connections-per-ip` | 64 | Open connections from one client address; a connection beyond it is closed at once (Warn, at most once a minute). 0 = no limit. Trusted proxies are exempt. Raise it for a large NAT that shares one address. |
| `http.idle_timeout_s` | `--idle-timeout-s` | 30 | Keep-alive idle timeout. Only web UI connections stay open between requests; `/api/v2` replies always close. |
| `http.trusted_proxies` | `--trusted-proxy` (repeatable) | none | Reverse proxies (addresses or CIDR prefixes) whose connections carry forwarded traffic: no raw-space repair, no per-source connection limit, and the client address of their requests is the right-most untrusted `X-Forwarded-For` hop. See [reverse-proxy.md](reverse-proxy.md). |
| `storage.min_free_bytes` | `--min-free-bytes` | 268435456 (256 MiB) | Disk guard: while the data volume has less free space, an ingest request with a valid write key is answered `507 Insufficient Storage` (reason phrase and LF, as every error body) and stores nothing; reads, annotations and deletes keep working. A Warn line is logged at most once a minute. 0 = off. Measured on Linux, macOS and Windows; other systems have no guard. Replaces the unused `storage.min_free_mb`. |

## Runtime settings of the device path

| Key | Default | Range | Meaning |
|---|---|---|---|
| `ingest.max_body_bytes` | 2097152 | ≥ 1024 | Largest request body; larger is 413 before anything is read (SPEC I3). |
| `ingest.max_points_per_request` | 10000 | ≥ 3000 | Most points one ingest request may carry (each bulk element counts). More is 413, decided while the body is checked and before the channel is looked up, for JSON and form bodies alike. At least 3000 are always accepted (the original daily limit, Appendix C item 7). |
| `ingest.parse_budget_bytes` | 33554432 (32 MiB) | ≥ 0 | Bytes of `/api/v2` request bodies that may be parsed and processed at the same time across the server. Once its body has arrived in full, a request reserves the body's length; when the budget is spent it waits, at most for the read timeout, and is then closed without an answer. A body that is still arriving holds no budget (a client that declares a large body and stalls cannot block others) and is read into a buffer that grows with what has arrived. 0 = no budget. |
| `ingest.failed_key_throttle` | 60 | ≥ 0 | Wrong-key requests (write, read or user key) one client address may make per minute (a token bucket per address). Beyond it, that address's requests are answered 403 `Forbidden` without a database lookup until the bucket refills (one token every 60/N seconds). A Warn line names the address. Behind a NAT all devices share the bucket: one device with a wrong key can lock out the others for a while; raise the value or set 0 (off) there. Behind a trusted proxy the client address comes from `X-Forwarded-For`. Earlier builds registered this key as an unused `off`/`on` switch; such a stored value is ignored (logged) and the default applies. |
| `read.max_rows` | 3000 | ≥ 1 | Row cap of an `n=` read (SPEC 1.7). |
| `read.max_rows_range` | 100000 | ≥ 1 | Safety cap of day, range and days reads (newest rows kept). |
| `read.concurrent_large_reads` | 4 | ≥ 0 | Day, range and days reads (selections capped by `read.max_rows_range`) running at the same time; further ones wait while their client is connected and within the write timeout. Rows are encoded straight from the database cursor, and a read whose client goes away stops its query. 0 = no limit. |

## How the limits fit together

- **Before authentication** a request costs at most its body: the body is read only for POST and PUT
  routes and processed inside the parse budget; JSON is checked with one pass and no allocation per
  element, the point count is enforced, and points are built only after the channel and the write key
  were accepted.
- **Connections**: one address gets at most `http.max_connections_per_ip`; silent and idle connections give
  way when the global cap is reached; head and body reads keep their 30 s minimum.
- **Reads** honour the client: a GET whose client disconnects is cancelled (the routes that change data
  still run to the end for clients that half-close after sending, SPEC T15).
- **Keys**: user keys and board view tokens are found through a keyed hash (HMAC-SHA-256 with the instance
  secret `<data>/secrets.key`, created on the first start, mode 0600) and confirmed in constant time;
  channel and device keys are compared in constant time. Losing `secrets.key` loses nothing: a new one is
  made and the hashes are rebuilt from the stored keys at the next start.
- **Logs**: net/http server errors (for example running out of file descriptors) are logged at Warn and
  handler panics at Error with the stack; every repeated warning is rate-limited.
