<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# ADR 0001: Wire layer for /api/v2 (spike S1)

- Status: accepted; built in M1 (see "What M1 built"); amended after the M1 gate by SPEC amendments A1, A2 and A5
  (see "Amendments after the M1 gate")
- Date: 2026-11-30
- Context documents: SPEC.md section 1.1 (T1-T18), Appendix B (clients), Appendix C (checklist);
  DESIGN.md section 8 and conflict 1. The orchestrator's M0 override replaces DESIGN conflict 1
  ("own responder now") with this spike: **stock `net/http` behind a listener wrapper that repairs
  the request head, unless a failure maps to a real client that only a custom responder can satisfy.**

## Question

Which transport-level rules of SPEC 1.1 does a stock Go `net/http` server violate when the
`/api/v2` handler itself sets `Content-Length` and `Connection: close` explicitly (never chunked,
never compressed, never redirected)? For each violation: does an observed client (SPEC Appendix B)
depend on it, and can a repair of the request head before `net/http` parses it fix it?

## Method (re-runnable)

`compat-tests/spike/s1` starts four loopback servers and replays every vector tagged `transport`
(`compat-tests/vectors`, first step) plus 12 spike-only probes over raw TCP, with the segmentation
and pauses the vectors specify. Each response is checked against the transport invariants of SPEC
1.1 (`vector.CheckTransport`: status line starts with `HTTP/1.1 `, exactly one `Content-Length`
equal to the body, no `Transfer-Encoding`/`Content-Encoding`/`Location`/`Set-Cookie`/`Server`/
`X-Powered-By`/HSTS/`Access-Control-Allow-Credentials`, `Connection: close`,
`Access-Control-Allow-Origin: *`, server closes the connection). A server-side connection wrapper
counts `Write` calls; the handler records whether it ran and how many body bytes it received.

| Config | What runs |
|---|---|
| A | stock `http.Server`; `/api/v2/` mounted on an `http.ServeMux` |
| B | stock `http.Server`; `/api/v2` dispatched by path prefix before any mux |
| C | B behind `RepairListener` (prototype): injects `Host` when missing, percent-encodes raw spaces in the target (request line with more than three tokens whose last token is `HTTP/x.y`), rewrites `HTTP/1.0` to `HTTP/1.1` for `/api/v2` targets (dropping `Expect` for them), normalises line ends |
| D | C without the version rewrite; the handler hijacks the connection and writes status line, fixed-order headers and body itself in one write |

Reproduce: `go test ./compat-tests/spike/s1 -run TestS1 -v -s1.long -s1.out=/tmp/s1.md` (`-s1.long`
uses the 10 s mid-body pause of Appendix C item 15; without it the pause is 1.5 s and the test is part
of `go test ./...`). `TestS1` also asserts the failure pattern below (`knownFailures`), so a Go
release that changes any of it fails the test and this ADR must be revisited.

## Results (measured)

Measured with go1.27.4 on darwin/arm64 (`-s1.long`). Cell = transport-invariant result, status line in parentheses.

