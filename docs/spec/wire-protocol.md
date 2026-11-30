<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Tomoshibi device protocol compatibility

Status: public reference, derived from the Tomoshibi behaviour specification (revision 2) with the orchestrator
amendments A1-A6 of 2026-11-30 applied.
Audience: people who run a Tomoshibi instance, write firmware or scripts against it, or implement and test the server.

## 1. Purpose and scope

Tomoshibi is an open-source, self-hosted server that speaks the device-facing HTTP API of the discontinued Ambient IoT
data service. The goal is that existing devices, scripts and client libraries can be pointed at a Tomoshibi instance
without reflashing or editing them wherever that is technically possible.

This document covers only the device-facing contract under the base path `/api/v2`: sending data, reading data, reading
channel properties, looking up a channel by device key, annotating a point, and deleting a channel's data. The web UI,
account management and dashboards are outside its scope.

### 1.1 Where each statement comes from

Every rule carries one of these source labels.

| Label | Meaning |
|---|---|
| **LIB** | What a published client library sends or how it handles a response: the official Arduino, Python/MicroPython, JavaScript/Node and Node-RED clients, and published third-party clients (Go, Java, Unity and others), described generically. |
| **DOC** | The publicly published documentation pages of the original service (API reference, limits page, sample pages). Facts only, in our own words. |
| **ARCH** | The shape of archived responses of the public API: header names, member names, types and ordering. Never the values. |
| **Tomoshibi decision** | A choice made by this project where the three sources above are silent or disagree. Decisions prefer lenient acceptance and whatever real clients depend on. Where a rule is marked this way, the behaviour of the original service is **not established** by the sources above. |

Rules without a "Tomoshibi decision" mark describe what deployed clients rely on; they are not configurable unless a
switch is named.

Terms: "instance time zone" is the configuration value `TZ` (default `Asia/Tokyo`). "Owner" is the user who owns a
channel. A hex key is a lower-case hexadecimal string.

## 2. Transport rules

All rules apply equally to the HTTP and the HTTPS listener.

| # | Rule | Source |
|---|---|---|
| T1 | Listen on plain HTTP port 80 and, recommended, HTTPS 443 with identical behaviour. An `/api/v2` request is never answered with a redirect (no http-to-https, no trailing-slash redirect). | LIB (most microcontroller clients use plain HTTP on port 80); Tomoshibi decision for the rule |
| T2 | The Host header is ignored: the original host name `ambidata.io` (with or without `:80`), the literal address `54.65.206.59` that old library versions use, any LAN name or address, `host:port`, and a missing Host header (HTTP/1.0) are all accepted. | LIB; Tomoshibi decision for the rule |
| T3 | HTTP/1.0 and HTTP/1.1 requests are accepted. The status line always begins with the literal `HTTP/1.1 ` followed by the three-digit code and a space, also for HTTP/1.0 requests. HTTP/2-only service is not offered on device-facing listeners. | LIB (official Arduino library, response parser: it searches for that literal and reads anything else as status 0) |
| T4 | Every response except the 204 preflight (T10) has `Content-Length` and is never chunked, even for the largest reads. No `Content-Encoding` on `/api/v2`, whatever `Accept-Encoding` says. Headers and body are written together. | LIB (hand-written parsers); Tomoshibi decision |
| T5 | `Connection: close` is sent and the connection is closed after each `/api/v2` response; keep-alive is never required. | ARCH |
| T6 | JSON success bodies: `Content-Type: application/json; charset=utf-8`; compact JSON (no space after `:` or `,`) on a single line, UTF-8, no BOM. | ARCH; LIB |
| T7 | Every JSON success body is followed by exactly one LF (0x0A), counted in Content-Length. Archived bodies end without one, but the official Arduino read and device-key lookup calls take the body with a read-until-LF call and otherwise return only when their stream timeout (default 30 s) expires. One LF is invisible to JSON parsers and to bracket-searching text parsers. Switch: `compat.trailing_newline` (default on; off gives the archived byte layout). The success body `OK` never gets a newline; error bodies follow T8. | ARCH; LIB (official Arduino library, response reader); Tomoshibi decision for the default |
| T8 | Error bodies: `Content-Type: text/plain; charset=utf-8`, body is the bare English reason phrase: `Forbidden` (403), `Not Found` (404), `Payload Too Large` (413), `Too Many Requests` (429), `Insufficient Storage` (507). The body for 400 is `Invalid JSON format`. No JSON error envelope. While `compat.trailing_newline` is on (default), an error body ends with one LF, counted in Content-Length; with the switch off it has none. Reason: the official Arduino read and device-key lookup calls otherwise wait for their whole stream timeout (30 s by default) on a reply other than 200 (measured in the client lab). | ARCH for the 403 and 404 shape; LIB (official Arduino library, measured in the client lab) for the LF; Tomoshibi decision for 400, 413, 429 and 507 bodies |
| T9 | CORS: every `/api/v2` response, success or error, carries `Access-Control-Allow-Origin: *`. | ARCH |
| T10 | `OPTIONS` on any `/api/v2` path: 204 with `Access-Control-Allow-Origin: *`, `Access-Control-Allow-Methods: GET, POST, PUT, DELETE, OPTIONS`, `Access-Control-Allow-Headers: Content-Type`, `Access-Control-Max-Age: 86400`, no `Content-Length` and no body (RFC 9110). `Access-Control-Allow-Credentials` is never sent. | Tomoshibi decision |
| T11 | Every path is accepted with and without one trailing slash. Paths are case-sensitive. | LIB (both forms are sent); Tomoshibi decision that both are accepted |
| T12 | Query strings: unknown parameters are ignored. A raw unencoded `:` inside a value is accepted (the official Arduino library inserts device keys unencoded; ISO times carry colons). Percent-decoding applies to every value. `+` is read as a space only in `start`, `end` and `date`; in those three, a date-time followed by a space and a bare `hh:mm` is read as a positive UTC offset (an unencoded `+09:00`). Key parameters (`readKey`, `userKey`, `devKey`) are opaque: the raw, undecoded value is compared first, then the percent-decoded value; `+` is never turned into a space in them. | LIB for what is sent; Tomoshibi decision for the decoding rules |
| T12a | A raw unencoded space inside the request target (what a MicroPython HTTP module is inferred to send for `start=YYYY-MM-DD HH:MM:SS`) is handled on a best-effort basis by the built-in listener only: when the request line has more than three space-separated tokens, the first is the method, the last is the version if it looks like `HTTP/x.y`, and everything between is the target. Not guaranteed behind a reverse proxy. MicroPython users should pass `start`/`end` with a `T` separator or pre-encoded. | LIB (official Python module, request builder: values are concatenated unencoded); Tomoshibi decision, optional |
| T13 | These request headers may be absent: User-Agent, Accept, Connection, Content-Type. Header names are case-insensitive. A body on GET or DELETE (`Content-Length: 0` with `Content-Type: application/json`) is ignored. | LIB |
| T14 | Unknown path or unsupported method under `/api/v2`: 404 `Not Found` (text/plain). | Tomoshibi decision |
| T15 | Exactly `Content-Length` bytes of body are read however the client segments them, and the response never starts before the body is complete. The official Arduino client writes the header block, pauses 30 ms, then writes the body (bulk sends: several writes with 30 ms pauses, then a fixed 500 ms wait before reading the status line); modem clients are slower. Header and body read timeouts are at least 30 s (`http.read_timeout_s`, default 60); a reverse proxy in front must allow the same and must not drop slow bodies. A POST or PUT without Content-Length is treated as an empty body (400). `Transfer-Encoding: chunked` request bodies are accepted. A client that half-closes its side after sending the complete request still gets the answer: the request is processed to the end. Every response has a write deadline (`http.write_timeout_s`, default 60 s), so a client that does not read cannot hold a connection indefinitely. | LIB (official Arduino library, request writer); Tomoshibi decision for the timeouts |
| T16 | `Expect: 100-continue` (sent by generic HTTP tools, not by the device libraries): one interim `HTTP/1.1 100 Continue` line, then normal processing; ignored for HTTP/1.0 requests. | Tomoshibi decision |
| T17 | `X-Powered-By` is not sent; an `ETag` is optional. No client depends on either. | ARCH (both appeared in archived headers); Tomoshibi decision |
| T18 | Ingest answers in well under one second, because deep-sleep devices stay awake while they wait. | Tomoshibi decision (design target) |
| T19 | Parse budget: the bodies of `POST` and `PUT` requests on `/api/v2` are parsed and processed within a byte budget shared by the whole server, `ingest.parse_budget_bytes` (default 32 MiB, 33,554,432; 0 = no budget). A request reserves its body length once the body has arrived completely and gives it back once its answer is ready; a body that is still arriving holds nothing, so a slow sender keeps nobody waiting. While the budget is spent, further requests wait in arrival order. A request that still finds no room when the read timeout (`http.read_timeout_s`) has passed since its request head was read is closed without an answer, as a body that never arrived would be (T15): no status code is sent. A single body larger than the whole budget runs alone. Bodies over the size limit (I3) are answered 413 without taking part; `GET`, `DELETE` and `OPTIONS` requests do not take part. | Tomoshibi decision |

