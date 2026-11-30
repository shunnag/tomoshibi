<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# ADR 0001: Wire layer for /api/v2 (spike S1)

- Status: accepted for M1 (proposed by the M0 implementer; the orchestrator decides)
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
| `//api/v2/...` is not an `/api/v2` path for the prefix dispatch (404 from the UI side) | T16 | none observed | Could collapse a leading `//` in the repair (unmeasured) | left to M1 W1 |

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
   response) also need an exemption for 204.

## Consequences and limits

- The repair applies to the first request of a connection only. Later requests on a kept-alive UI
  connection go through stock `net/http`; browsers always send `Host` and HTTP/1.1, so this is moot.
- Not measured here: TLS listeners (the wrapper must sit on the plaintext side, i.e. wrap the
  connections returned by `tls.Listener`), reverse proxies (deferred), Windows and Linux hosts (CI runs
  this test on ubuntu-latest and macOS arm64), behaviour under load. The lingering-close drain is Go's
  fixed 500 ms, not the 2 s of DESIGN 8.3.
- `internal/app.App.ServeConn` (the in-process vector path) hands connections straight to
  `http.Server`; W1 must put the head repair into that path as well (wrap the connection), or the
  HTTP/1.0 and Host-less vectors cannot pass in-process.
- `TestS1` asserts the measured failure pattern inside `go test ./...`; it was measured on
  darwin/arm64 only. A different pattern on Linux would fail the test and must be recorded here.
- `internal/compat` keeps its `Request`/`Response` contract, so a later switch to configuration D
  touches only `internal/wire`.