| Case | Rule | A: stock + ServeMux | B: stock, prefix dispatch | C: B + head repair | D: C + hijacked writer | Client that depends on it (Appendix B) |
|---|---|---|---|---|---|---|
| c01-arduino-send | T1 T3 T4 T5 T6 T8 T9 I2 I8 C.1 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | B.1 official Arduino library v0.0.3..v1.0.5 (group A) |
| c02-absolute-form-target | T2 DESIGN-8.2 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | none observed |
| c02-bare-lf | T13 DESIGN-8.2 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | none observed |
| c02-chunked-request-body | T17 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | none observed |
| c02-expect-100-continue | T18 C.15 | pass (HTTP/1.1 200 OK; 1 interim 100) | pass (HTTP/1.1 200 OK; 1 interim 100) | pass (HTTP/1.1 200 OK; 1 interim 100) | pass (HTTP/1.1 200 OK; 1 interim 100) | B.1 webhook-style senders using shell + curl (generic tools only) |
| c02-host-ip-literal | T2 C.2 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | B.1 Arduino <= v0.0.2, Node 0.1.x, Node-RED node, Java client (group B) |
| c02-host-with-port | T2 C.2 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | none observed in B.1 (T2 lists the form) |
| c02-http10-no-host | T2 T3 C.2 | FAIL (HTTP/1.0 200 OK): T3 | FAIL (HTTP/1.0 200 OK): T3 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | B.1 webhook-style senders: "HTTP/1.0 and odd header casing occur" |
| c02-http10-with-host | T3 C.2 | FAIL (HTTP/1.0 200 OK): T3 | FAIL (HTTP/1.0 200 OK): T3 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | B.1 webhook-style senders: "HTTP/1.0 and odd header casing occur" |
| c02-http11-no-host | T2 C.2 | FAIL (HTTP/1.1 400 Bad Request: missing required Host header; handler not reached): T4 no Content-Length; T9 | FAIL (HTTP/1.1 400 Bad Request: missing required Host header; handler not reached): T4 no Content-Length; T9 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | none observed (B.1 reports missing Host only with HTTP/1.0) |
| c02-lowercase-headers | T13 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | B.1 webhook-style senders (odd header casing) |
| c02-slow-segmented-body | T17 C.15 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | B.1 Arduino library (30 ms pauses), LTE/modem ports (slower) |
| c21-raw-space-in-target | T12a C-36 C.21 | FAIL (HTTP/1.1 400 Bad Request; handler not reached): T4 no Content-Length; T9 | FAIL (HTTP/1.1 400 Bad Request; handler not reached): T4 no Content-Length; T9 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | B.1 official Python/MicroPython module, start/end reads (inferred, T12a) |
| s1-options-preflight | T10 | FAIL (HTTP/1.1 204 No Content): T4 no Content-Length | FAIL (HTTP/1.1 204 No Content): T4 no Content-Length | FAIL (HTTP/1.1 204 No Content): T4 no Content-Length | pass (HTTP/1.1 204 No Content) | B.1 JS library 1.0.x in browsers (preflight; browsers do not need Content-Length on 204) |
| s1-read-3000-rows | T4 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | B.1 Arduino read() n=3000; parsers read to LF, no client needs a single write |
| s1-servemux-double-slash | T1 | FAIL (HTTP/1.1 307 Temporary Redirect; handler not reached; Location: /api/v2/channels/70001/data): T15 Location: /api/v2/channels/70001/data; T5 no Connection: close; T9; T5 no close | FAIL (HTTP/1.1 404 Not Found; handler not reached): T5 no Connection: close; T9; T5 no close | FAIL (HTTP/1.1 404 Not Found; handler not reached): T5 no Connection: close; T9; T5 no close | FAIL (HTTP/1.1 404 Not Found; handler not reached): T5 no Connection: close; T9; T5 no close | none observed (plausible after a user-edited base URL ending in /, B.2 source-level options) |
| s1-servemux-dot-segment | T1 | FAIL (HTTP/1.1 307 Temporary Redirect; handler not reached; Location: /api/v2/channels/70001/data): T15 Location: /api/v2/channels/70001/data; T5 no Connection: close; T9; T5 no close | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | none observed |
| s1-servemux-bare-prefix | T1 T16 | FAIL (HTTP/1.1 307 Temporary Redirect; handler not reached; Location: /api/v2/): T15 Location: /api/v2/; T5 no Connection: close; T9; T5 no close | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | none observed |
| s1-post-without-content-length | T17 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | none observed |
| s1-mid-body-pause | T17 C.15 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | B.1 LTE / modem ports (slow senders) |
| s1-expect-100-http10 | T18 | FAIL (HTTP/1.0 200 OK): T3 | FAIL (HTTP/1.0 200 OK): T3 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | none observed |
| s1-trailing-bytes-after-body | DESIGN 8.3 lingering close | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | none observed |
| s1-raw-percent-plus-colon-query | T12 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | B.1 Arduino getchannel (device keys inserted unencoded) |
| s1-accept-encoding-gzip | T4 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | B.1 JS library 1.0.x / browsers send Accept-Encoding |
| s1-absolute-form-without-host | T2 | FAIL (HTTP/1.1 400 Bad Request: missing required Host header; handler not reached): T4 no Content-Length; T9 | FAIL (HTTP/1.1 400 Bad Request: missing required Host header; handler not reached): T4 no Content-Length; T9 | pass (HTTP/1.1 200 OK) | pass (HTTP/1.1 200 OK) | none observed |