Implementation warning: common HTTP stacks break T3 and T4 by default (an `HTTP/1.0` status line for HTTP/1.0 requests,
chunked encoding when the length is unknown, a reverse proxy adding gzip), and reverse proxies have short default body
timeouts (T15). Conformance tests therefore run on the raw socket, also through the recommended reverse proxy.

Optional development listener (Tomoshibi decision): the official Arduino library has a development flag that targets a
fixed private address on port 4567, and the official Python and old Node modules have similar debug flags. An instance
may offer an extra plain-HTTP listener on a configurable port with the same contract as a migration convenience.

## 3. Identifiers and keys

| Item | Format | Source |
|---|---|---|
| Channel id `<ch>` | Decimal integer in the path. Clients print it with an integer format, so every id is below 2^31. A non-numeric `<ch>` gives 404. | LIB; DOC |
| Native id allocation | Ids that Tomoshibi allocates itself start at `ids.native_start` (default 1,000,000), count upward, are never reused, and skip ids taken by an import. Everything below is reserved for imported legacy ids, so a migrating user keeps the channel number compiled into firmware. A 7-digit id keeps every official request line inside the 180-byte request buffer of the official Arduino library. | Tomoshibi decision |
| `writeKey`, `readKey` | 16 lower-case hex characters. Client buffers are 18 bytes, so an imported key is at most 17 bytes. Compared case-sensitively as opaque strings. | LIB (official Arduino library, key buffers); DOC |
| `userKey` | Opaque per-user secret; its format is not documented. Tomoshibi generates 18 lower-case hex characters (the form used in the test fixtures of a published third-party Go client) and accepts imported keys of 8 to 48 characters from `[A-Za-z0-9_-]`. The official Arduino delete request is built in a 180-byte buffer, which bounds key length + id digits + host length to 69 on port 80; the importer warns when a key exceeds that. | Tomoshibi decision; LIB for the buffer size |
| `devKey` | A device-unique string of 1 to 20 bytes, typically a MAC address with raw colons. Not a secret by itself: it selects a channel in the device-key lookup. | DOC; LIB |
| Ids in JSON | `ch`, `user` and `bd` are JSON strings of digits; counts are JSON numbers. | ARCH |
| Timestamps in JSON | ISO-8601 UTC with exactly three fractional digits and `Z`: `YYYY-MM-DDTHH:mm:ss.sssZ`. | ARCH |

What each key grants:

| Key | Scope | Grants | Source |
|---|---|---|---|
| write key | channel | the three ingest endpoints and the annotate call | LIB; DOC |
| read key | channel | data reads and channel properties (public shape) | LIB; DOC |
| user key | user | delete-all-data, device-key lookup, channel list, channel properties (owner shape) | LIB; DOC |
| device key | channel | selects the channel in the device-key lookup | DOC |

The user key of a disabled account is not a credential for any call. (Tomoshibi decision.)

An administrator can create a channel with a chosen numeric id and import existing write, read, user and device keys.
An id that is already in use is rejected, never renumbered. Each key can be regenerated; regenerating means updating
the devices that carry it. The command-line tools that change data work only while the server is stopped: the running
server locks its data directory, and the tools say so. On a running instance the web setup and the admin import pages
are the way. (Tomoshibi decision.)

## 4. Endpoints

Paths below are relative to `/api/v2`.

### 4.1 Send one point: `POST /channels/<ch>/data`

Request (LIB; DOC): one flat JSON object with `writeKey` (required) and any of `d1`..`d8`, `lat`, `lng`, `created`,
`cmnt`, `time`. Authentication is the `writeKey` inside the body only; no client uses a header or query parameter.

Parsing rules:

| # | Rule | Source |
|---|---|---|
| I1 | Content-Type is not consulted: the body is parsed as JSON whatever the header says or if it is absent. If JSON parsing fails and the body looks like a URL-encoded form (contains `=` and does not start with `{` or `[`), it is parsed by the form rules of 4.3. | LIB (clients send several Content-Type variants); Tomoshibi decision for the leniency |
| I2 | Leading and trailing ASCII whitespace around the JSON (notably a trailing CRLF counted in Content-Length, as the official Arduino library sends) and a UTF-8 BOM are ignored. | LIB |
| I3 | Maximum body: `ingest.max_body_bytes`, default 2 MiB (2,097,152). Larger gives 413, nothing stored. The number of points is limited separately (I3a). | Tomoshibi decision (the original limit was about 100 KiB according to a published third-party client's test suite) |
| I3a | Maximum points per request: `ingest.max_points_per_request`, default 10,000, at least 3000. A body that carries more points gives 413 `Payload Too Large`, nothing stored. Every point counts: a single-point body is one, each object element of a bulk `data` array is one (elements that are not objects are skipped and not counted, 4.2), each element of a form body is one (4.3). The count is taken from the body alone, after the JSON syntax check and before the channel is looked up, so a request with too many points costs no database access and gets 413 whether or not the channel exists. The minimum of 3000 keeps a bulk send of 3000 points (4.2) always accepted. | Tomoshibi decision |
| I4 | A body that is not valid JSON (and not a form per I1), or valid JSON but not an object, gives 400. | Tomoshibi decision |
| I5 | Unknown channel id gives 404. | ARCH for reads; Tomoshibi decision for ingest |
| I6 | Missing, non-string or wrong `writeKey` gives 403. | ARCH for the read-key case; Tomoshibi decision for ingest |
| I7 | Evaluation order: body size (413), JSON syntax (400), number of points (413, I3a), an exact repeat of a recently refused write key while the failed-key throttle holds (403 without a lookup, section 5), channel existence (404), write key (403), free disk space when the disk guard is on (507, I16), minimum interval if enabled (403), daily cap if enabled (429 or 413), store (200). | Tomoshibi decision |
| I8 | `d1`..`d8`, `lat`, `lng`: a JSON number is taken as an IEEE-754 double. A JSON string is trimmed of ASCII whitespace and parsed as a decimal number (optional sign, fraction, exponent) and stored as a number. The official Arduino library sends every value as a JSON string. | LIB; DOC; Tomoshibi decision for trimming |
| I9 | A value that is `null`, an empty or blank string, a non-numeric string, a boolean, an array or an object, or that parses to NaN or Infinity, makes that one field absent; the rest of the point is stored and the status stays 200. | Tomoshibi decision (a published sample sends `null`) |
| I10 | Sparse fields: only the fields present are stored and later returned. Senders may post different field sets to one channel in separate requests; points are never merged. | DOC |
| I11 | Unknown members (for example `d9` or extra payload members) are ignored. Member names are case-sensitive. | Tomoshibi decision |
| I12 | A location is stored only when both `lat` and `lng` are numeric and within -90..90 and -180..180; otherwise the location is dropped and the point kept. It is stored and returned as `loc: [lng, lat]`, longitude first. | DOC and ARCH for the shape; Tomoshibi decision for validation |
| I13 | `cmnt`: a string (a number is converted to its ECMAScript text, as R3 prints numbers), truncated to 64 Unicode code points; an empty string means no comment. Stored verbatim. | DOC (limit 64); Tomoshibi decision for the unit |
| I14 | A point with no usable field (only `writeKey`, or only `created`) is stored as a row with only `created`. A comment-only point is legitimate. | Tomoshibi decision |
| I15 | Duplicate `created` values are allowed; points are never de-duplicated, merged or reordered. | Tomoshibi decision |
| I16 | Disk guard: while the free space of the data volume is below `storage.min_free_bytes` (default 256 MiB, 268,435,456 bytes; 0 = off; a startup setting, given in `tomoshibi.toml`, the environment or with `--min-free-bytes`), a request on the three ingest endpoints that passes the channel and write-key checks gets 507 `Insufficient Storage` and nothing is stored; neither the minimum-interval timer nor the daily counter moves. The body follows T8: the bare reason phrase, `text/plain; charset=utf-8`, followed by one LF while `compat.trailing_newline` is on. An unknown channel or a wrong key still gets 404 or 403. Annotate, reads, the channel calls and delete keep working. The free space is measured at most once a second; a volume whose free space cannot be measured never triggers the guard. | Tomoshibi decision |

Timestamp rules for `created` (they apply to this endpoint, to every bulk element, and to the annotate call). A
`created` string is trimmed of surrounding white space before it is parsed (Tomoshibi decision):

| # | Input | Meaning | Source |
|---|---|---|---|
| C1 | absent, `null`, empty string | server arrival time, one timestamp per request, millisecond precision | DOC |
| C2 | JSON number without `time` flag | milliseconds since 1970-01-01T00:00:00Z. Any magnitude is legal, including very small values (waveform samples use relative times that land in January 1970). | LIB; DOC |
| C3 | JSON number with sibling `"time":1` | seconds since the epoch. The flag is honoured as the number 1 or the string `"1"` and ignored when `created` is a non-numeric string. | LIB; DOC; Tomoshibi decision for the string form |
| C4 | string of digits (optionally signed or with a fraction) | the number it spells (C2/C3); needed because form bodies carry everything as strings | Tomoshibi decision |
| C5 | `YYYY-MM-DD HH:mm:ss[.fff]` (space, no zone) | wall-clock time in the instance time zone, unless the channel override C5a says otherwise | Tomoshibi decision (the documentation does not state the zone; a published sample is consistent with local time) |
| C5a | per-channel setting "zone of zone-less timestamps" | `auto` (default: C5 for the space form, C6 for the `T` form), `local` (both forms are instance time zone) or `utc` (both forms are UTC). Applies to `created` on ingest and annotate and to `start`/`end` on reads; never to `date=` or the days mode. Exists because at least one published sender builds space-separated strings from UTC clock fields. | Tomoshibi decision |
| C6 | `YYYY-MM-DDTHH:mm:ss[.fff]` (`T`, no zone) | UTC. The only client known to send this form converts to UTC first. Switch: `compat.zoneless_t` = `utc` (default) or `local`; C5a takes precedence. | LIB (one third-party client); Tomoshibi decision for the default |
| C7 | a date-time followed directly by `Z` or a numeric offset (`+09:00`, `+0900`, `-05`), with `T` or a space between date and time, any fractional precision | that instant | LIB (third-party clients send RFC 3339); Tomoshibi decision for the lenient variants |
| C8 | lenient variants: one-digit month, day, hour, minute or second; `/` as date separator; date only (00:00:00); 1 to 9 fractional digits; an offset or `Z` separated from the time by one space | as C7 when an offset is present; otherwise zone-less per C5/C5a (a date-only value counts as the space form) | Tomoshibi decision |
| C9 | anything else (unparseable string, boolean, object) | arrival time is used, the point is stored, status 200; a per-channel diagnostics counter records it | Tomoshibi decision |
| C10 | precision | milliseconds; finer input is truncated, not rounded | Tomoshibi decision |
| C11 | validation | none for age, future or ordering. Representable range: years 0001 to 9999; outside falls under C9. | DOC (past timestamps are accepted); Tomoshibi decision for the range |

Response on success: status exactly 200 (never 201, 202 or 204), `Content-Type: text/plain; charset=utf-8`, body `OK`
(2 bytes). Clients that check the result compare the status with 200 and do not parse the body. (LIB for 200; Tomoshibi
decision for the body.)

### 4.2 Send many points: `POST /channels/<ch>/dataarray`

- Body (LIB; DOC): `{"writeKey":"<key>","data":[ {point}, ... ]}` where each element follows the single-point member
  rules without `writeKey`. Whitespace is irrelevant.
- A one-element array is the normal path of the official Python module and of several other clients. Elements without
  `created` get the arrival time. (LIB)
- All `created` forms may be mixed; `time` applies per element. (DOC)
- Lenient shapes (Tomoshibi decision): `data` given as a single object is a one-element array; a body without `data`
  but with point members is a single point; conversely `/data` receiving a body with a `data` array is processed as
  bulk. An empty array stores nothing and returns 200. Elements that are not objects are skipped. A `data` member
  that is neither an array nor an object is ignored; a `/dataarray` body with neither `data` nor point members stores
  nothing and returns 200.
- Points are stored in array order; each counts individually toward the daily cap when one is set. (DOC)
- Size: at most `ingest.max_points_per_request` points (I3a; default 10,000, never below 3000) within the body limit
  I3. With the defaults, a request of 3000 maximal points (about 1.19 MB) passes. (Tomoshibi decision)
- Success: 200 `OK` as in 4.1.

### 4.3 Send many points, form-encoded: `POST /channels/<ch>/urldataarray`

- Used by the official JavaScript library 1.0.x (also from browsers) and a third-party Unity client. (LIB)
- Body: `application/x-www-form-urlencoded` with bracket nesting, for example
  `writeKey=<key>&data[0][d1]=1.1&data[0][d2]=2.2&data[1][created]=...`. Brackets may arrive percent-encoded or raw;
  `writeKey` may be first or last. (LIB)
- The Content-Type header may be form-urlencoded, `text/plain` or absent depending on the client's HTTP library: the
  body is parsed as a form regardless. A body starting with `{` is parsed as JSON bulk (4.2). (LIB; Tomoshibi decision)
- Indices (Tomoshibi decision): sorted numerically; gaps allowed; an empty index (`data[][d1]=`) appends; a form with
  top-level `d1`.. members and no nesting is one point. Each element counts as one point toward I3a.
- All values are strings and go through I8/I9 and C4-C9, so `created=1700000000000` is epoch milliseconds.
  (Tomoshibi decision)
- Limits, counting and responses are identical to `/dataarray`. It is a CORS "simple" request, so no preflight occurs.

### 4.4 Read data: `GET /channels/<ch>/data`

Authorisation (Tomoshibi decision unless marked). Access is granted if any presented credential is valid; an invalid
extra credential never turns a valid one into 403. The request is allowed when at least one of these holds:

1. `readKey` equals the channel's read key. (LIB; DOC; ARCH)
2. `userKey` equals the owner's or an administrator's user key (of an account that is not disabled).
3. The channel is readable without a key: its `public` flag is true, or the option
   `compat.public_board_implies_public_channel` (default off) is on and the channel is shown on a public dashboard.
   A missing `readKey` and an empty `readKey=` (what the official Arduino library sends when none is configured) are
   equivalent. (DOC: the key may be omitted for public channels; LIB)
4. `readKey` equals a view token: a 16-hex value that Tomoshibi issues to viewers of a public dashboard in place of
   the real read key, valid only while that dashboard is public and only for that channel. When public dashboards are
   switched off on the instance (`public.boards` = false), view tokens are not accepted either.

Otherwise 403 `Forbidden`. An unknown channel gives 404 `Not Found` and is checked first. (ARCH)

Selection modes. When several parameters are present, precedence is the order of this table (LIB: all clients build
requests with this precedence). A `date`, `start` or `end` value that cannot be parsed counts as absent (Tomoshibi
decision).

| Mode | Parameters | Semantics | Source |
|---|---|---|---|
| day | `date=YYYY-MM-DD` (zero padding optional) | all points with `created` in [00:00, 24:00) of that calendar day in the instance time zone. `n` and `skip` are ignored. | LIB; DOC |
| range | `start=<t>&end=<t>` | points with start <= created <= end, both inclusive; `n` and `skip` are ignored. Each bound accepts the `created` string forms C5-C8 with the same zone rules, ISO with zone, and digit strings (epoch ms). Clients send `YYYY-MM-DD HH:MM:SS`, ISO local with `T`, RFC 3339, and full ISO with milliseconds and `Z`. | LIB for the forms; Tomoshibi decision for inclusivity |
| days | `start=<date only>[&n=<days>]` without `end` | points in [start 00:00 instance time zone, start + n days); `n` clamped to 1..366; without `n`, one day. Triggered only when `start` has no time part. | Tomoshibi decision |
| open range | `start` with a time and no `end`, or `end` without `start` | missing `end` is now; missing `start` is the beginning of data. `n` then limits to the newest n of that range. | Tomoshibi decision |
| latest | `n=<N>[&skip=<S>]` | skip the S newest points, then return the next N newest. S defaults to 0; negative S is 0. | LIB; DOC |
| none | no selector | as `n` = row cap; `skip` applies | Tomoshibi decision |

Row cap: `n` greater than `read.max_rows` (default 3000) is reduced to it; `n=-1`, `n=0` and a non-numeric `n` are
treated as the cap. The day, range and days modes are not limited by `read.max_rows` but by a safety limit
`read.max_rows_range` (default 100,000, keeping the newest rows). (Tomoshibi decision; a published third-party client's
tests report the same cap of 3000 for `n`.)

Response: 200 with a JSON array (T6, T7).

| # | Rule | Source |
|---|---|---|
| R1 | Order: newest first (descending `created`) in every mode. Points with identical `created`: later-inserted first. | ARCH; Tomoshibi decision for ties |
| R2 | Each element is an object with only the members that exist for that point, in this order: `d1`..`d8` ascending, `loc`, `cmnt`, `hide`, `created` (always last). The documented Arduino usage parses with a fixed text pattern beginning `[{"d1":`, so d-fields first in numeric order is part of the contract. | ARCH and LIB (official Arduino usage) for d-fields first and `created` last; Tomoshibi decision for the `cmnt` and `hide` positions |
| R3 | `d1`..`d8` are JSON numbers, never strings, printed as the shortest round-trip decimal of the double as ECMAScript prints it: integers without fraction, exponent form only below 1e-6 or from 1e21; -0 prints `0`. | ARCH (numbers); Tomoshibi decision for the exact formatting rule |
| R4 | `loc` is `[lng,lat]` numbers; there are never separate `lat`/`lng` members on read. | ARCH; DOC |
| R5 | `cmnt` is a string, present only when non-empty, raw UTF-8 with standard JSON escaping. | DOC |
| R6 | `hide` is a boolean, present once it has been set by an annotate call (true or false); absent on points never touched. | Tomoshibi decision |
| R7 | `created` is a UTC ISO string with milliseconds and `Z`. Rows carry no `_id`. | ARCH |
| R8 | Hidden points are returned; clients filter them. | DOC |
| R9 | No match gives `[]` with status 200. | Tomoshibi decision |

Example (synthetic):

```
[{"d1":23.4,"d2":51,"created":"2026-11-30T03:00:05.120Z"},{"d1":23.5,"d2":50.8,"loc":[139.7,35.6],"cmnt":"door open","created":"2026-11-30T02:59:05.101Z"}]
```

Library note (LIB): the official Python module and the 2017 Node library reverse this array before returning it to the
caller; the JavaScript library 1.0.x and the Arduino library hand over the raw newest-first array. The wire order is
newest-first and is not configurable.

There is no read rate limit by default (Tomoshibi decision; whether the original limited reads is not established).

### 4.5 Channel properties: `GET /channels/<ch>`

Called with `readKey=` and/or `userKey=`; also accepted with a trailing slash. (LIB; DOC)

- Authorisation as in 4.4. No key on a private channel or a wrong key gives 403; unknown channel gives 404. (ARCH)
- 200 with one channel object. With a read key, view token or no key: the **public shape**, which never contains the
  channel keys or other owner-only members. With a valid owner or administrator `userKey` (also when a `readKey` is
  sent along): the **owner shape**. A valid `readKey` together with a foreign or unknown `userKey` succeeds with the
  public shape. (ARCH for the two shapes; Tomoshibi decision for the combination rule)
- Documented client usage indexes `d1`..`d8` and reads their `name` directly, so all eight objects are always present,
  also for a channel that was never configured. (LIB; Tomoshibi decision)

Channel object members (ARCH for names and types unless marked):

| Member | Type | Notes | Public shape |
|---|---|---|---|
| `ch` | id string | | yes |
| `readKey`, `writeKey` | 16-hex strings | | no |
| `user` | id string | owner | yes |
| `created`, `modified` | timestamp | | yes |
| `lastpost` | timestamp | arrival time of the last accepted ingest; `1970-01-01T00:00:00.000Z` when nothing was ever posted | yes |
| `charts` | number | count of charts that use the channel | yes |
| `dataperday` | number | points accepted since 00:00 of the current day in the instance time zone; maintained even when no daily cap is set; not reset by delete | yes |
| `d_ch` | boolean | Tomoshibi always emits `true`, for shape compatibility only (Tomoshibi decision) | yes |
| `chName`, `chDesc` | strings | default `""`; always emitted (Tomoshibi decision) | yes |
| `d1`..`d8` | objects `{name, color}` | `name` default `""`; `color` is a string of digits (colour index); Tomoshibi emits the field number by default; always emitted (Tomoshibi decision) | yes |
| `public` | boolean | default false; in Tomoshibi it controls key-less reads (Tomoshibi decision for the role) | yes |
| `showlocation` | boolean | legacy flag; default false; always emitted | yes |
| `loc` | `[lng, lat]` numbers | channel location; Tomoshibi emits `[0,0]` when unset (Tomoshibi decision) | yes |
| `photoid`, `phototitle` | strings | image link and legacy caption; `phototitle` default `""`; both always emitted | yes |
| `bd` | id string | the channel's default dashboard; set at creation and import (Tomoshibi decision) | yes |
| `alive` | object | receive-monitor settings; owner shape only (Tomoshibi decision) | no |
| `createdZone` | string | `"auto"`, `"local"` or `"utc"` (rule C5a); a Tomoshibi addition | no |
| `lastdata` | object | copy of the newest-arrived point: its d-fields, optional `loc`/`cmnt`, `created`, and `_id` (24 hex characters; Tomoshibi emits a synthetic stable value). Absent when the channel has no data. | yes |

Members and their order (ARCH for the public member set and order; Tomoshibi decision for the owner-only members;
constrained by the parser rules in 4.7):

- Public shape, exactly these members: `ch`, `user`, `created`, `modified`, `lastpost`, `charts`, `dataperday`,
  `chName`, `chDesc`, `d1`..`d8`, `public`, `showlocation`, `loc`, `photoid`, `phototitle`, `bd`, `d_ch`, `lastdata`
  (`lastdata` only when the channel has data).
- Owner shape: `ch`, `readKey`, `writeKey`, then the public members in the same order up to `d_ch`, then the
  owner-only members `thresh`, `prop`, `devkeys`, `alive` (when set), `dmons` (when set), `createdZone`, and
  `lastdata` last.

Clients must ignore members they do not know.

### 4.6 Channel list: `GET /channels/?userKey=<k>`

- 200 with a JSON array of the user's channels in owner shape, ordered by channel id ascending. (LIB for the request;
  Tomoshibi decision for the shape and order)
