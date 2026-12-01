<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Compatibility vectors (compat-tests/vectors)

The vectors are the acceptance test of the device API `/api/v2` (SPEC section 1, Appendix C).
They are written from the SPEC only, use synthetic ids and keys (CLEANROOM.md), and are **owned by
the orchestrator**: implementers never edit a vector to make it pass. A wrong vector is reported to
the orchestrator, who fixes it.

## Running

```sh
make vectors                                   # in-process, prints the PASS/FAIL table
go run ./compat-tests/runner -run 'c06-' -v    # selected vectors, with every failure message
go run ./compat-tests/runner -addr 127.0.0.1:8080 -transport-only   # against a running server
make container-smoke DOCKER_IMAGE=tomoshibi:dev   # an image over TCP: transport set plus seeded vectors
```

- **In-process mode** (default) starts the real server stack (`internal/app`) on a fresh temporary
  data directory per vector, loads the pre-state through the store, drives a fake clock and connects
  through an in-memory pipe (`vector.Pipe`, which supports half-close). It opens no socket, so it runs
  in a network-less sandbox.
- **TCP mode** (`-addr host:port`) sends the same bytes over a real socket. It cannot load pre-state:
  vectors with a `given` block are SKIPPED unless `-transport-only` is set, which runs every request
  without pre-state and checks only the transport invariants (below).
- **Seeded TCP mode** (`-seed DIR`, then `-seeded`) runs stateful vectors with every check against a
  server the runner does not start (a container image): `-seed DIR -run RE` writes each selected
  vector's pre-state into its own data directory `DIR/<id>` through the store and exits; the server
  is started on `DIR/<id>`, and `-addr host:port -seeded -run '^<id>$'` runs that one vector. The
  server's clock is real, so only vectors whose expectations do not depend on the clock can pass;
  steps with `advance_ms` fail. `scripts/container-smoke.sh` (`make container-smoke`, CI job
  `container`) runs the transport set and the clock-independent subset this way against the image.
- Exit status: 1 when a vector fails, unless `-allow-fail` (for exploration only). `make vectors`
  and CI run strictly: any FAIL fails them. `optional: true` vectors report XFAIL instead of FAIL and
  never fail the run (SPEC T12a).

## File format (`format: "tomoshibi-vector/1"`)

One YAML file per vector. Unknown members are errors (a typo must not disable an assertion). Strings
that carry protocol bytes are written as YAML double-quoted strings so that `\r`, `\n` and
`\"` are explicit; block scalars are not used for request bytes because YAML normalises their line ends.

```yaml
format: "tomoshibi-vector/1"
id: "c01-arduino-send"            # unique; file name = id + .yaml
title: "..."
spec: ["T3", "T4", "C.1"]         # SPEC rule ids and Appendix C items ("C.n")
tags: ["transport", "ingest"]     # "transport": the request framing is the point (spike S1 replays these)
optional: false                   # true: best-effort behaviour, failure = XFAIL
given:                            # pre-state, loaded before the first step
  clock: "2026-11-30T03:00:05.120Z"       # fake server time (RFC 3339, ms)
  settings: {"compat.trailing_newline": false}   # runtime settings by registry key
  users:    [{id: 70001, email: "...@example.invalid", userKey: "0a1b2c3d4e5f607182", role: "member"}]
  channels: [{ch: 70001, user: 70001, writeKey: "...", readKey: "...", public: false,
              createdZone: "auto", devkeys: ["AA:BB:CC:DD:EE:01"], fields: {d1: {name: "", color: "1"}},
              minIntervalMs: 5000, dailyCap: 3, name: "", desc: ""}]
  points:   [{ch: 70001, created: "2026-11-30T02:00:00.000Z", d1: 1, loc: [139.7, 35.6], cmnt: "x", hide: true, rcv: "..."}]
  points_gen: [{ch: 70001, count: 3000, start: "2026-11-30T00:00:00.000Z", step_ms: 1000, fields: ["d1"]}]
steps:
  - name: "send"
    advance_ms: 100               # move the fake clock before this step
    request:
      line: "POST /api/v2/channels/70001/data HTTP/1.1"
      headers: ["Host: ambidata.io", "Content-Length: {len}", "Content-Type: application/json"]
      body: "{\"writeKey\":\"a1b2c3d4e5f60718\",\"d1\":\"23.50\"}\r\n"
      eol: "crlf"                 # crlf (default) or lf, for the head
      writes: [{len: "head", pause_after_ms: 30}, {len: "rest"}]   # segmentation; len: head | rest | N
      wait_for_continue: false    # send the head, wait up to 1 s for "100 Continue", then the body
    expect:
      status_line: "HTTP/1.1 200 OK"
      status: 200
      headers: {Content-Type: "text/plain; charset=utf-8"}   # exact values, names case-insensitive
      present_headers: [...]
      absent_headers: [...]
      body: "OK"                  # exact bytes
      body_prefix: "..."
      body_suffix: "..."
      body_contains: ["..."]
      body_not_contains: ["..."]
      body_regex: ["..."]         # Go regular expressions
      body_single_line: true      # no LF except, optionally, as the last byte
      json_array_len: 3000
      interim_100: 1              # exact number of "100 Continue" interim responses
      skip_transport: false       # disable the transport invariants (never used by seed vectors)
```