Further observations (configuration B):

- Header order is alphabetical (`Access-Control-Allow-Origin, Connection, Content-Length, Content-Type,
  Date`): `net/http` sorts header names. DESIGN 8.3 asked for a fixed order; SPEC 1.1 does not, and no
  Appendix B client depends on it (the Arduino parser skips to the blank line). Verdict: accept.
- Writes: every small response went out in **one** `Write`; the 3000-row read (about 150 KB) and a
  100-row read used **two** back-to-back writes. T4 ("written together without delay") holds; no client
  in Appendix B needs a single write. Configuration D shows one write is possible if ever needed.
- Requests rejected by `net/http` itself (missing `Host` on HTTP/1.1, raw space, malformed head) are
  answered by Go before the handler runs: `400 Bad Request`, body like
  `400 Bad Request: missing required Host header`, **no** `Content-Length`, **no**
  `Access-Control-Allow-Origin`, connection closed. With the head repair these cases reach the handler.
- `Content-Length: 0` on the `204` preflight is **removed by `net/http`** (it deletes
  `Content-Length` and `Content-Type` on 204, as RFC 9110 section 8.6 requires of servers).
- Lingering close: after `Connection: close` Go half-closes the socket and waits about 500 ms before
  closing (`rstAvoidanceDelay`); trailing bytes after the body did not turn into a reset that destroyed
  the reply (`s1-trailing-bytes-after-body`).
- `Expect: 100-continue` on HTTP/1.1 produced exactly one interim `HTTP/1.1 100 Continue`; on HTTP/1.0
  the header is ignored (T18 as written).
- Chunked request bodies, bare-LF heads, lower-case header names, absolute-form targets with a `Host`
  header, slow and segmented bodies (8-byte writes with 30 ms pauses, a 10 s pause mid-body), a POST
  without `Content-Length` (empty body), raw `:`, `+` and an invalid `%` escape in the query
  (`RawQuery` arrives byte-identical), and `Accept-Encoding: gzip` (no compression) all pass on stock
  `net/http`.

## Mandated cases: summary and verdicts