- Missing `userKey` gives 403 `Forbidden` (ARCH); an unknown `userKey` gives 403 (Tomoshibi decision).

### 4.7 Device-key lookup: `GET /channels/?userKey=<k>&devKey=<d>[&level=1]`

One firmware image can serve many devices: the device presents the user key and its own device key and receives its
channel id and write key. (LIB; DOC)

- Finds the channel of that user to which the device key `<d>` is registered. Matching order (Tomoshibi decision): the
  raw, undecoded query value; then the percent-decoded value; then a case-insensitive comparison of either. `+` is never
  read as a space: the official Arduino library inserts the key into the request line unencoded. Device keys are
  unique per user; this is enforced when they are saved. (Tomoshibi decision)
- Without `level`, or with any `level` other than 1: 200 with a single channel object (not an array) in owner shape.
  (LIB: a third-party client; Tomoshibi decision for other levels)
- With `level=1` (official Arduino library 1.0.5 and later): 200 with an object of exactly two members, emitted as
  `{"writeKey":"<key>","ch":"<id>"}`. (LIB; Tomoshibi decision for the order)
- Parser constraints that both forms satisfy (LIB: official Arduino library, device-key lookup parser): one line; no
  space after colons; `ch` is a JSON string; the text `"writeKey":"<key>"` is immediately followed by `,` (so `writeKey`
  is never the last member); the owner shape begins `{"ch":"<id>","readKey":"..","writeKey":"..","user":"..",`.