Request alternatives: `raw` gives the complete request bytes (for chunked bodies, odd heads); `line` +
`headers` + `body` (or `body_gen`) are assembled with `eol`. `{len}` is replaced by the body length.
`body_gen` builds large bodies: `prefix`, `count` copies of `item` joined by `separator`, `suffix`;
in `item`, `{i}` is the 0-based index, `{n}` the 1-based index and `{ts}` = `ts_start + i*ts_step`;
`pad_to` inserts spaces before `suffix` to reach an exact body size (413 boundary tests).

## Pre-state semantics (in-process mode)

Loaded in this order: settings (validated by the settings registry), users, channels (each with its
default board, as channel creation does; limit overrides applied after creation), points, then
generated points. Points are stored through `store.Points.Ingest` one request per listed point, with
the arrival time `rcv` (default: `clock`), so they move `lastpost`, `lastdata` and the day counter
like device posts; a `hide` member is applied afterwards. `points_gen` stores its points in one
request.

## Transport invariants (always checked)

`vector.CheckTransport` applies these to every `/api/v2` response, whatever the request was (SPEC T3,
T4, T5, T9, T10, T15):

- the status line starts with `HTTP/1.1 `;
- exactly one `Content-Length`, equal to the number of body bytes received, except on a `204`;
- **204 rule:** a `204` (the `OPTIONS` preflight) carries **no** `Content-Length` and no body (SPEC
  T10 as amended by A2; RFC 9110 section 8.6, which `net/http` enforces);
- `Connection: close` and `Access-Control-Allow-Origin: *`;
- none of `Transfer-Encoding`, `Content-Encoding`, `Location`, `Set-Cookie`, `Server`, `X-Powered-By`,
  `Strict-Transport-Security`, `Access-Control-Allow-Credentials`;
- the server closes the connection after the response.

`skip_transport: true` disables these checks for one step; no vector uses it.

## Seed set (M0)

85 vectors drawn from Appendix C items 1-13 (prefixes `c01`-`c13`) plus the optional item 21
(`c21-raw-space-in-target`). In M0 every vector fails (the handlers answer 501 and the store's point
methods are stubs); milestone M1 makes them pass. Items 14-20 (proxies, TLS, monitors, URL shapes) and
the timing checks of items 3, 4 and 15 belong to later layers (device simulators, TCP mode, lab).

The 204 question of ADR 0001 is settled: SPEC amendment A2 dropped `Content-Length: 0` from T10,
`c12-cors` asserts that the preflight has no `Content-Length`, and `vector.CheckTransport` has the 204
rule above.

Pending with SPEC amendment A1: while `compat.trailing_newline` is on (default), error bodies end with
one LF counted in `Content-Length`; `OK` does not. The error-body expectations of the vectors change
with the implementation of A1 (vectors are owned by the orchestrator).