| Case | Stock net/http behaviour (measured, configs A/B) | Client that depends on it (Appendix B) | Verdict |
|---|---|---|---|
| HTTP/1.1 request without `Host` | `400 Bad Request: missing required Host header` written by Go before the handler runs; no `Content-Length`, no `Access-Control-Allow-Origin` | none observed (B.1 reports a missing Host only with HTTP/1.0) | **repair**: inject `Host` (config C passes) |
| Raw space in the request target | `400 Bad Request` before the handler | B.1 official Python/MicroPython module, `start`/`end` reads (inferred; T12a optional, direct listener only) | **repair**: percent-encode the spaces (C passes) |
| Status line for an HTTP/1.0 request | `HTTP/1.0 200 OK` (T3 violated) | B.1 webhook-style senders ("HTTP/1.0 ... occur"); none of them is recorded as searching for the literal `HTTP/1.1` | **repair**: rewrite the version to HTTP/1.1 for `/api/v2` targets (C passes; D also passes) |
| Bare-LF line endings | accepted, response correct | none observed | **pass, no action** |
| Absolute-form target | accepted when a `Host` header is present; `400` without one | none observed | **pass**; the Host-less variant is covered by the Host injection (C passes) |
| `Expect: 100-continue` | HTTP/1.1: exactly one `HTTP/1.1 100 Continue`, then the answer; HTTP/1.0: header ignored | B.1 webhook-style senders using shell + curl (generic tools) | **pass, no action** |
| Slow / segmented body | complete body delivered to the handler (8-byte writes with 30 ms pauses; a 10 s pause mid-body) with `ReadTimeout` 60 s | B.1 Arduino library (30 ms pauses), LTE/modem ports | **pass, no action** (keep read timeouts at or above 30 s) |
| Chunked request body | decoded | none observed | **pass, no action** |
| Headers Go adds that SPEC 1.1 forbids | on handler-written `/api/v2` responses Go adds only `Date` (allowed); never `Transfer-Encoding` or `Content-Encoding` when `Content-Length` is set. The only forbidden header observed is `Location` on the 307 redirects of `http.ServeMux` (config A). Go also removes `Content-Length` from 204 responses | none observed (redirects); browsers only (204) | **dispatch `/api/v2` before any mux**; 204: decision below |

## All failures, the clients that depend on them, verdicts

| Failure (stock) | Rule | Client that depends on it (Appendix B) | Head repair fixes it? | Verdict |
|---|---|---|---|---|
| HTTP/1.0 request answered with an `HTTP/1.0` status line | T3 | B.1 "webhook-style senders" (HTTP/1.0 occurs). No B.1 row records that such a sender also searches for the literal `HTTP/1.1`; the literal search is the Arduino parser, which itself sends HTTP/1.1 | **Yes, measured (C)**: rewriting the version to HTTP/1.1 for `/api/v2` targets. Safe because every `/api/v2` reply carries `Content-Length` and `Connection: close`. Also fixed by D | repair |
| HTTP/1.1 request without `Host` rejected with 400 before the handler | T2 | none observed (B.1 reports a missing Host only together with HTTP/1.0, which stock accepts) | **Yes, measured (C)**: inject a `Host` header | repair |
| Absolute-form target without `Host` rejected with 400 | T2 | none observed | **Yes, measured (C)** | repair |
| Raw space in the request target rejected with 400 | T12a (optional) | B.1 official Python/MicroPython module, `start`/`end` reads (inferred, C-36) | **Yes, measured (C)**: percent-encode the spaces between the first and the last token | repair (direct listener only, as T12a says) |
| `Content-Length: 0` dropped from the `204` preflight | T10 (and the T4 "every response" wording) | B.1 JS library 1.0.x in browsers: preflights are made by the browser, which does not need `Content-Length` on 204 | No (response side). Fixed by D (hijacked writer) | **needs a decision**, see below |
| `http.ServeMux` answers `/api/v2`, `/api/v2/..././...` and `//api/v2/...` with a 307 redirect | T1 | none observed (`//` is plausible after a user edits a base URL ending in `/`, B.2 source-level options) | Not needed: dispatch `/api/v2` by path prefix before any mux (B) | dispatch by prefix |
| `//api/v2/...` is not an `/api/v2` path for the prefix dispatch (404 from the UI side) | T16 | none observed | Could collapse a leading `//` in the repair (unmeasured) | left to M1 W1; done: `wire.IsAPIPath` dispatches it to `/api/v2` |

**No failure maps to an observed client that only a custom responder can satisfy.** The one
response-side deviation (Content-Length on 204) concerns browsers only.

## Decision

1. M1 builds the wire layer as **stock `net/http`** (`http.Server` with `ReadHeaderTimeout` and
   `ReadTimeout` from `http.read_timeout_s`, default 60 s, minimum 30 s; `MaxHeaderBytes` 16 KiB)
   **behind a listener wrapper that repairs the head of the first request on each connection**:
   inject `Host` when missing; percent-encode raw spaces inside the target; for `/api/v2` targets
   rewrite `HTTP/1.0` to `HTTP/1.1` and drop `Expect`; normalise bare-LF line ends; reject heads
   over 16 KiB. The prototype is `compat-tests/spike/s1/repair.go`; W1 writes the product version
   in `internal/wire` with pipe tests and fuzzing.