- No channel has that device key, or `devKey` is empty: 404 `Not Found`. Wrong or missing `userKey`: 403. The
  documented sketch halts on any status other than 200. (Tomoshibi decision for the codes; DOC)

### 4.8 Annotate a point (comment / hide): `PUT /channels/<ch>/data`

- Body (LIB; DOC): `{"writeKey":"<key>","created":<t>,"cmnt":"text"}` or
  `{"writeKey":"<key>","created":<t>,"hide":true}` (or `false`). The leniency rules I1/I2 apply, so form-encoded
  bodies are accepted too.
- `created` is normally the exact string returned by the read call; it is parsed by the C-rules and compared at
  millisecond precision. (LIB; Tomoshibi decision for the precision)
- Exactly the point with that timestamp is updated. No matching point, or a `created` that is absent or cannot be
  parsed: 200, nothing changes. Several points share the timestamp: exactly one is updated, the earliest inserted.
  (LIB: a third-party client's tests; Tomoshibi decision)
- `cmnt` is truncated to 64 code points; `""` removes the comment (DOC). `hide` is a JSON boolean; the strings
  `"true"`/`"false"` and `"1"`/`"0"` and the numbers 1/0 are accepted; if both members are present, both are applied
  (Tomoshibi decision).
- Not subject to the interval limit or the daily cap. (Tomoshibi decision)
- Errors as for ingest: 400 invalid JSON, 404 unknown channel, 403 wrong or missing write key. Success: 200 `OK`.
  (Tomoshibi decision)

### 4.9 Delete all data: `DELETE /channels/<ch>/data?userKey=<k>`

- Deletes all points of the channel. The channel, its keys and its settings stay. Irreversible; there is no partial
  delete. (LIB; DOC)
- Does not reset the daily counter (DOC). Clears `lastdata` and leaves `lastpost` unchanged (Tomoshibi decision).
- The official Arduino library sends `Content-Length: 0` and `Content-Type: application/json`; both are ignored. (LIB)
- Published waveform samples call it before every burst and follow it immediately with a bulk send, so it is fast and
  never starts the interval timer. (DOC; Tomoshibi decision)
- 200 `OK` on success, also when the channel was already empty; 403 for a missing or wrong user key or the key of
  another non-administrator user; 404 for an unknown channel. (Tomoshibi decision)

### 4.10 Status codes

| Code | Body | When | Source |
|---|---|---|---|
| 200 | `OK` (text) or JSON | every successful call; annotate with no matching point | LIB (clients require exactly 200) |
| 400 | `Invalid JSON format` | unparseable body on POST or PUT | Tomoshibi decision |
| 403 | `Forbidden` | wrong or missing write, read or user key; an exact repeat of a recently refused key while the failed-key throttle holds (section 5); a send inside the minimum interval when that limit is enabled | ARCH for the read-key and user-key cases; Tomoshibi decision for the rest |
| 404 | `Not Found` | unknown channel; unregistered device key; unknown path | ARCH for unknown channel on reads; Tomoshibi decision for the rest |
| 413 | `Payload Too Large` | body over the size limit; more points than `ingest.max_points_per_request` (I3a); daily cap when the compatibility switch selects it | DOC (413 named for the daily cap); Tomoshibi decision |
| 429 | `Too Many Requests` | daily cap exceeded, when a cap is set | Tomoshibi decision |
| 507 | `Insufficient Storage` | ingest with a valid write key while the data volume has less free space than `storage.min_free_bytes` (I16) | Tomoshibi decision |

Error bodies end with one LF while `compat.trailing_newline` is on (T8); `OK` never does. A request that finds the parse
budget spent for the whole read timeout gets no status at all: the connection is closed (T19).

What clients expect (LIB): the official Arduino read and device-key lookup calls and several third-party clients
require exactly 200. The official Arduino send call reports success whatever the status and stores the code for the
caller. Both official libraries (Arduino and Python) return a locally generated 403 when a send is attempted less than
4999 ms after the previous one, so user code already treats 403 as "too fast".

## 5. Limits and Tomoshibi defaults

| Limit | Original value | Source | Tomoshibi default (Tomoshibi decision) | Switch |
|---|---|---|---|---|
| Data fields per point | 8 (`d1`..`d8`) plus location and comment | DOC (limits page) | same; part of the wire format | none (fixed) |
| Minimum send interval per channel | 5 s, joint for single and bulk sends; the libraries self-limit at 4999 ms | DOC (limits page); LIB | off: everything is accepted | `ingest.min_interval_ms` (0 = off; suggested 4000 when used); per-channel override |
| Daily points per channel | 3000, bulk elements counted individually, delete does not reset; over the cap: 413 | DOC (limits page) | unlimited; when set: store up to the cap, then 429 | `ingest.daily_cap` (0 = unlimited); `compat.daily_cap_status` (429 or 413); per-channel override |
| Request body size | about 100 KiB | LIB (third-party client's test suite; inferred) | 2 MiB, then 413 | `ingest.max_body_bytes` |
| Points per request | not established (only the body size bounded it) | - | 10,000 (at least 3000), then 413 | `ingest.max_points_per_request` |
| Request bodies parsed at a time, server-wide | not established | - | 32 MiB; further requests wait up to the read timeout, then are closed without an answer | `ingest.parse_budget_bytes` (0 = no budget) |
| Free disk space for ingest | not established | - | 256 MiB; below it ingest gets 507 | `storage.min_free_bytes` (0 = off) |
| Wrong-key requests per client address and channel | not established | - | 60 per minute; beyond it, exact repeats of a recently refused key get 403 without a lookup | `ingest.failed_key_throttle` (0 = off) |
| Rows per `n` read | 3000 | LIB (third-party client's tests); ARCH (length of responses) | 3000 | `read.max_rows` |
| Rows per day/range read | not established | - | 100,000 safety limit, newest rows kept | `read.max_rows_range` |
| Comment length | 64 characters | DOC (limits page) | 64 Unicode code points | none (fixed) |
| Device key length | up to 20 characters | DOC | 1 to 20 bytes | none (fixed) |
| Read rate | not established | - | none | none |
| Zone of zone-less timestamps | not documented | - | space form: instance time zone; `T` form: UTC | `TZ`, `compat.zoneless_t`, per-channel zone setting |
| Trailing LF after JSON and error bodies | none | ARCH | one LF | `compat.trailing_newline` |
| Native id range | - | - | from 1,000,000 | `ids.native_start` |
| Request read timeout | - | - | 60 s (minimum 30 s) | `http.read_timeout_s` |
| Response write timeout | - | - | 60 s | `http.write_timeout_s` |

How the limits behave when enabled (Tomoshibi decision unless marked):

- **Minimum interval.** Applies jointly to the three ingest endpoints, not to PUT, GET or DELETE. It is measured
  between arrival times of *accepted* ingest requests of the same channel. A request inside the window gets 403
  `Forbidden`, stores nothing and does not restart the timer; this holds for a request that carries no point too.
  Requests that fail with 400, 403 (key) or 404 never touch the timer. Enabling it loses data for senders that post one field per request, for several devices sharing a
  channel, for event-driven senders and for retries.
- **Daily cap.** The counter is the number of points accepted since 00:00 in the instance time zone, keyed by the day
  of the API call, not by `created`. Each bulk element counts 1. Deleting data does not decrement it (DOC). When a
  request would exceed the cap, points are stored in order up to the cap and the rest are dropped (DOC: partial storage
  is documented); the response is 429 (or 413 with the switch). A request arriving at the cap stores nothing and gets
  the same status. The counter is exposed as `dataperday`.
- **Body size.** 413 `Payload Too Large`, nothing stored.
- **Points per request.** A request with more points than `ingest.max_points_per_request` gets 413 `Payload Too Large`
  and stores nothing; unlike the daily cap there is no partial storage. The points are counted before the channel is
  looked up (I3a, I7).
- **Parse budget.** `ingest.parse_budget_bytes` bounds the bytes of `/api/v2` bodies parsed and processed at one time
  across the whole server, not per client (T19). With the defaults (2 MiB bodies, 32 MiB budget) at least 16 bodies of
  the largest size are processed at a time. A request waits for room in arrival order, at most until the read timeout
  has passed since its request head was read; then its connection is closed without an answer.
- **Disk guard.** Checked after the channel and the write key (I7, I16): while the data volume has less free space
  than `storage.min_free_bytes`, ingest gets 507 `Insufficient Storage` (T8 body, one LF by default), nothing is
  stored, and the minimum-interval timer and the daily counter stay as they are. Reads, annotate, delete and the
  channel calls keep working. While the space is low the server logs a warning at most once a minute.
- **Failed-key throttle.** Requests rejected for a missing or wrong key are counted per client address and channel in
  a token bucket that holds `ingest.failed_key_throttle` tokens and refills at that many per minute (default 60). The
  write key counts on ingest and annotate, the read credentials (`readKey`, `userKey`) on reads and channel
  properties, the user key on delete; the channel list and the device-key lookup name no channel and count per client
  address alone. Once a bucket is empty, a request that repeats exactly one of the last four distinct wrong
  credentials of that address and channel (remembered until a minute passes without a new failure there) is answered
  the ordinary 403 `Forbidden` without a database lookup. Every other request is checked as usual: a valid key is
  never refused, and neither other devices with their own keys behind the same address (a company NAT) nor other
  channels are affected. The client address is the peer address, or the address from `X-Forwarded-For` when the peer
  is a trusted proxy (`http.trusted_proxies`). 0 turns the throttle off. Either way, a client address whose wrong
  keys for one channel (or for the channel list and lookup) reach the per-minute rate (the throttle's, or 60 while it
  is off) is logged as a warning, at most once a minute.
- **Rejection counters.** Rejected requests are counted per channel by reason (wrong key, too fast, daily cap, too
  large, invalid JSON) for diagnostics. The counts are kept in memory and written to the database periodically and at
  shutdown, never once per rejected request.

Profile `compat-strict` (Tomoshibi decision): `ingest.min_interval_ms=5000`, `ingest.daily_cap=3000`,
`ingest.max_body_bytes=102400`, `read.max_rows=3000`, `compat.trailing_newline=off`. It reproduces the original limits
for testing; under it the byte limit also bounds the number of bulk elements.

## 6. Contested behaviours and the chosen decision

Each row is a point where the sources are silent or disagree. "Open" means the choice will be revisited if new evidence
appears.

| # | Question | What the sources show | Tomoshibi decision | Switch |
|---|---|---|---|---|
| B-01 | Zone of zone-less `created` with a space separator | DOC does not state it; a published sample writes a zone-less end-of-day stamp and expects it on the local day; at least one published sender fills the form with UTC clock fields | instance time zone (default `Asia/Tokyo`) | `TZ`; per-channel zone setting |
| B-02 | Zone of zone-less strings with a `T` separator (open) | the only client known to send the form converts to UTC first | UTC, on ingest, annotate and `start`/`end` | `compat.zoneless_t`; per-channel zone setting |
| B-03 | Member order of the `level=1` lookup reply | the official Arduino parser needs a quote-comma after the key and copies into the caller's buffer, so a key in last position would be returned corrupted, while an id in last position parses correctly | `writeKey` first, `ch` second | none (fixed) |
| B-04 | CORS and preflight | ARCH: the allow-origin header is on every response; preflight handling not established | always send the header; answer OPTIONS permissively, without credentials | none (fixed) |
| B-05 | Error statuses and bodies (open) | DOC gives none; ARCH shows text/plain 403 and 404 for reads | codes and bodies of 4.10 with the evaluation order I7 | none (fixed) |
| B-06 | Success body of POST, PUT and DELETE (open) | undocumented; every client ignores it | 200 with body `OK`, text/plain | none (fixed) |
| B-07 | Sends inside the 5-second window (open) | DOC says such sends are not accepted but names no status; both official libraries generate a local 403; no client depends on receiving a rejection | accept everything by default; when enabled: 403, nothing stored, timer runs from the last accepted request | `ingest.min_interval_ms` |
| B-08 | Daily-cap status and default | DOC names 413 and partial storage up to the cap; no client depends on being rejected | no cap by default; when set: partial store and 429 | `ingest.daily_cap`, `compat.daily_cap_status` |
| B-09 | Body-size limit | a third-party test suite brackets about 100 KiB; published samples stay far below | 2 MiB, 413 beyond; in addition at most 10,000 points per request, 413 beyond | `ingest.max_body_bytes`, `ingest.max_points_per_request` |
| B-10 | Key-less reads (open) | DOC: the read key may be omitted for public channels; the official Arduino library sends an empty `readKey=` when none is configured | key-less or empty-key reads succeed only when the channel's `public` flag is true; default false | channel `public` flag; `compat.public_board_implies_public_channel` |
| B-11 | Read limits and edge cases (open) | a cap of 3000 on `n`; behaviour for no selector, `n<=0`, one-sided ranges and end inclusivity not established | cap `n` at 3000; no selector or `n<=0` = the cap; ranges inclusive at both ends; one-sided ranges completed with now / beginning; day and range modes bounded by a large safety limit | `read.max_rows`, `read.max_rows_range` |
| B-12 | Unusual `created` values | third-party clients send culture-formatted dates and stringified zone-aware datetimes; form bodies carry numbers as strings | lenient parser (C4, C7, C8); if still unparseable, store with arrival time and count it | none (fixed) |
| B-13 | Non-numeric, null and empty values (open) | a published sample sends `null`; handling of other values not established | coerce what is numeric, drop the individual field otherwise, keep the point, answer 200 | none (fixed) |
| B-14 | Unit of the comment limit | DOC: 64 characters; the official Arduino buffer is 64 bytes; a third-party client's tests saw 64 bytes | 64 Unicode code points (never splits a character) | none (fixed) |
| B-15 | `hide` after un-hiding | DOC: present only if set; whether `false` is emitted is not established | tri-state; the member is emitted once it has ever been set | none (fixed) |
| B-16 | Meaning of `dataperday` | ARCH: a number in the channel object | today's accepted points, reset at 00:00 instance time zone | `TZ` |
| B-17 | Trailing newline (open: stall to be measured on real hardware) | ARCH: bodies end without one; the official Arduino reader waits for an LF or its timeout; the client lab measured the full wait on replies other than 200 | one LF appended by default to JSON success bodies and to error bodies; `OK` stays without | `compat.trailing_newline` |
| B-18 | Cross-shape and Content-Type leniency | not established; the JavaScript library's Content-Type depends on its HTTP library version | accept an object on `/dataarray`, an array wrapper on `/data`, un-nested forms, any Content-Type | none (fixed) |
| B-19 | User-key format (open) | undocumented; a third-party Go client's fixtures use 18 lower-case hex characters | generate 18 lower-case hex; lenient import rule of section 3 | none (fixed) |
| B-20 | Read order | library documentation says ascending; ARCH is descending, and the libraries that document ascending reverse the array themselves | the wire is newest-first | none (fixed) |
| B-21 | Protocol version of the status line | some clients send HTTP/1.0; the official Arduino parser needs `HTTP/1.1` | always `HTTP/1.1` | none (fixed) |
| B-22 | Hosts and schemes | LIB: both the host name and the literal address were used; HTTPS was used by several clients | T1 and T2; migration guidance in section 7 | none (fixed) |
| B-23 | Channel object of a never-configured channel | ARCH objects carry the name members and all eight field objects; a third-party fixture of a fresh channel is sparse; documented Python usage indexes the field objects directly | always emit `chName`, `chDesc`, all eight field objects, `public` false, `showlocation` false, `loc` `[0,0]`, `photoid`, `phototitle` `""` and `bd` | none (fixed) |
| B-24 | Id ranges | legacy ids are short decimal numbers compiled into firmware | native ids start at 1,000,000; the range below is reserved for imports | `ids.native_start` |
| B-25 | Raw space and `+` in request targets (open) | the official Python module concatenates values unencoded; the official Arduino library sends device keys unencoded | raw `:` required; raw space best effort on the built-in listener only; keys compared raw first and never `+`-decoded | none (fixed) |

## 7. Client inventory and how to redirect each group

### 7.1 What clients put on the wire (LIB)

| Client | Scheme and host | Send | Read and other calls | Notes |
|---|---|---|---|---|
| Official Arduino library for ESP8266/ESP32, 2020 and later | http, original host name, port 80, raw socket, HTTP/1.1; headers Host, Content-Length, Content-Type only | single send with all values as JSON strings, `writeKey` first, body ending in a counted CRLF; bulk send with caller-built JSON | latest-n read; delete; device-key lookup (with `level=1` in the newest version) | needs T3, T4, T6; send ignores the status; local 403 throttle in newer versions; host buffer of 17 characters |
| The same library before 2020, and copies bundled in projects | http, literal address, port 80 | as above | none | cannot be redirected by DNS |
| Official Python / MicroPython module | http and original host name by default; https only as an option on desktop Python | always the bulk endpoint (a single point is wrapped), native numbers | reads (date, then start+end, then n+skip; result reversed), channel properties by read key, annotate | base URL is a run-time attribute; local 403 throttle in newer versions |
| Official Node library, 2017 line | http, literal address | bulk JSON | reads, reversed | |
| Official JavaScript/Node library 1.0.x, also in browsers | https, original host name | form-encoded bulk | reads, not reversed | host is an instance property; needs CORS |
| Official Node-RED node | http, literal address | single send: payload plus `writeKey` | none | status ignored |
| Block-programming wrapper around the MicroPython module | http, original host name | bulk | none | status ignored |
| Third-party Go client | https by default; scheme and host configurable | single, bulk, annotate; RFC 3339 `created`; no User-Agent | properties (trailing slash), reads (n/skip, start/end), channel list, device-key lookup, delete | requires exactly 200 |
| Third-party Java client | http, literal address | bulk | date / start+end (ISO local with `T`) / n | requires 200 |
| Third-party Unity client | https, original host name | form-encoded bulk, culture-formatted dates | date / start+end | requires 200 |
| Third-party HTTPS client for ESP32 | https, original host name | single (string values), bulk | n read, delete, device-key lookup with `level=1` | uses a JSON parser |
| Ports for cellular modems, Ethernet and other boards | http, host name or literal address | as the Arduino library; AT-command variants post a minimal object with string values | n read, taking the text between the last `[` and `]` | use the carrier's DNS |
| Webhook-style senders (network callbacks, sensor-cloud forwarding rules, no-code gateways, spreadsheet scripts, shell scripts, BASIC programs) | http or https | single send, numbers or strings, in one case one field per request | polling of the latest point by monitoring and automation tools | HTTP/1.0 and unusual header casing occur |

Tomoshibi ships its own client helpers and does not copy unlicensed library code (Tomoshibi decision).

### 7.2 Redirect feasibility

| Group | Clients | How to point them at a self-hosted instance |
|---|---|---|
| A: http + host name | official Arduino library since 2020, Python/MicroPython, block-programming wrapper, most hand-written microcontroller code | **DNS**: a local DNS override (router, DNS filter, hosts file) of the original host name to the instance, which must listen on port 80. No reflash. Not possible for cellular devices, which use the carrier's DNS. |
| B: http + literal address | old Arduino library versions and copies, 2017 Node library, Node-RED node, third-party Java client, some board SDK defaults | **IP-level redirection**: a static route or destination NAT for the literal address and port 80 on the site router, pointing at the instance; or a one-line source edit. |
| C: https + host name | JavaScript library 1.0.x, Unity client, Go client by default, Python with the https option, HTTPS ESP32 client | **Host change**: no transparent redirect is possible, because a certificate for the original name cannot be obtained. Change the base URL where the client allows it (configuration, attribute or property) or edit and rebuild. |
| D: cloud-originated senders | network callbacks, sensor-cloud forwarding rules, spreadsheet scripts, no-code gateways, hosted monitoring and automation tools | **Host change in the vendor console**, and the instance must be reachable from the internet (public host, port-forward or outbound tunnel) with a valid certificate when the sender uses HTTPS. They originate outside the operator's network, so neither a LAN DNS override nor router NAT reaches them. A LAN-only instance cannot receive them. |
| Source-level options | Arduino: edit the host and port definitions (host at most 17 characters) or run the instance at the library's fixed development address and port; Python: assign the base URL attribute; JavaScript: assign the host property | |

No published library pins a certificate or checks the server identity beyond the above.

### 7.3 Security notes for redirection (Tomoshibi decision)

- Answering for the original host name through local DNS, or routing the literal address, is legitimate only inside
  the operator's own network. It cannot and must not be done for HTTPS without owning the name.
- Unmodified devices send the write key in clear text over HTTP. Keep the device network trusted (LAN or VPN), never
  set HSTS on a host name that devices reach over HTTP, and regenerate keys if they leak.
- The device-facing calls keep accepting the user key in the query string and keep working over plain HTTP, because
  deployed firmware cannot change. Access logs redact key values in query strings.
- `Access-Control-Allow-Origin: *` is safe here because device-facing authentication uses keys in the URL or body, not
  cookies; credentials are never allowed cross-origin.
- Key comparison is constant-time. Failed-key requests are throttled per client address and channel by default
  (`ingest.failed_key_throttle`, section 5): exact repeats of a recently refused key are answered 403 without a
  lookup, and a valid key is never refused.

## 8. Conformance checklist (summary)

An implementation or deployment is conformant when these automated tests pass (Tomoshibi decision). All fixtures use
synthetic ids and keys.

1. Raw-socket replay of the official Arduino single send (headers exactly Host, Content-Length, Content-Type; string
   values; CRLF-terminated body): the response starts `HTTP/1.1 200 `, has Content-Length and no Transfer-Encoding.
2. The same with the literal address as Host, with `host:80`, and with no Host under HTTP/1.0.
3. The Arduino read algorithm (skip headers to the blank line, take one line up to LF) yields the whole JSON for n = 1
   and n = 3000, without waiting for end-of-stream or a timeout; the fixed-pattern parse beginning `[{"d1":` succeeds.
   With `compat.trailing_newline=off` the body has no LF and Content-Length is one less.
4. The Arduino device-key lookup substring algorithm with a 20-byte key buffer returns the exact id and key for both
   the `level=1` and the full reply; device keys with raw colons, and with a literal `+` and `%` sent unencoded, are found.
5. Value coercion: numeric strings, strings with leading space, numbers, `null`, empty and non-numeric strings;
   read-back as numbers; sparse fields; d-field order.
6. `created`: absent; millisecond number; seconds with `time:1`; small integers; zone-less space form = instance zone;
   zone-less `T` form = UTC (and instance zone with `compat.zoneless_t=local`); channel override in both directions;
   RFC 3339 with offset; space-separated date-time with attached offset and six fractional digits; digit string in a
   form body; millisecond truncation; duplicates kept. The same zone cases for `start`/`end`.
7. Bulk with 1, 600 and 3000 elements, including 3000 maximal elements under the default body limit; one byte over the
   limit gives 413; the form endpoint with encoded and raw brackets and each Content-Type variant.
8. Read modes and precedence; newest-first; `date` on instance-zone day boundaries; `skip`; row cap for `n=6000`; `[]`
   when empty; unpadded date; unknown parameters ignored; no selector and no key on a public channel gives 200 and an array.
9. Errors: 400, 403, 404, 413, 429 and 507 bodies and Content-Types. Default configuration: two posts 100 ms apart are
   both stored. With `ingest.min_interval_ms` set: the second gets 403 and does not restart the timer. Partial store at
   the daily cap when a cap is set.
10. Annotate: match, no match (200), duplicate timestamps (one updated), empty comment removes.
11. Delete by user key; daily counter not reset.
12. CORS header on success and error; OPTIONS.
13. Channel object shapes: public versus owner; never-posted `lastpost`; ids as strings; `bd` present on a new channel.
    Credential combinations: valid `readKey` + unknown `userKey` gives 200 public shape; valid owner `userKey` + wrong
    `readKey` gives 200 owner shape; both wrong gives 403.
14. The same suite through the recommended reverse proxy and over HTTPS (except item 18).
15. Slow sender: header block, 30 ms pause, body in small pieces with 30 ms pauses, and a variant with a 10 s pause
    inside the body; the response does not start before the last body byte; also through the reverse proxy.
    `Expect: 100-continue` gets one interim response.
16. `dataperday` counts accepted points and resets at instance-zone midnight, not UTC midnight; unaffected by delete.
17. Id allocation: the first native channel id is at or above `ids.native_start`; importing a legacy id below it
    succeeds unchanged while native objects exist; importing an id in use is rejected and nothing is renumbered.
18. Optional, direct listener only: a request target with a raw space in `start=` is parsed per T12a.
19. Hardening limits: a bulk body with more points than `ingest.max_points_per_request` gets 413 also for an unknown
    channel; with less free space than `storage.min_free_bytes`, a valid ingest gets 507 `Insufficient Storage` with
    the T8 LF and stores nothing, while an unknown channel, a wrong key and a read still get 404, 403 and 200; once a
    client has used up `ingest.failed_key_throttle`, a repeated wrong key gets 403 without a lookup and its valid key
    200; a body beyond `ingest.parse_budget_bytes` waits and is closed without an answer after the read timeout, and
    bodies still arriving hold no part of the budget.