2. The top-level handler dispatches any target whose path is `/api/v2` or below to the
   `internal/compat` handlers **before** any `http.ServeMux` (implemented in `internal/app` in M0).
3. `/api/v2` responses are written with explicit `Content-Type`, `Content-Length`,
   `Access-Control-Allow-Origin: *` and `Connection: close` (`internal/wire.WriteHTTP`, M0 baseline).
   Header order is whatever `net/http` writes (alphabetical); DESIGN 8.3's fixed order is dropped.
4. No custom responder is built. Configuration D is kept as the documented fallback: if a real client
   is ever found that needs byte control of the response (single write, header order, 204 with
   `Content-Length`), the `/api/v2` handler hijacks the connection and writes the bytes itself;
   request parsing stays with `net/http`.
5. **Open for the orchestrator (SPEC owner): T10 asks for `Content-Length: 0` on the 204 preflight**,
   which `net/http` removes and RFC 9110 forbids. Options: (a) amend T10 to "204 without
   Content-Length" (recommended: no client depends on it); (b) answer `OPTIONS` through the hijacked
   writer; (c) answer preflights with `200` and `Content-Length: 0`. Vector `c12-cors` currently
   asserts T10 literally and will fail under (a) until the orchestrator edits it; under (a) the
   runner's transport invariants (`vector.CheckTransport`, which demand `Content-Length` on every
   response) also need an exemption for 204. **Resolved after the M1 gate: SPEC amendment A2 chose (a).**

## Consequences and limits

- The repair applies to the first request of a connection only. Later requests on a kept-alive UI
  connection go through stock `net/http`; browsers always send `Host` and HTTP/1.1, so this is moot.
- Not measured here: TLS listeners (the wrapper must sit on the plaintext side, i.e. wrap the
  connections returned by `tls.Listener`), reverse proxies (deferred), Windows and Linux hosts (CI runs
  this test on ubuntu-latest and macOS arm64), behaviour under load. The lingering-close drain is Go's
  fixed 500 ms, not the 2 s of DESIGN 8.3. (M1's `wire.Conn` drains for 2 s itself; see "What M1 built".)
- `internal/app.App.ServeConn` (the in-process vector path) hands connections straight to
  `http.Server`; W1 must put the head repair into that path as well (wrap the connection), or the
  HTTP/1.0 and Host-less vectors cannot pass in-process. (Done in M1: `ServeConn` wraps the connection
  in the same `wire.Conn` as the listeners.)
- `TestS1` asserts the measured failure pattern inside `go test ./...`; it was measured on
  darwin/arm64 only. A different pattern on Linux would fail the test and must be recorded here.
- `internal/compat` keeps its `Request`/`Response` contract, so a later switch to configuration D
  touches only `internal/wire`.

## What M1 built

`internal/wire` is the product version of configuration C, with the dispatch of decision 2 and the
writer of decision 3.

- **Head repair** (`RepairHead`, `head.go`), applied to the first request head of every connection,
  each repair only when needed (a head that needs none passes byte-identical; kept header lines are
  copied byte for byte):
  - empty lines before the request line are dropped;
  - on direct listeners only, raw spaces inside the target are percent-encoded and spaces around it
    trimmed (T12a): the method is the first token, the version the last;
  - for `/api/v2` targets: `HTTP/1.0` becomes `HTTP/1.1` (T3) and every `Expect` is dropped (T18); on
    HTTP/1.1 an `Expect` without the `100-continue` token is dropped, because `net/http` would answer
    417 itself; a missing, repeated or malformed `Host` is replaced by one empty `Host` (T2);
  - for other targets an HTTP/1.1 request without `Host` gets an empty `Host` (RFC 9112 section 3.2).

  `FuzzRepairHead` (`make fuzz-wire`) checks the repair against `net/http`.
- **Connection wrapper** (`Conn`, `Conns`, `conn.go`): a head over 16 KiB (`MaxHeadBytes`) is answered
  with a framed `431` (`Content-Length`, `Access-Control-Allow-Origin: *`, `Connection: close`); an
  incomplete head (read deadline, EOF, reset) is closed silently instead of getting Go's unframed 400;
  close is a half-close followed by a background drain of at most 2 s (`DefaultLinger`, the value of
  DESIGN 8.3, replacing Go's 500 ms observed in the spike); the connection cap
  (`http.max_connections`, default 2048) releases a slot only when the socket is really closed, and
  shutdown waits for the drains.
- **Dispatch and adapter** (`adapter.go`): `Dispatch` routes every path that `IsAPIPath` accepts
  (`/api/v2` and below, also behind a run of leading slashes) before any `http.ServeMux`. `HTTPHandler`
  reads the whole body before the handler runs (T17): a declared body over `ingest.max_body_bytes` is
  not read at all and gets 413 without `100 Continue`; a body that cannot be read completely closes the
  connection without an answer. The handler runs on a context that survives a client half-close (SPEC
  amendment A4), because simple socket senders shut down their sending side after the request.
- **Server** (`NewServer`): `ReadHeaderTimeout` and `ReadTimeout` from `http.read_timeout_s` (default
  60 s; `tomoshibi serve` refuses less than 30 s), `MaxHeaderBytes` 16 KiB for later requests on a
  kept-alive connection.
- **In-process path**: `App.ServeConn` puts the same `Conn` in front of `http.Server`, so the vectors
  run in-process through the repair.

## Amendments after the M1 gate

The SPEC owner added amendments A1-A6 at the top of SPEC.md. Three of them concern this layer.

- **A2 (T10), built in M1.** The `204` preflight carries no `Content-Length` and no body (RFC 9110
  section 8.6), which is option (a) of decision 5. `WriteHTTP` lets `net/http` remove the header;
  `vector.CheckTransport` exempts 204 from "`Content-Length` on every response" and instead fails a 204
  that has `Content-Length` or body bytes; `c12-cors` asserts the absence.
- **A1 (T8), decided.** While `compat.trailing_newline` is on (default), error bodies (`Forbidden`,
  `Not Found`, `Payload Too Large`, `Too Many Requests`, `Invalid JSON format`) end with one LF that
  `Content-Length` counts; with the switch off they have none. The success body `OK` stays without LF.
  Reason: measured in the client lab, the official Arduino library's `read()` and `getchannel()` wait
  for their whole stream timeout (30 s by default) on a reply other than 200 that has no LF. In this
  tree `compat.Text` still writes no LF; the change belongs to `internal/compat` (the wire layer copies
  the body as it is) and to the error-body vectors.
- **A5 (write deadline), decided.** Every response gets a write deadline (`http.write_timeout_s`,
  default 60 s), so that a client that stops reading cannot hold a connection slot indefinitely. In
  this tree `NewServer` sets no `WriteTimeout` and the setting is not in `internal/config` yet.

## Open items

- A1 and A5 as described above.
- TLS listeners (M5): done. `internal/tlsx` puts TLS under the wrapper (`Server.Listener`), so the
  repair works on the plaintext side; `wire.TLSFromContext` gives handlers the TLS state that net/http
  cannot see. All vectors pass over TLS (`make vectors-tls`).
- Reverse proxies: not measured; the proxy test matrix is deferred (docs/ROADMAP.md). The raw-space
  repair stays on direct listeners only.
- Only the first request of a connection is repaired (unchanged).
- `TestS1` asserts the failure pattern measured on darwin/arm64; a different pattern on another
  platform must be recorded here.
