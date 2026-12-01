<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Tomoshibi behaviour specification (Ambient-compatible server)

Status: authoritative. This document replaces the nine investigator notes (the project's private research notes, not published) for implementation purposes.
Revision 2 (2026-11-30): review round 1 applied; every reviewer issue and its disposition is listed in Appendix H.
Date: 2026-11-30. Language of the product UI and user guide: Japanese; language of this spec: English.

## About this published edition

- **What it is.** A description of the behaviour of the discontinued Ambient IoT data service, compiled by the
  Tomoshibi project for interoperability. Its sources are published client libraries, the public documentation,
  the shapes of archived API responses, and observation of the web frontend that the original site served publicly
  (see "Provenance" under Conventions). The people and AI agents who implemented Tomoshibi worked from this
  description, the design record ([docs/design/DESIGN.md](../design/DESIGN.md)) and `api/openapi.yaml`, not from those
  sources ([CLEANROOM.md](../../CLEANROOM.md)).
- **What it does not contain.** No code, images or styles of the original service, and no reproduction of its
  documentation or interface text: behaviour is described in the project's own English words. The only verbatim
  strings are protocol elements that clients depend on (paths, parameter and member names, status texts, host names).
- **How to read it.** The "Orchestrator amendments" block below supersedes the rest of the text. Citations such as
  "(PL 3.3)", "(WB 5)", "(FU 8.2)" or "(EV capture recount)" refer to the project's private research notes and
  evidence, which are not published. Where the text leaves a question to the project owner's review (C-35,
  Appendix F items 14 and 15), the owner's decision of 2026-12-01 is recorded in [CLEANROOM.md](../../CLEANROOM.md).
  References such as "SPEC 1.7", "SPEC C-34" or "SPEC T7" in the code and the other documents point to this file.
- **Edits made for publication.** Removed: the chronology of the end of the original service (Appendix D, C-32), a
  second-hand report about the cause of an outage (S-15), a remark about how the original service was staffed
  (Appendix D), the colour values of the original's field colours (A.1), the colour names and values of its map heat
  scale (A.3), and the locations of the private research files. Short notes point to CLEANROOM.md where the text
  waited for the owner's review. Section and item numbers are unchanged; everything else is unchanged from
  revision 2 with the amendments.

> ## Orchestrator amendments (2026-11-30, after the M1 gate) - these supersede the text below
>
> - **A1 (T8, error bodies):** when `compat.trailing_newline` is on (default), error bodies (`Forbidden`, `Not Found`,
>   `Payload Too Large`, `Too Many Requests`, `Invalid JSON format`) end with one LF and Content-Length counts it; with the
>   switch off they have no LF. Reason: the official Arduino library's read()/getchannel() wait for their whole stream
>   timeout (30 s by default) on a non-200 reply without LF (measured in the client lab). The success body `OK` stays
>   without LF.
> - **A2 (T10):** a 204 preflight response carries no Content-Length and no body (RFC 9110).
> - **A3 (1.8, channel object):** the PUBLIC shape has exactly the archived member set and order: `ch`, `user`, `created`,
>   `modified`, `lastpost`, `charts`, `dataperday`, `chName`, `chDesc`, `d1`..`d8`, `public`, `showlocation`, `loc`,
>   `photoid`, `phototitle`, `bd`, `d_ch`, `lastdata` (lastdata only when the channel has data). `showlocation` (default
>   false) and `phototitle` (default "") are always emitted. `thresh` and `prop` are OWNER-ONLY. The OWNER shape is:
>   `ch`, `readKey`, `writeKey`, then the public members in the same order up to `d_ch`, then `thresh`, `prop`,
>   `devkeys`, `alive` (when set), `dmons` (when set), `createdZone`, `lastdata`. Section 1.8's member-order paragraph and
>   the "when set" notes for showlocation/phototitle are replaced by this.
> - **A4 (collector decisions accepted):** public.boards=false also disables view-token reads; a disabled account's user
>   key is not a credential; an empty request inside the min-interval window gets 403; /dataarray without data stores
>   nothing and answers 200; a non-array/object `data` is ignored; an unparseable date/start/end counts as absent; a closed
>   range ignores n and skip; days mode without n means 1 day (n clamped 1..366); skip also applies with no selector; a
>   numeric cmnt is stored as its ECMAScript text; created strings are trimmed before parsing; PUT with absent/unparseable
>   created answers 200 without change; PUT accepts form bodies and hide "1"/"0"; getchannel with an empty devKey is 404 and
>   any level other than 1 returns the full object; handlers run on a context that survives a client half-close.
> - **A5 (operations):** rejection counters (bad_key, too_fast, daily_cap, too_large, bad_json) are counted in memory and
>   flushed to the store periodically (and on shutdown), never one write per rejected request. Every response has a write
>   deadline (`http.write_timeout_s`, default 60) so a slow reader cannot hold a connection slot indefinitely.
> - **A6 (CLI):** mutating CLI commands work only while the server is stopped (the data directory is locked by the running
>   server) and say so clearly; the documented path for a running instance is the web setup and admin import.


## Conventions

**Evidence tags** (every normative statement carries one):

| Tag | Meaning |
|---|---|
| **[V]** VERIFIED | Seen directly in a published client library, a public documentation page, an archived response of the original service, or a live static file. |
| **[I]** INFERRED | Reasoning from verified facts, or a third party's empirical claim that could not be re-checked. |
| **[D]** DECISION | A choice made by this spec where evidence is missing or conflicting. Decisions prefer lenient acceptance and whatever real clients depend on. Each non-trivial decision is justified in section 6 (ids C-nn). |
| **(REF)** | "Original behaviour, for reference": a detail of the original browser UI (a pixel value, a timer constant, a cut-off length, a quirk) that is recorded so that readers understand the original, but is **not normative**. Tomoshibi chooses its own value; where it does, the choice is given next to the mark as [D]. |

**Citations** are given as note abbreviation + section, e.g. (PL 2.3). The notes cite the raw evidence beneath them.

| Abbrev. | Note file (private, not published) | Topic |
|---|---|---|
| PL | protocol-libs.md | client libraries, wire protocol, redirect matrix |
| AD | api-docs.md | official docs/reference pages, REST reconstruction |
| WB | wayback-api.md | archived API responses, frontend history |
| CW | code-in-the-wild.md | third-party client code survey |
| FC | frontend-charts.md | boards, charts, widgets |
| FU | frontend-channels-users.md | channels, accounts, monitors, notifications, admin |
| DF | docs-features.md | documentation pages, feature list, plans, history |
| SB | samples-blog.md | samples, blog, case studies, load model |
| CM | community-web.md | community reports, outage timeline, error codes seen by users |

Extra checks made while writing and revising this spec are cited as (EV: name). They are: the option values of the
data-monitor form and a few rendering quirks (EV frontend: the publicly served pages of the original site, see
"Provenance" below); request formats, buffer sizes, pauses and timeouts of the official Arduino library (EV Ambient.cpp,
EV Ambient.h: the specification team's copy of the official ESP8266/ESP32 library); the request builder of the official Python
module (EV ambient.py); the test fixtures and live-test instructions of a third-party Go client (EV Go fixture); two
third-party senders and one client design note from the code survey (EV Java sender, EV GNSS tracker sketch, EV Android design note; described in CW 2.4 / PL 8);
a recount over the archived API captures (EV capture recount: the index of the archived API captures and the response files it lists);
and the LINE Notify end-of-service notice (https://notify-bot.line.me/closing-announce, fetched 2026-11-30 and
re-checked for revision 2: the service ended on 2025-03-31).

**Provenance (what this spec is actually based on).** The specification team read (a) the published client libraries,
(b) the public documentation, blog and sample pages, (c) archived responses of the public API, (d) third-party client
code and user reports, and (e) **the publicly served browser frontend of the original site** (static HTML and
JavaScript, live copies and archived versions). Source (e) is the basis of the management-call inventory in section 3,
of the UI details in sections 4.5-4.7 and parts of 4.9-4.11, and of Appendix A.3; the notes FC and FU cite those files
as their source. The original terms of use forbid reverse engineering of the service software (AD 1, DF 8). Whether
reading publicly served browser files falls under that clause is a legal question this spec does not decide; it was
flagged for the project owner (C-35, Appendix F items 14-15), whose decision of 2026-12-01 is recorded in CLEANROOM.md. The device-facing contract of section 1 (tier P0) does
**not** depend on source (e): it rests on (a)-(d) only.

**Clean-room rules for everyone working from this spec.** Implementers work **from this spec only**. Do not open the
archived frontend files, documentation pages or unlicensed client libraries; do not copy or paraphrase their code, CSS,
images, wording or layout. Only behaviour and wire formats are specified here; where the spec records a UI constant of
the original it is marked (REF) and must not be treated as a requirement. UI texts quoted in the notes are *not* to be
reused; write original Japanese/English strings. Archived captures contain personal data (names, keys, coordinates);
none of it may appear in code, fixtures, docs or tests (WB 0). Test fixtures must use synthetic ids and keys.

**Terms.** "Instance time zone" = configuration value `TZ`, default `Asia/Tokyo`. "Owner" = the user who owns a channel/board.
"Device-facing" = called by firmware/scripts, not by a browser UI. Hex key = lower-case hexadecimal string.

---

## 0. Scope and priority tiers

### 0.1 Goal

Former users of the original service must be able to point existing devices, scripts and libraries at a self-hosted
Tomoshibi instance **without reflashing or editing them** wherever that is technically possible, and get the same
user-facing features (channels, boards, charts, sharing, CSV, monitoring). [D]

Consequences that shape everything below:

1. Credentials live in firmware (channel id + write key compiled into sketches or typed into device settings; commercial
   products with a built-in client exist) (SB 4.1, SB 4.3, SB 7, DF 9). Therefore an administrator MUST be able to create a
   channel with a **chosen numeric channel id** and to **import existing write key, read key, user key and device keys**. [D]
   Ids that Tomoshibi allocates by itself must never occupy the number range of legacy ids (1.2, 2.11, C-34). [D]
2. Most microcontroller clients speak plain HTTP on port 80 to the host name `ambidata.io`; a minority address the literal
   IP `54.65.206.59`; PCs/cloud scripts often use HTTPS (PL 1, CW 2.1, CW 2.2). The server must behave identically on HTTP and
   HTTPS, never redirect API calls, and never depend on the Host header. [V facts, D rule]
3. Hand-rolled parsers (the official Arduino library, modem AT clients, BASIC programs) depend on response framing
   details (status line text, no chunking, one-line JSON, member order) (PL 2.4, CW 1.1). These are part of the contract. [V]

### 0.2 Tiers

| Tier | Content | Sections |
|---|---|---|
| **P0** | Device/script wire compatibility: ingest (`/data`, `/dataarray`, `/urldataarray`), read, channel properties (getprop), device-key lookup (getchannel), channel list by user key, comment/hide (PUT), delete-all-data, limits and their error behaviour, CORS, transport framing, import of ids/keys. | 1, 2.2-2.5, 5 |
| **P1** | User-facing feature set: accounts, channels and settings, device keys, boards and grid layout, all chart types and options, public boards + gallery, CSV export, receive monitor, data monitor, notification targets, admin functions, Japanese beginner guide hooks (URL shapes). | 2, 3, 4, 5 |
| **P2** | Legacy/minor: CO2 "ventilation map" properties, socket.io push (2017 only), kiosk URL login, operator-to-user messages, legacy channel page and channel-level public flag, legacy chart `size`, development-host listener on port 4567. | 3.7, 4.12, 7 |

### 0.3 Explicit non-features of the original (do not invent as "compatibility") [V]

- No CSV upload/import page, no partial data delete, no e-mail notifications, no documented iframe/embed widget, no FAQ,
  no self-service billing, no API to create channels/boards/charts for devices (FU 0, FU 7, DF 0, DF 2.3 item 19, FC 7.2, PL 9.3, CW 2.7, CM 4).
- Tomoshibi MAY add such features (CSV import and e-mail/webhook notifications are natural for migration) but they are
  new design, outside this behaviour spec. [D]

---

## 1. Wire contract (P0)

Base path `/api/v2`. All statements in this section apply equally to HTTP and HTTPS listeners.

### 1.1 Transport and framing (all `/api/v2` endpoints)

| # | Rule | Tag | Evidence |
|---|---|---|---|
| T1 | Listen on plain HTTP port 80 and (optionally but recommended) HTTPS 443 with identical behaviour. Never answer an `/api/v2` request with a redirect (no http->https, no trailing-slash redirect). | V need / D rule | PL 0, PL 1, CW 2.1, CW 6, AD 6, AD 7 |
| T2 | Ignore the Host header entirely: accept `ambidata.io`, `ambidata.io:80`, the IP literal `54.65.206.59`, any LAN name/IP, `host:port`, and a missing Host header (HTTP/1.0). | V need / D rule | PL 1 group B, CW 2.2, CM 2 |
| T3 | Accept HTTP/1.0 and HTTP/1.1 requests. Always answer with a status line beginning with the literal `HTTP/1.1 ` followed by the three-digit code and a space, also for HTTP/1.0 requests (the official Arduino parser searches for that literal; anything else is read as status 0). Do not offer HTTP/2-only service on the device-facing listeners. | V parser / D | PL 2.4, CW 1.1, CW 2.3, SB 1.1b |
| T4 | Every response has a `Content-Length` header and is **never chunked**, even for 3000-row reads. No `Content-Encoding` (no gzip/br) on `/api/v2`, regardless of `Accept-Encoding`. Headers and body are written together without delay. | V need / D | PL 2.4, AD 4.1, CW 1.1 |
| T5 | Send `Connection: close` and close the connection after each `/api/v2` response; never require keep-alive. | V | WB 1, CM 2 |
| T6 | Success bodies that are JSON: `Content-Type: application/json; charset=utf-8`; JSON is compact (no spaces after `:` or `,`), on a **single line**, UTF-8, no BOM. | V | WB 1, PL 9.2, AD 2.1 |
| T7 | Every JSON success body on `/api/v2` is followed by exactly one LF (0x0A), counted in Content-Length, by default. The original sent none (all parsed captures end with the closing bracket/brace), and without it the official Arduino `read()` / `getchannel()`, which take the body with a read-until-LF call, can only return when their stream timeout expires (the library sets it to the call timeout, default 30 s). One LF is invisible to JSON parsers and to the bracket-searching text parsers seen in the wild. Option `compat.trailing_newline` (default **on**; off = byte-identical to the original). `OK` and error bodies never get a newline. | V original and client code / D default | PL 2.4, WB 1; EV Ambient.cpp, EV Ambient.h; C-17 |
| T8 | Error bodies: `Content-Type: text/plain; charset=utf-8`, body = the bare English reason phrase without newline: `Forbidden` (403), `Not Found` (404), `Payload Too Large` (413), `Too Many Requests` (429); the one exception is 400, whose body is `Invalid JSON format`. No JSON error envelope. Exception: quota errors on management calls use 416 with a JSON body (section 3). | V 403/404/413 / I 400, 429 | WB 1, CM 2; C-05 |
| T9 | CORS: every `/api/v2` response (success and error) carries `Access-Control-Allow-Origin: *`. | V | WB 1 |
| T10 | `OPTIONS` on any `/api/v2` path: 204, `Access-Control-Allow-Origin: *`, `Access-Control-Allow-Methods: GET, POST, PUT, DELETE, OPTIONS`, `Access-Control-Allow-Headers: Content-Type`, `Access-Control-Max-Age: 86400`, `Content-Length: 0`. Never send `Access-Control-Allow-Credentials`. | D | C-04 |
| T11 | Path matching: every path is accepted with and without one trailing slash (`/channels` = `/channels/`, `/data` = `/data/`, `/channels/<ch>` = `/channels/<ch>/`). Paths are case-sensitive. | V both forms used / I accepted | PL 8.1, AD 3.1, SB 1.1, FU 14 |
| T12 | Query strings: unknown parameters are ignored (jQuery adds `_=<ms>`; students send `limit=`). A raw unencoded `:` inside a value is legal and MUST be accepted (the Arduino library inserts device keys unencoded; ISO times carry colons). Decoding: percent-decoding applies to every value. `+` is read as a space **only** in `start`, `end` and `date`; in those three, a date-time followed by a space and a bare `hh:mm` is read as a positive UTC offset (an unencoded `+09:00`). Key parameters (`readKey`, `userKey`, `devKey`) are opaque: the **raw, undecoded** value is compared first, then the percent-decoded value; `+` is never turned into a space in them. | V sending side / D decoding rules | WB 1, FC 8, PL 2.3, CW 2.6; EV Ambient.cpp; C-36 |
| T12a | Raw unencoded **space** inside the request target (what MicroPython's HTTP module is inferred to send for `start=YYYY-MM-DD HH:MM:SS`): acceptance by the original was never observed and no archived request contains one. OPTIONAL, best effort, on the built-in listener only: when the request line has more than three space-separated tokens, the first is the method, the last is the version if it looks like `HTTP/x.y`, and everything between is the target. Not required through a reverse proxy (most proxies answer 400 by themselves) and excluded from the proxy conformance run. The guide tells MicroPython users to pass `start`/`end` with `T` or pre-encoded. | I sending side / D optional | PL 3.3; EV ambient.py; C-36 (open) |
| T13 | Request headers that may be absent: User-Agent, Accept, Connection, Content-Type. Header names are case-insensitive. A request body on GET/DELETE (`Content-Length: 0` with `Content-Type: application/json`) is ignored. | V | PL 2.3, PL 8.1, CW 2.3 |
| T14 | Latency target: ingest answers in well under 1 s (deep-sleep devices stay awake while waiting). | I | SB 6 |
| T15 | Optional headers the original sent and nobody depends on: weak `ETag`, `X-Powered-By`. Do not send `X-Powered-By`; ETag optional. | V original / D | WB 1 |
| T16 | Unknown path or unsupported method under `/api/v2`: 404 `Not Found` (text/plain). | D | C-05 |
| T17 | Receiving requests: read **exactly Content-Length bytes** of body however the client segments them, and never start answering before the body is complete. The official Arduino client writes the header block, pauses 30 ms, then writes the body (bulk: in several writes with 30 ms pauses, then waits a fixed 500 ms before reading the status line); cellular / AT-modem clients are slower. Device-facing listeners therefore use header and body read timeouts of **at least 30 s** (`http.read_timeout_s`, default 60), and the documented reverse-proxy configuration must set the same or longer and must not buffer-and-drop slow bodies. A request without Content-Length on POST/PUT is treated as an empty body (=> 400). `Transfer-Encoding: chunked` request bodies are accepted. | V client pauses / D timeouts | CW 1.1, SB 1.1; EV Ambient.cpp |
| T18 | `Expect: 100-continue` (sent by generic HTTP tools, never by the device libraries): answer the interim `HTTP/1.1 100 Continue` line once, then proceed normally; for an HTTP/1.0 request ignore the header. No corpus evidence either way. | D | - |

Implementation warning [I]: common HTTP stacks violate T3/T4 by default (e.g. answering HTTP/1.0 requests with an
`HTTP/1.0` status line, switching to chunked encoding when the length is unknown, or a reverse proxy adding gzip), and
reverse proxies have short default body timeouts (T17). The conformance suite must test framing and slow, segmented
requests on the raw socket, including through the recommended reverse-proxy setup.

### 1.2 Identifiers and keys on the wire

| Item | Format | Tag | Evidence |
|---|---|---|---|
| Channel id `<ch>` | Decimal integer in the path; legacy ids have 3-5 digits in the archive (28 distinct ids: 2 with 3 digits, 3 with 4, 23 with 5; the code survey reports 3-6). Clients print it with `%u`/`%d`, so every id must be below 2^31 (2,147,483,647). A non-numeric `<ch>` => 404. | V | CW 5, AD 2, PL 2.1; EV capture recount |
| Native id allocation | Ids that Tomoshibi allocates itself (channels, boards, charts, users, notification targets) start at `ids.native_start`, default **1,000,000**, each kind counting upward independently, never reusing an id and skipping any id already taken by an import. Everything below `ids.native_start` is reserved for imported legacy ids (largest ids seen in the archive: channels about 77,000, boards about 105,000, charts about 255,000). A 7-digit id keeps every official request line inside the Arduino library's 180-byte request buffers (worst case with a 17-character host: under 140 bytes for send, bulk and read). | D | WB 2, WB 3; EV capture recount, EV Ambient.cpp; C-34 |
| `writeKey`, `readKey` | 16 lower-case hex characters. Client buffers are 18 bytes => imported keys must be <= 17 bytes, compared case-sensitively as opaque strings. | V | PL 2.4, AD 2, CW 5 |
| `userKey` | Opaque per-user secret. The only format hint in the corpus: a third-party Go client's fixtures, whose other values mirror real server output (16-hex keys, 24-hex `_id`), use an **18-character lower-case hex** user key throughout. Generated keys: 18 lower-case hex characters. Imported keys: 8..48 characters from `[A-Za-z0-9_-]`. Budget: the Arduino `delete_data` request is built in a 180-byte buffer, which requires key length + id digits + host length <= 69 on port 80 (45 characters of key with a 7-digit id and a 17-character host; 53 with a 5-digit id and the original host name); the importer warns when a key exceeds that budget for its channels. | I format (single third-party fixture) / D rule | AD 2; EV Go fixture, EV Ambient.cpp; C-21 |
| `devKey` | Device-unique string, 1..20 bytes, typically a MAC address with raw colons. | V | AD 1, FU 6, DF 2.2 |
| ids in JSON | `ch`, `user`, `bd`, board/chart `id` are JSON **strings of digits**; counts are JSON numbers. | V | WB 1 |
| timestamps in JSON | ISO-8601 UTC with exactly three fractional digits and `Z`: `YYYY-MM-DDTHH:mm:ss.sssZ`. | V | WB 1 |

### 1.3 Ingest: `POST /api/v2/channels/<ch>/data` (single point)

**Request** [V] (PL 2.3, PL 6, AD 3.1, SB 1.1, CM 2): body is one flat JSON object with `writeKey` (required) and any of
`d1`..`d8`, `lat`, `lng`, `created`, `cmnt`, `time`. Authentication is the `writeKey` **inside the body** only; no client
uses a header or query parameter for it (CW 2.3).

**Parsing rules**

| # | Rule | Tag | Evidence |
|---|---|---|---|
| I1 | Content-Type is not consulted for `/data` and `/dataarray`: parse the body as JSON whether the header is `application/json`, `application/json; charset=utf-8`, `text/plain`, anything else or absent. If JSON parsing fails and the body looks like a URL-encoded form (contains `=` and does not start with `{` or `[`), parse it by the `/urldataarray` rules (1.5). | V variants / D leniency | CW 2.3, PL 4.2; C-18 |
| I2 | Leading/trailing ASCII whitespace around the JSON (notably a trailing CRLF counted in Content-Length) and a UTF-8 BOM are ignored. | V | PL 2.3, AD 3.1, CW 2.3 |
| I3 | Maximum request body: `ingest.max_body_bytes`, default **2 MiB** (2,097,152). Larger => 413 `Payload Too Large`, nothing stored. This byte limit is the **only** hard size limit on ingest; there is no element-count limit. (Original: about 100 KiB, inferred.) | I original / D default | PL 8.1; C-09 |
| I4 | Body is not valid JSON (and not a form per I1), or is valid JSON but not an object => 400 with body `Invalid JSON format`. | I | CM 0 (2026-10-14 probe), CM 2; C-05 |
| I5 | Unknown channel id => 404 `Not Found`. | I (V for reads) | CM 0, WB 4 |
| I6 | Missing, non-string or wrong `writeKey` => 403 `Forbidden`. | I (V for reads) | CM 0, WB 4 |
| I7 | Evaluation order: body size (413) -> JSON syntax (400) -> channel existence (404) -> write key (403) -> minimum interval, only when enabled (403) -> daily cap, only when enabled (429/413) -> store (200). | D | C-05 |
| I8 | `d1`..`d8`, `lat`, `lng` values: a JSON number is taken as is (IEEE-754 double). A JSON string is trimmed of ASCII whitespace (leading spaces occur: `" 28"`) and parsed as a decimal number (optional sign, fraction, exponent); success => stored as a number. | V sent+returned as numbers / I rule | PL 2.3, AD 2.1, CW 2.3, CM 2, SB 1.1 |
| I9 | A value that is `null`, an empty/blank string, a non-numeric string, a boolean, an array or an object, or that parses to NaN/Infinity => that field is treated as **absent**; the rest of the point is still stored; status stays 200. | D | SB 1.1 (null seen), SB 8 q5; C-13 |
| I10 | Sparse fields: only fields present (after I9) are stored and later returned. Senders may post disjoint field sets to one channel in separate requests; no merging of points. | V | SB 1.1, AD 2.1 |
| I11 | Unknown members (anything other than the names above, e.g. `d9`, Node-RED payload extras) are ignored. Member names are case-sensitive. | I | AD 3.1, PL 9.1 |
| I12 | Location is stored only when both `lat` and `lng` are numeric after I8 and within -90..90 / -180..180; otherwise the location is dropped and the point kept. Stored and returned as `loc: [lng, lat]` (longitude first). | V shape / D validation | PL 8.1, AD 2.1, DF 4 |
| I13 | `cmnt`: string (a number is converted to its decimal text); truncated to 64 Unicode code points; empty string = no comment. Stored verbatim (no HTML escaping at ingest). | V limit 64 / D unit | AD 1, PL 8.1, DF 1; C-14 |
| I14 | A point with no usable field at all (only `writeKey`, or only `created`) is stored as a row with only `created`; a comment-only point is legitimate. | V comment-only rows / D empty | CM 1; C-13 |
| I15 | Duplicate `created` values are allowed; points are never de-duplicated, merged or reordered. | I | PL 8.1, SB 6 |

**`created` rules** (apply to `/data`, each `/dataarray` element, each `/urldataarray` element, and to PUT 1.9)

| # | Input | Meaning | Tag | Evidence |
|---|---|---|---|---|
| C1 | absent, `null`, empty string | server arrival time (one timestamp per request, ms precision) | V | AD 3.1, AD 3.2, DF 3.2 |
| C2 | JSON number, no `time` flag | milliseconds since 1970-01-01T00:00:00Z. Any magnitude is legal, including 0, 5, 10 ... (waveform captures land in January 1970 and must be stored and charted). | V | PL 2.3, AD 3.2, SB 1.2, CW 2.4 |
| C3 | JSON number with sibling `"time":1` | seconds since the epoch. The flag is honoured when its value is the number 1 or the string `"1"`. It is ignored when `created` is a non-numeric string. | V / D string form | PL 2.3, AD 3.2, DF 3.4 |
| C4 | string of digits (optionally signed / with fraction) | treated as the number it spells (C2/C3). Needed because form bodies carry everything as strings. | D | PL 4.2; C-12 |
| C5 | `YYYY-MM-DD HH:mm:ss[.fff]` (space separator, no zone) | wall-clock time in the instance time zone (default JST), unless the channel's zone override (C5a) says otherwise. | I strong | CW 2.4, AD 3.2, DF 3.4; C-01 |
| C5a | Per-channel setting "zone of zone-less timestamps" | `auto` (default: C5 for the space form, C6 for the `T` form), `local` (both forms = instance time zone) or `utc` (both forms = UTC). It applies to every zone-less date-time string addressed to that channel: `created` on ingest and PUT, and `start`/`end` on reads. It never applies to `date=` or to the days mode (1.7), which are always instance-zone calendar days. Needed because one surveyed sender writes space-separated strings taken from a GNSS receiver, i.e. in UTC. | D | PL 2.3, PL 8.5; EV GNSS tracker sketch; C-01 |
| C6 | `YYYY-MM-DDTHH:mm:ss[.fff]` (`T`, no zone) | **UTC**. The only client evidence for this form converts to UTC before formatting, and a library of the same family sends the form for `start`/`end`. Instance option `compat.zoneless_t` = `utc` (default) or `local` (instance time zone); the channel override C5a takes precedence. | I (single client) / D default | CW 2.4, PL 8.2; EV Java sender; C-02 |
| C7 | A date-time followed **directly** by `Z` or a numeric offset (`+09:00`, `+0900`, `-05`), with either `T` or a space between date and time, any fractional precision (RFC 3339 / ISO-8601, and e.g. `2026-11-30 12:34:56.123456+09:00` as produced by stringifying a zone-aware datetime) | that instant. | I | PL 8.1, CW 2.4; C-12 |
| C8 | Lenient variants: one-digit month/day/hour/minute/second (`2020-1-5 3:04:05`), `/` as date separator (`2026/11/30 15:04:05`), date only (`YYYY-MM-DD` = 00:00:00), fractional seconds of 1-9 digits, an offset or `Z` separated from the time by one space. | as C7 when an offset is present; otherwise zone-less: C5/C5a (a date-only value counts as the space form) | D | PL 8.3; C-12 |
| C9 | Anything else (unparseable string, boolean, object) | arrival time is used, the point is stored, status 200; the event is counted in a per-channel diagnostics counter shown to the owner. | D | C-12 |
| C10 | Precision | milliseconds; finer input is truncated (not rounded). | I | PL 8.1 |
| C11 | Validation | none for age or future; no monotonicity. Representable range: years 0001..9999; outside => C9. | V past accepted / D range | AD 3.2, SB 1.2 |

**Response** on success: status **exactly 200** (never 201/202/204), `Content-Type: text/plain; charset=utf-8`, body `OK`
(2 bytes). No client parses the body. [V 200 / I body] (CW 2.8, PL 9.1, AD 3.1; C-06)

### 1.4 Ingest: `POST /api/v2/channels/<ch>/dataarray` (bulk)

- Body [V]: `{"writeKey":"<key>","data":[ {point}, ... ]}` where each element follows the single-point member rules
  (without `writeKey`). Whitespace is irrelevant. (PL 2.3, PL 3.3, AD 3.2, DF 3.3)
- A one-element array is the normal path of the Python library, the UIFlow block and the Java client; elements without
  `created` get the arrival time. [V] (PL 3.3, PL 5, PL 8.2, AD 3.2)
- All `created` forms may be mixed per element; `time` applies per element. [V] (AD 3.2)
- Lenient shapes [D] (C-18): `data` given as a single object is treated as a one-element array; a body without `data`
  but with point members is treated as a single point; conversely `/data` receiving a body with a `data` array is
  processed as bulk. An empty array stores nothing, returns 200 and does not start the interval timer.
- Elements that are not objects are skipped. [D]
- Points are stored in array order; each counts individually toward the daily cap. [V] (AD 1, AD 3.2)
- Size: there is no element-count limit; the body limit I3 is the only hard limit. With the default 2 MiB a request of
  3000 maximal points (about 395 bytes each, about 1.19 MB) passes, and 3000 typical waveform points (about 120 kB)
  pass with a wide margin. Under the compat-strict profile (102,400 bytes) the byte limit wins: about 258 maximal
  points, as measured against the original. Official samples send up to about 15 kB / 600 points per request.
  [V sizes / D] (SB 1.2, SB 6, DF 15, CW 2.5, PL 8.1)
- Success: 200 `OK` as in 1.3.

### 1.5 Ingest: `POST /api/v2/channels/<ch>/urldataarray` (bulk, form-encoded)

- Used by the JS library 1.0.x (also from browsers) and the Unity library. [V] (PL 4.2, PL 8.3, AD 3.3)
- Body: `application/x-www-form-urlencoded` with bracket nesting: `writeKey=<key>&data[0][d1]=1.1&data[0][d2]=2.2&data[1][created]=...`.
  Brackets may arrive percent-encoded (`%5B`/`%5D`) or raw. `writeKey` may be first or last. [V/I] (PL 4.2, PL 8.3)
- The Content-Type header may be form-urlencoded, `text/plain` or absent depending on the client's HTTP library
  version: parse as a form regardless. If the body starts with `{`, parse it as JSON bulk (1.4). [I/D] (PL 4.2; C-18)
- Index handling [D]: indices are sorted numerically; gaps are allowed; `data[][d1]=` (empty index) appends; a form
  without `data[...]` nesting but with top-level `d1`.. members is one point. No separate limit on the number of
  indices (the body limit I3 bounds it).
- All values are strings and go through I8/I9 and C4-C9 (so `created=1700000000000` is epoch ms, and culture-formatted
  dates from the Unity client fall under C8/C9). [D]
- Limits, counting and responses identical to `/dataarray`. Being a CORS "simple" request, no preflight occurs; T9 suffices. [I] (PL 4.2)

### 1.6 Ingest limits and their exact behaviour

| Limit | Behaviour when active | Default | Tag | Evidence |
|---|---|---|---|---|
| Minimum interval per channel | **Off by default.** When enabled it applies jointly to `/data`, `/dataarray`, `/urldataarray` (not to PUT/GET/DELETE) and is measured between **arrival times of accepted** ingest requests of the same channel. A request arriving sooner than the window => **403 `Forbidden`**, nothing stored, timer not restarted. Requests failing 400/403-key/404 never touch the timer. Enabling it loses data for one-field-per-request webhook senders, several devices sharing a channel, event-driven senders and retries; the guide must say so. | `ingest.min_interval_ms = 0` (accept everything). Original nominal value 5000; when an operator wants it as an abuse control the suggested value is 4000 (clients self-throttle at 4999 ms). Per-channel override allowed. | V rule existed / I 403 / D default off | AD 3.5, PL 9.1, CW 2.8, DF 3.5, SB 1.1; C-07 |
| Daily cap per channel | Counter = points accepted since 00:00 in the instance time zone, keyed by the **day of the API call**, not by `created`; each bulk element counts 1; deleting data does not decrement it. When a request would exceed the cap: points are stored in order up to the cap, the rest are dropped, and the response is **429 `Too Many Requests`** (`compat.daily_cap_status = 413` restores the pre-2021 code with body `Payload Too Large`). A request arriving when the counter is already at the cap stores nothing and gets the same status. | `ingest.daily_cap = 0` (unlimited) for self-hosting; original value 3000. Per-channel override allowed. | V rule / V 413->429 history / D default | AD 1, AD 3.2, SB 1.2, CM 2; C-08 |
| Body size | 413 `Payload Too Large` (I3). | 2 MiB | I / D | PL 8.1; C-09 |
| Value sizes | No server-side limit on numeric text length beyond the body limit; `cmnt` cut to 64 (I13). | | D | |

The counter value is exposed as `dataperday` in the channel object (2.2) and is maintained even when the cap is disabled.
Its meaning - points accepted since 00:00 Asia/Tokyo - is [V]: in every archived pair of a channel capture and a data
capture covering the capture day, `dataperday` equals the number of rows since JST midnight (12 pairs exact, among them
1707 and 1708; 2 pairs off by one or two rows because the two captures were seconds apart), while the count since UTC
midnight differs by hundreds. (WB 4; EV capture recount; C-16)

A "compat-strict" configuration profile (`min_interval_ms=5000`, `daily_cap=3000`, `max_body_bytes=102400`,
`read.max_rows=3000`, `compat.trailing_newline=off`) reproduces the original limits for testing. In that profile the
byte limit overrides the size statement of 1.4. [D]

### 1.7 Read: `GET /api/v2/channels/<ch>/data`

**Authorisation** [D unless tagged] (C-10). Access is granted if **any** presented credential is valid; an invalid,
foreign or unknown extra credential never turns a valid one into 403 (the original frontend itself called
`GET /channels/<ch>?userKey=<viewer>&readKey=<key>` with the viewer's own user key next to the board's read key: FC 4, FU 11, FU 14).
The request is allowed when at least one of the following holds:

1. `readKey` equals the channel's read key. [V] (WB 4, AD 4.1)
2. `userKey` equals the owner's (or an admin's) user key, or the request carries the owner's/admin's session. [I] (FC 4, FU 11)
3. The channel is readable without a key: its `public` flag is true, **or** option `compat.public_board_implies_public_channel`
   (default off) is on and the channel is used by a public board. A missing `readKey` and an empty `readKey=` (what the
   Arduino library sends when none was configured) are equivalent. [V docs say key optional for public channels; 2018 capture] (DF 1, DF 2.3 item 18, SB 1.3, WB 5, PL 2.3)
4. `readKey` equals a valid board-scoped view token for this channel (section 7, S-07). [D]

Otherwise 403 `Forbidden` (wrong key, missing key on a private channel). Unknown channel => 404 `Not Found` (checked first). [V] (WB 4)

Resulting privilege [D]: **owner level** iff condition 2 holds (a valid owner/admin user key or session is present,
whatever else was sent); otherwise **public level**. For the data endpoint the two levels return the same rows; for
channel properties they select the owner shape or the public shape (1.8).

**Selection parameters**; when several are present the precedence is the order of this table [V precedence in all clients] (PL 3.3, AD 4.1, FU 11):

| Mode | Parameters | Semantics | Tag | Evidence |
|---|---|---|---|---|
| day | `date=YYYY-MM-DD` (zero padding optional: `2020-1-5`) | all points with `created` in [00:00, 24:00) of that calendar day **in the instance time zone** (JST verified: a query for 2025-05-15 spans 2025-05-14T15:00Z..2025-05-15T14:59Z). `n`/`skip` are ignored. | V | WB 5, AD 4.1, SB 1.3, DF 4 |
| range | `start=<t>&end=<t>` | points with start <= created <= end (both inclusive). Each bound accepts every `created` string form C5-C8 with the same zone rules (zone-less space form => instance time zone, zone-less `T` form => UTC, channel override C5a), ISO with zone, and digit strings (epoch ms). Clients send `YYYY-MM-DD HH:MM:SS` (percent-encoded space; raw space see T12a), ISO local with `T`, RFC 3339, and full ISO with ms and `Z`. | V forms / I start inclusive / D end inclusive | PL 3.3, PL 8.1, PL 8.2, WB 5; C-02, C-11 |
| days | `start=<date only>&n=<days>` (no `end`) | CSV-export form of the original UI: points in [start 00:00 instance TZ, start + n days). `n` clamped to 1..366 (the original UI clamps to 1..35). Triggered only when `start` has no time part. | V request / I semantics / D clamp | AD 4.1, FU 7, WB 5 |
| open range | `start=<t with time>` without `end`; or `end` without `start` | missing `end` = now; missing `start` = beginning of data. `n` then limits to the newest n of that range. | D | C-11 |
| latest | `n=<N>[&skip=<S>]` | skip the S newest points, then return the next N newest. S defaults to 0; negative S = 0. | V | PL 9.2, DF 4, WB 5 |
| none | no selector at all | as `n` = row cap. Evidence: one 2018 capture of a selector-less, key-less GET returned 200 with a newest-first array; the channel held only 8 rows, so whether the original applied a default `n` is unknown. | V 200 + array / D count | WB 5, AD 4.1; EV capture recount; C-11 |

Row cap [V for `n`: `n=6000` returned exactly 3000 rows on two channels; `n=3000` returned 3000] (WB 5, FC 4):
`n` greater than `read.max_rows` (default **3000**) is reduced to it. `n=-1` (2017 client: "everything"), `n=0` and
non-numeric `n` are treated as the cap. [D] Day/range/days modes are **not** limited by `read.max_rows` (a day returned
2867 rows uncapped; behaviour above 3000 unobserved) but by a safety limit `read.max_rows_range` (default 100,000,
keeping the newest rows). [D] (C-11)

**Response** 200, JSON array (T6):

| # | Rule | Tag | Evidence |
|---|---|---|---|
| R1 | Order: **newest first** (descending `created`) in every mode. Points with identical `created`: later-inserted first. | V / D ties | WB 5, AD 4.1, PL 3.3 |
| R2 | Each element is an object with only the members that exist for that point, in this member order: `d1`,`d2`,...,`d8` (ascending), `loc`, `cmnt`, `hide`, `created` (always last). The documented Arduino usage parses with a fixed text pattern beginning `[{"d1":`, so d-fields first in numeric order is contractual. `cmnt` before `created` is supported by a user-posted read output and by the `lastdata` member order in a third-party fixture (d-fields, `loc`, `cmnt`, `created`). | V d.., loc, created / I cmnt position / D hide position | WB 5, PL 2.3, AD 2.1, CM 3; EV Go fixture |
| R3 | `d1`..`d8` are JSON numbers, never strings. Formatting = shortest round-trip decimal of the double as ECMAScript prints it: integers without fraction (`65`), `65.2`, negative values, exponent form only below 1e-6 or from 1e21; -0 prints `0`. | V ints/floats/negatives / I rule | WB 5, AD 2.1, CM 3 |
| R4 | `loc`: `[lng,lat]` numbers. Never separate `lat`/`lng` members on read. | V | PL 8.1, DF 4, SB 1.3 |
| R5 | `cmnt`: string, present only when non-empty; emitted as raw UTF-8 with standard JSON escaping. | V presence / I | AD 2.1, CM 1 |
| R6 | `hide`: boolean, present once it has been set by a PUT (true or false); absent on points never touched. | I | AD 2.1, PL 8.1; C-15 |
| R7 | `created`: UTC ISO string with milliseconds and `Z`. No `_id` in rows. | V | WB 5 |
| R8 | Hidden points ARE returned (clients filter). | V | AD 2.1, FC 5 |
| R9 | No match => `[]` (2 bytes, plus the LF of T7), status 200. | I | AD 4.1, WB 5 |

Example (synthetic): `[{"d1":23.4,"d2":51,"created":"2026-11-30T03:00:05.120Z"},{"d1":23.5,"d2":50.8,"loc":[139.7,35.6],"cmnt":"door open","created":"2026-11-30T02:59:05.101Z"}]`

Library-level note [V]: the Python library and the 2017 Node library reverse this array (their docs say "ascending");
JS library 1.0.x and the Arduino library hand the raw newest-first array to the caller (PL 3.3, PL 4.2, AD 4.1). The wire
order is not negotiable.

No read rate limit existed or is documented [V absence] (CM 3); a viewer page may poll `n=1` every 5 s (SB 6).

### 1.8 Channel properties and channel list

**`GET /api/v2/channels/<ch>`** (also with trailing slash) with `readKey=` and/or `userKey=` ("getprop") [V] (PL 3.3, PL 8.1, AD 4.2, WB 4)

- Authorisation as 1.7. No key on a private channel or wrong key => 403; unknown channel => 404. [V] (WB 4)
- 200 + channel object (section 2.2). At public level (read key, view token or key-less): the **public shape** (never
  contains `readKey`, `writeKey`, `devkeys`, `dmons`, user key). At owner level (a valid owner/admin `userKey` or session is
  present, also when a `readKey` is sent along): the **owner shape** (adds `readKey`, `writeKey`, `devkeys`, `alive`,
  `dmons`). A valid `readKey` together with a foreign or unknown `userKey` succeeds with the public shape. [V shapes / D combination rule] (WB 4, FC 2.3, FC 4, FU 9, FU 14)
- Documented client usage: `prop['d1']['name']` is the field label => `d1`..`d8` objects are always present in the output. [V] (PL 3.3, WB 4)

**`GET /api/v2/channels/?userKey=<k>`** (list) [V request, I shape] (PL 8.1, AD 4.3, FC 2.3)

- 200 + JSON array of the user's channels in owner shape, ordered by channel id ascending [D order].
- Missing `userKey` => 403 `Forbidden` [V] (WB 4, FC 6); unknown `userKey` => 403 [D].

**`GET /api/v2/channels/?userKey=<k>&devKey=<d>[&level=1]`** (getchannel) [V request] (PL 2.3, AD 4.3, FU 6)

- Finds the channel of that user whose `devkeys` contains `<d>`. Matching order [D]: the raw, undecoded query value;
  then the percent-decoded value; then a case-insensitive comparison of either. `+` is never read as a space here
  (T12): the Arduino library inserts the key into the request line unencoded, so a key containing `+` or `%` arrives
  literally [V] (PL 2.3; EV Ambient.cpp). Device keys are unique per user (enforced on save, 2.3). [D] (FU 6 open point)
- Without `level`: 200 + a **single channel object** (not an array) in owner shape. [I] (PL 8.1)
- With `level=1` (Arduino library >= 1.0.5): 200 + an object with exactly two members, emitted as
  `{"writeKey":"<key>","ch":"<id>"}`. [V "only id and write key" / D order] (PL 2.1, PL 2.4; C-03)
- Parser constraints that both forms must satisfy [V] (PL 2.4, CW 1.1): one line; no space after colons; `ch` is a JSON
  string; the text `"writeKey":"<key>"` is immediately followed by `,` (i.e. `writeKey` is never the last member);
  the owner shape begins `{"ch":"<id>","readKey":"..","writeKey":"..","user":"..",`.
- No channel has that device key => 404 `Not Found` [I/D]; wrong or missing `userKey` => 403 [D]. The documented sketch
  halts on any non-200. (AD 4.3, FU 6)
- Request-size note [V]: the request line can carry a 20-byte device key and the user key unencoded (EV Ambient.cpp: 1024-byte buffer).

P2 variants of the list endpoint (`prop=co2map`, `uid=`) are in 3.7.

### 1.9 Annotate a point: `PUT /api/v2/channels/<ch>/data`

- Body JSON [V] (PL 3.3, PL 8.1, AD 3.4, FC 5): `{"writeKey":"<key>","created":<t>,"cmnt":"text"}` or
  `{"writeKey":"<key>","created":<t>,"hide":true|false}`. Parsing leniency I1/I2 applies.
- `created` is normally the exact string returned by the read API; it is parsed with the C-rules and compared at
  millisecond precision. [V usage / I precision] (PL 3.3, PL 8.1)
- Exactly the point with that timestamp is updated. No matching point => **200, no change**. Several points share the
  timestamp => exactly one is updated (the earliest inserted). [I third-party tests / D which one] (PL 8.1)
- `cmnt`: truncated to 64 code points; `""` removes the comment. `hide`: JSON boolean; the strings `"true"`/`"false"` and
  numbers 1/0 are accepted. If both members are present both are applied. [V empty removes / D rest] (DF 5, AD 3.4)
- Not subject to the interval limit or the daily cap. [D]
- Errors: 400 invalid JSON, 404 unknown channel, 403 wrong/missing write key, as ingest. Success: 200 `OK`. [D] (C-06)

### 1.10 Delete all data: `DELETE /api/v2/channels/<ch>/data?userKey=<k>`

- Deletes **all** points of the channel; the channel, its keys, settings, charts and boards stay; irreversible; no
  partial delete exists. [V] (PL 9.3, AD 5.1, DF 2.2 item 12)
- Does not reset the daily counter [V] (AD 1); clears `lastdata`; leaves `lastpost` unchanged [D].
- The Arduino library sends `Content-Length: 0` and `Content-Type: application/json`; ignore both. [V] (PL 2.3)
- Used by waveform samples before every burst, i.e. routinely and immediately followed by a bulk POST; must be fast and
  must not start the interval timer. [V usage / D] (SB 1.2, CW 2.7)
- 200 `OK` on success (also when the channel was already empty); 403 for a missing/wrong user key or a key of another
  non-admin user; 404 unknown channel. [D] (C-05, C-06)

### 1.11 Status-code summary (device-facing)

| Code | Body | When | Tag |
|---|---|---|---|
| 200 | `OK` (text) or JSON | success of every call; PUT with no matching point | V 200 |
| 400 | `Invalid JSON format` | unparseable body on POST/PUT | I |
| 403 | `Forbidden` | wrong/missing writeKey, readKey or userKey; send inside the minimum interval when that limit is enabled (off by default) | V keys (read) / I write, interval |
| 404 | `Not Found` | unknown channel; unregistered device key; unknown path | V channel / D rest |
| 413 | `Payload Too Large` | body over the size limit; (compat option) daily cap | I / V history |
| 429 | `Too Many Requests` | daily cap exceeded | V (since 2021-05) |
| 416 | JSON `{"maxCh":n}` etc. | object quotas on management calls only (section 3) | V |

Clients' expectations [V] (CW 2.8, PL 9.4): exact 200 is required by the Arduino `read/getchannel`, Go, Java, Unity and
secure-ESP clients; Arduino `send()` returns true whatever the status and stores the code in `status`; both official
libraries synthesise 403 locally when called less than 4999 ms after their previous send, so user code already treats
403 as "too fast".

### 1.12 Optional development-host listener (P2) [V facts / D feature]

The Arduino library's `dev` flag targets `192.168.11.2:4567` (older tags `192.168.0.11` / `192.168.11.7`), the Python
`debug` flag `192.168.33.13:80`, the old Node flag `192.168.33.10` (PL 2.2, PL 3.2, PL 4.1). Tomoshibi may offer an
additional plain-HTTP listener on a configurable port (e.g. 4567) with the same contract; it is a migration convenience only.

---

## 2. Data model

Types: *id* = positive integer, serialised in JSON as a string of digits [V] (WB 1). *ts* = UTC instant with millisecond
precision, serialised as in 1.2. "Client limit" = enforced only by the original browser UI; Tomoshibi enforces these
limits server-side [D]. Text handling: the original stored names/descriptions **already HTML-escaped** (the five
characters & < > " ' as entities) and rendered them raw [V] (FU 5, FC 9); Tomoshibi stores raw text, escapes on output,
returns raw text in API JSON, and unescapes those five entities once when importing legacy values [D] (C-22).

### 2.1 User

| Field | Type | Constraints / default | Tag | Evidence |
|---|---|---|---|---|
| `uid` | id | server-assigned | V | AD 2, FU 1 |
| `email` | string | unique (case-insensitive), login name; never shown publicly | V | FU 2.1, DF 1 |
| password | hash only | minimum length 6 in the original UI; Tomoshibi: minimum 8, stored with a modern password hash. Exception for S-03: an administrator may set a shorter legacy password (6 or 7 characters) for an account so that an existing kiosk URL keeps working; such an account is flagged "weak password" in the admin list | V 6 / D | FU 2.1; 7 |
| kiosk URL login | bool | default false; per-user opt-in for the legacy kiosk login URL (S-03); forced off when the instance forbids it | D | 7 |
| `userKey` | string | per-user secret for device-facing management calls (1.2); generated as 18 hex characters; importable; regenerable | V role / I format / D regen | AD 2, FU 6, CW 5; C-21 |
| `name` | string, optional | display name <= 32 chars, shown on public boards; placeholder label when unset | V | FU 2.5, DF 1 |
| `prop` | array of strings | always an array (possibly empty); known values `co2member`, `co2admin` (P2) | V | FU 1 |
| `admin` | bool | default false; operator rights | V | FU 1, FU 12 |
| `paid` | bool | default false; manual flag set by an admin; gated monitors/notifications in the original | V | FU 8, FU 12 |
| `created`, `lastlogin` | ts | lastlogin optional | V | FU 12 |
| activation state | pending / active | activation token: 64 hex chars, valid 24 h | V 24 h / I token format | FU 2.2 |
| password-reset token | token + expiry | valid 24 h | V | FU 2.4 |
| quotas | integers | `maxCh`, `maxBd`, `maxNtf` per user; defaults in section 5; admin-editable. A channel's automatically created default board does not count toward `maxBd` (2.2) | V server-side quotas / D storage, exemption | FU 13, WB 6 |
| derived: `channels` | number | channel count (admin listing) | V | FU 12 |

Tomoshibi additions [D]: server-side sessions (section 7), an "instance owner" bootstrap admin, optional disabling of
open sign-up, optional operation without outgoing mail (admin-created accounts are active immediately).

### 2.2 Channel

| Field (JSON name) | Type | Constraints / default | In public shape | Tag | Evidence |
|---|---|---|---|---|---|
| `ch` | id | unique; below 2^31 (1.2); native ids from `ids.native_start`; admin may choose it at creation/import | yes | V / D import | AD 2, CW 5 |
| `readKey` | 16 hex | generated; importable (<= 17 bytes); regenerable | **no** | V | WB 4, FU 6 |
| `writeKey` | 16 hex | same | **no** | V | WB 4, FU 6 |
| `user` | id | owner uid | yes | V | WB 4 |
| `created`, `modified` | ts | modified = last settings change | yes | V | WB 4 |
| `lastpost` | ts | arrival time of the last accepted ingest; `1970-01-01T00:00:00.000Z` when never posted | yes | V / I epoch value | WB 4, PL 8.1, FU 8.3 |
| `charts` | number | count of charts referencing the channel | yes | V | WB 4 |
| `dataperday` | number | points accepted since 00:00 of the current day in the instance time zone (original: Asia/Tokyo), see 1.6; observed 1..1708 | yes | V | WB 4, FU 9; EV capture recount; C-16 |
| `d_ch` | bool | always `true`; meaning unknown; emitted for shape compatibility only | yes | V value / D | WB 4 |
| `chName` | string | <= 80 chars; default `""`; UI label falls back to a generic "channel <id>" | yes | V | FU 5, WB 4 |
| `chDesc` | string | <= 256 chars; default `""` | yes | V 256 documented / effective 80 in the last UI | FU 5; C-19 |
| `d1`..`d8` | object `{name, color}` | `name` <= 80 chars, default `""` (display falls back to `dN`; users put the unit in the name); `color` = string `"1"`..`"12"` palette index (Appendix A.1), default = field number. All eight objects are always emitted, also for a never-configured channel (C-33). | yes | V shape / D always | WB 4, FU 5, FC 2.3 |
| `public` | bool | default false. Legacy channel-level publication; in Tomoshibi it controls key-less API reads (1.7) and the legacy channel URL (4.12) | yes | V field / D role | WB 4, FU 5, DF 2.3 |
| `showlocation` | bool | legacy "show map on channel page"; default false | yes (always, A3) | V | WB 4 |
| `loc` | `[lng, lat]` numbers | channel location; `[0,0]` = unset | yes | V | WB 4, FU 5 |
| `photoid` | string | pasted image share link / embed code, or `""` (4.10) | yes | V | WB 4, FU 5 |
| `phototitle` | string | legacy caption | yes (always, A3) | V | WB 4 |
| `bd` | id | default board of the channel. Original: absent on a channel whose default board had not been created yet (a page-driven step). Tomoshibi: set at channel creation and import (lifecycle below); absent only after the owner deleted that board | yes | V field / D always set | WB 4, FU 4; EV Go fixture |
| `lastdata` | object | copy of the newest-arrived point: its d-fields, optional `loc`/`cmnt`, `created`, and `_id` (24 hex chars; Tomoshibi emits a synthetic stable 24-hex value). Absent when the channel has no data. | yes | V / D synthetic | WB 4, PL 8.1 |
| `devkeys` | array of strings | section 2.3 | no | V | FU 6 |
| `alive` | object | receive monitor, section 2.9; absent when not configured | owner only (the original also leaked it in the public shape: WB 4) | V / D hide | WB 4, FU 8.3 |
| `dmons` | array | data-monitor rules, section 2.9 | no | V | FU 8.2 |
| `thresh` | object `{dN: number}` | per-field on/off threshold for the timeline chart; default 0.5 when absent. The original had no UI to set it; Tomoshibi exposes it in channel settings. | yes | V read / D editable | FC 2.3, FC 9 |
| `prop` | array of strings | P2 flags (`co2map`) | yes | V | FU 9, SB 1.4 |
| `paid` | bool | seen on channels of a paying user; not emitted by Tomoshibi | - | V / D | WB 4 |
| `firstTime` | bool | legacy flag for auto-creating charts on first view | owner | V | FU 9, FU 10 |
| `createdZone` | string | `"auto"` (default), `"local"` or `"utc"`: zone of zone-less timestamps addressed to this channel (1.3 C5a); a Tomoshibi addition | owner only | D | 1.3 |
| internal | | daily counter + its date, last-accepted-ingest instant (interval timer), per-channel limit overrides, retention override, diagnostics counters | - | D | 1.6 |

Member order of emitted channel objects [D, constrained by 1.8]: `ch`, `readKey`, `writeKey` (owner shape only), `user`,
`created`, `modified`, `lastpost`, `charts`, `dataperday`, `d_ch`, `chName`, `chDesc`, `d1`..`d8`, `public`, `showlocation`, `loc`,
`photoid`, `phototitle`, `bd`, `thresh`, `prop`, `devkeys`, `alive`, `dmons`, `createdZone`, `lastdata`. (The original was schemaless and its key
order varied: WB 2.)

Channel lifecycle. Original [V] (FU 4, FC 3.5, DF 2.2; EV Go fixture): a channel is created with no parameters by its
owner; id and both keys are issued immediately; a freshly created channel object carries no `bd`. The default board was
created by the **channel-list page**, not by the create call: on the first click on the channel name the page posted a
new board for that channel and then stored its id in the channel (3.3); from 2022 the page did this right after
creating the channel (WB 8). Tomoshibi [D]: `POST /channels` (and the importer) creates the default board (2.6,
`firstTime` true) and links it through `bd` in the same transaction, so `bd` is present in the returned object. Default
boards are exempt from the `maxBd` quota, so the board quota can never make channel creation fail. If the owner later
deletes that board, `bd` is removed and the board is recreated on the next `POST /boards {name, ch}` or the next visit
to the channel (3.3, 4.4). Data sent to a new channel is charted without any configuration (4.5) [V]. Deleting a
channel deletes its data; charts that referenced it remain on boards and show a "no channel" state [D]. Channels are
private by default [V] (DF 2.3).

### 2.3 Device keys

- Per channel an ordered list `devkeys` of at most **4** strings, each 1..20 characters, no duplicates within the
  channel [V client limits] (FU 6). Tomoshibi additionally enforces uniqueness across all channels of the same user
  (the lookup in 1.8 needs it) [D].
- Purpose: one firmware image for many devices; the device presents its user key + its own id and receives channel
  id + write key [V] (FU 6, DF 2.2 item 13). One channel per device is the recommended practice [V] (DF 2.2).

### 2.4 Keys summary

| Key | Scope | Grants | Shown where | Tag |
|---|---|---|---|---|
| write key | channel | POST data (3 endpoints), PUT comment/hide | channel list (owner) | V (PL 9, FU 6) |
| read key | channel | GET data, GET channel properties (public shape) | channel list (owner). Original [V]: also embedded in chart objects served to viewers of a public board. Tomoshibi [D]: viewers receive a board-scoped view token instead (S-07) | V (WB 3, AD 2) / D |
| user key | user | DELETE data, getchannel, channel list; in the original also every management call | channel list and device-key page | V (FU 1, FU 4) |
| device key | channel | selects a channel in getchannel (not a secret by itself) | device-key page | V (FU 6) |

Keys are routinely committed to public repositories by users [V] (CW 5): Tomoshibi offers one-click regeneration of
each key and a warning that regeneration requires updating devices [D].

### 2.5 Data point

| Field | Type | Constraints | Tag | Evidence |
|---|---|---|---|---|
| channel | id | | | |
| `created` | ts (ms) | not unique; any instant from year 1 to 9999; index (channel, created desc) | V / D range | PL 8.1, SB 6 |
| sequence | monotonically increasing per insert | tie-break for equal `created` (R1, 1.9) | D | |
| `d1`..`d8` | double, nullable | sparse | V | AD 2.1 |
| `lat`, `lng` | double, nullable | both or neither; emitted as `loc` | V | AD 2.1 |
| `cmnt` | string, nullable | <= 64 code points | V | AD 1 |
| `hide` | tri-state (unset / false / true) | default unset; hidden points are excluded from every chart except the list, and from aggregation, but are returned by the API and exported | V semantics / D tri-state | AD 2.1, DF 2.5 item 38, FC 5 |
| received_at | ts | arrival instant (daily counter, retention, monitors) | D | 1.6 |

Retention [V history, D default]: the original deleted data older than 1 year (2016-11..2023-04) and then 4 months
for free / 1 year for paid users (from 2023-05-01) (AD 1.1, DF 7.3, CM 6). Tomoshibi default: keep forever;
`retention.days` (instance) and a per-channel override enable pruning by `created`, but points whose `created` is before
2000-01-01 (relative-time waveform captures) are pruned by `received_at` instead [D].

### 2.6 Board

| Field | Type | Constraints / default | Tag | Evidence |
|---|---|---|---|---|
| `id` | id | used in `/bd/board.html?id=<id>` | V | WB 2, FC 2.1 |
| `user` | id | owner | V | WB 2 |
| `ch` | id, optional | channel the board was auto-created for | V | WB 2 |
| `created` | ts | | V | WB 2 |
| `name` | string | <= 80; default label "board <id>" / for a default board "board of channel <ch>" (own wording); lists show the first 20 chars | V | FC 2.1, FU 4 |
| `desc` | string | <= 256; may contain newlines and URLs | V | FC 2.1, WB 2 |
| `public` | bool | default false | V | DF 2.6, FC 6 |
| `bgimage` | string | background image link/embed code or `""` | V | WB 2, FC 6 |
| `chartHeight` | integer | height of **every** tile on the board in grid units; default 3; observed 2..6; minimum 2 | V | WB 2, FC 3.2 |
| `charts` | number | derived count of charts (1..12 observed) | V | WB 2 |
| `firstTime` | bool | true until default charts were generated (4.5); owner responses only | V / I | FC 2.1, FC 3.5 |
| `photoid`, `loc` | string, `[lng,lat]` | copied from the board's channel; used by the gallery thumbnail | V present / I source | WB 2, FC 2.1 |
| `userName` | string | owner display name, denormalised | V | WB 2 |
| `score` | number | gallery ranking value (4.9) | V field / I meaning | WB 2; C-20 |

### 2.7 Chart (board tile)

| Field | Type as returned | Meaning / default | Tag | Evidence |
|---|---|---|---|---|
| `id`, `user`, `bd`, `ch` | id strings | chart, owner, board, source channel (a board may mix channels of the same owner) | V | WB 3, FC 2.2 |
| `readKey` | 16 hex | not stored on the chart; **injected by the server** into every chart object it returns, which is how anonymous viewers of a public board read data of otherwise private channels. Original [V]: the channel's real read key. Tomoshibi [D]: the real key only for the owner; for everyone else a board-scoped view token of the same format (S-07, 1.7) | V / D | WB 3, FC 2.2 |
| `infotype` | `"data"` / `"loc"` / `"photo"` | tile kind; immutable after creation | V | FC 2.2, FC 3.4 |
| `type` | string | for `data`: `line`, `smooth`, `column`, `stackedcolumn`, `scatter`, `map`, `timeline`, `gauge`, `bar`, `list`, `state`, `boxplot` (`number` existed as an unfinished type); changeable later | V | FC 2.2, FC 3.4 |
| `name` | string | <= 32 chars; may be `""` (label falls back to "chart <id>"); headers show 20 chars | V | FC 2.2 |
| `left`, `top` | integers >= 0 | grid position; `left` 0..10 | V | WB 3 |
| `width` | integer | 2..12 grid columns; no per-chart height | V | WB 3, FC 2.2 |
| `d1`..`d8` | `"none"` / `"0"` / `"1"` strings, or absent (= none) | `"0"` = shown / left axis / scatter x; `"1"` = right axis / scatter y | V | WB 3, FC 2.2 |
| `n` | number | points to load; default 300; observed 1..6000 | V | WB 3, FC 2.2 |
| `datepick` | bool | date mode (one calendar day, date picker) instead of last-n | V | WB 3 |
| `calc` | `"none"` / `"average"` / `"sum"` | aggregation function | V | WB 3, FC 2.2 |
| `calcrange` | `"none"` or number 10/15/20/30/60 | bucket minutes | V | WB 3 |
| `v0Min`, `v0Max`, `v1Min`, `v1Max` | number or `""` | axis bounds; `""` = automatic | V | WB 3 |
| `v0log`, `v1log` | bool | log scale | V | WB 3 |
| `GMin`,`GMax`,`YMin`,`YMax`,`RMin`,`RMax` | number, `""` or null | gauge zones in percent of the gauge range | V | FC 2.2, DF 2.5 item 36 |
| `opacity` | `""` or numeric string `"0.0"`..`"1.0"` | tile background alpha | V | WB 3, FC 2.2 |
| `zindex` | `""` or integer string | stacking order (CSS z-index = 10 + value) | V | WB 3, FC 2.2 |
| `size` | `"m"` / `"l"` | legacy pre-board chart size; ignored | V | WB 3 |
| `created` | ts | | V | WB 3 |

Stored chart objects are supersets accumulated over edits (changing the type does not delete options of the old type);
numeric inputs come back as numbers when filled and `""` when blank; `d1..d8`, `opacity`, `zindex` stay strings. A
reimplementation (and its importer) must accept `""`, `null`, numbers, numeric strings and absent members interchangeably. [V] (WB 3, FC 2.2)

### 2.8 Notification target

| Field | Type | Constraints | Tag | Evidence |
|---|---|---|---|---|
| `id` | id | | V | FU 8.1 |
| `name` | string, optional | <= 32, unique among the user's targets; label falls back to "notification <id>" | V | FU 8.1 |
| `service` | string | original: `"LINE"` (LINE Notify token) or `"slack"` (Incoming Webhook URL containing `https://hooks.slack.com`); immutable after creation | V | FU 8.1, DF 2.8 |
| `param` | string | token or URL; original cut at 128 chars; Tomoshibi allows 2048 | V / D | FU 8.1 |

LINE Notify ended on 2025-03-31 (EV closing notice; FU 8.1, DF 14) => `"LINE"` targets cannot work. Tomoshibi services [D]:
`slack` (kept), `webhook` (generic JSON POST; also covers Discord/Teams-style hooks), `email` (when SMTP is configured),
`line` (LINE Messaging API push with channel access token + recipient id). Imported `"LINE"` targets are kept but marked
unusable with an explanation.

### 2.9 Monitors (stored on the channel)

Receive monitor `alive` [V] (FU 8.3, WB 4): `{alive: <minutes>, notify: <target id or "">, active: bool, notified: bool}`.
Original choices for minutes: 15, 20, 30, 45, 60, 180, 360, 720, 1440; Tomoshibi accepts any integer 1..10080 [D].
Stored objects show `alive` as a JSON number, while the original form sent it as a string [V] (WB 4, FU 8.3).

Input typing for both monitors [D]: `alive`, `num`, `val1`, `val2` and `index` are accepted as JSON numbers or as numeric
strings and are stored and returned as JSON **numbers**; `notify` is accepted as a number, a digit string or `""` and is
stored and returned as an id **string** (or `""`); `active` and `notified` accept booleans and the strings
`"true"`/`"false"` and are returned as booleans. A blank or missing `val2` is stored as 0 when the condition does not use it
(the original form sent 0); otherwise a non-numeric value where a number is required => 400.

Data monitor `dmons` [V] (FU 8.2; EV frontend): array of rule objects (the original UI only ever used element 0)
`{field: "d1".."d8", num: 1..10, calc: "avg"|"min"|"max"|"sum", eval: "lt"|"gt"|"le"|"ge"|"eq"|"ne"|"in"|"out", val1: number, val2: number, notify: <id or "">, active: bool, notified: bool}`.
The `calc` token is `avg` (not `average`, which is the chart-aggregation token) [V] (EV frontend; C-23). Tomoshibi allows several rules per channel [D].

Semantics are in 4.11.

### 2.10 Operator message (P2)

`{id: number, created: ts, msg: string (original: raw HTML), to: string (admin view), read: number (admin view: users who dismissed it)}`;
per-user dismissal state [V fields / I dismissal] (FU 2.6, WB 6). Tomoshibi stores plain text/Markdown and sanitises on output [D] (7).

### 2.11 Import/export requirements [D]

An admin-only import (CLI and UI) accepts, per channel: chosen `ch`, `writeKey`, `readKey`, owner, settings; per user:
`userKey` (and optionally the legacy `uid`); device keys; per board: a chosen board `id`, and per chart a chosen chart
`id` (so that published `/bd/board.html?id=N` links, single-tile links `/bd/chart.html?bd=N&chart=M` and kiosk start pages
keep working); and data from the original CSV export format (4.8) so users can restore their own backups. Importing a
channel also creates its default board when none is imported for it (2.2). When a legacy board carrying `ch` is imported
later for a channel whose default board was auto-created (the likely order: channel first, board number found
later), the imported board becomes the channel's default board (`bd` is repointed), and the auto-created board is
deleted if it is still untouched (no manual edits) or kept as an ordinary board otherwise.

Id rule (C-34): natively allocated ids start at `ids.native_start` (default 1,000,000; 1.2), so the whole range below
it stays free for imports for the lifetime of the instance - a user who migrates a year after the instance went live
still gets the original channel, board and chart numbers. An import may also name an unused id at or above
`ids.native_start` (moving between Tomoshibi instances); the native allocators skip ids taken that way. An id that is
already in use is a conflict: the import of that object is rejected with a clear message, never renumbered silently.
Lowering `ids.native_start` below the default is discouraged in the guide. This is what makes "no reflash" possible (0.1).

---

## 3. Management API as used by the original web UI

**Source of this section.** The call inventory below (methods, paths, bodies) was compiled by the specification team
from the publicly served frontend pages and from archived API responses (see "Provenance" in the Conventions). None of
these calls is used by any known device or third-party client except the class-K rows, which are specified in
section 1 from libraries and documentation. Shipping class-R calls under the original paths and shapes is therefore a
convenience, not a compatibility requirement, and is part of the owner's clean-room review (C-35); if the review goes
against it, Tomoshibi keeps the behaviour and renames the resource API freely.

**Original convention** [V] (AD 5, FU 1, FC 1): no cookie or server session. Login returned the user object; the
browser kept it in per-tab storage and sent `userKey` as a query parameter on GET/DELETE and as a JSON body member on
POST/PUT. Bodies `application/json`. Trailing-slash and slash-less forms were both used (`/channels` vs `/channels/`,
`/msgs` vs `/msgs/`). Only status 416 was ever inspected specifically; any other non-2xx was "failure". Calls that
expected JSON treat an empty 200 body as failure (FU 14). Unauthenticated list calls returned 403 `Forbidden` (WB 2, WB 4, WB 6).

**Compatibility classes** used below [D]:

- **K** = keep exactly (device/script-facing; specified normatively in section 1).
- **R** = reuse the shape: not needed by any known third-party client, but Tomoshibi implements the same paths and JSON
  shapes as its own resource API so that tools, importers and public-board links line up. Authentication for R calls:
  the Tomoshibi session (cookie) **or**, optionally, `userKey` in an `Authorization: Bearer` header or JSON body; the
  original `?userKey=` query form is accepted only when `compat.userkey_in_query` is on (default off for R, always on for K). See section 7.
- **X** = documented original behaviour that must NOT be implemented as-is (security); the compatible alternative is in section 7.
- **P2** = optional legacy.

Unless noted, success is 200 with a JSON body, auth failure 403, unknown object 404, and partial PUT bodies are
**merged** into the stored object, never replacing it [I merge] (FC 3.2).

**Evidence tags for the tables of 3.1-3.5.** Method, path and request body of every row are [V] as calls made by the
original browser pages or libraries (cited per row). Response shapes are [V] only where an archived capture exists
(`GET /boards/<id>`, `GET /boards/?type=open`, `GET /charts/?bd=`, `GET /channels/<ch>`, the 403 replies of unauthenticated list calls,
and the 416 handling in client code); every other response shape is [I] from how the pages consumed it. Class
assignments, anything introduced by "Tomoshibi", the 403/404 mapping for failures the original never distinguished, and the authentication rules for R calls are [D].

### 3.1 Channels

| Class | Call | Body / query | Response / notes | Evidence |
|---|---|---|---|---|
| K | GET `/channels/?userKey=` ; `&devKey=[&level=1]` | | section 1.8 | PL 8.1, FU 14 |
| K | GET `/channels/<ch>?readKey=|userKey=` | | section 1.8 | FU 14 |
| K | DELETE `/channels/<ch>/data?userKey=` | | section 1.10 | FU 4 |
| K | PUT `/channels/<ch>/data` | `{writeKey, created, cmnt|hide}` | section 1.9 (the original UI itself used the write key here) | FC 5 |
| R | POST `/channels` | `{userKey}` | new channel object (owner shape). Tomoshibi: the default board is created and linked in the same call, so the object carries `bd` (2.2). Quota reached: **416** + `{"maxCh": <n>}`; the board quota never fails this call | FU 4, AD 5.1 |
| R | PUT `/channels/<ch>` | any of `chName`, `chDesc`, `loc:[lng,lat]`, `photoid`, `d1..d8:{name,color}` (settings form sends all eight); or `{devkeys:[...]}` (whole array replaced); or `{bd:<boardId>}`; Tomoshibi adds `public`, `thresh`, `createdZone` (`"auto"`, `"local"`, `"utc"`: the zone of zone-less timestamps, 1.3 C5a; owner shape only) | 200; body was unused by the original; Tomoshibi returns the channel | FU 5, FU 6, FU 14 |
| R | DELETE `/channels/<ch>` | | deletes channel and its data | FU 4 |
| P2 | PUT `/channels/<ch>/prop` | `{userKey, co2map: bool}` | toggles a `prop` flag | FU 12, SB 1.4 |
| P2 | GET `/channels/?prop=co2map` (no auth); `?userKey=&prop=co2map`; `?userKey=&uid=<uid>` | | public list of flagged channels **including their read keys**; member view; admin view of another user's channels | FU 12, SB 1.4, WB 4 |

### 3.2 Users and session

| Class | Call | Body / query | Response / notes | Evidence |
|---|---|---|---|---|
| X | GET `/user?email=&password=` | credentials in the query string | user object `{uid, userKey, email, name?, prop[], admin?, paid?}`; any failure = generic "wrong e-mail or password" | FU 2.3, AD 5.2 |
| R (changed) | POST `/user` | `{email, password}` - the original page sent both values **URL-encoded inside the JSON** (`@` as `%40`); Tomoshibi takes both as plain JSON strings | sign-up; sends an activation mail (link valid 24 h); any failure was shown as "already registered" | FU 2.1 |
| R | PUT `/user` | `{token}` | activates the account | FU 2.2 |
| R (changed) | POST `/user/password` | `{email}` (URL-encoded in the original; plain in Tomoshibi) | sends a reset mail; the original revealed whether the address exists | FU 2.4 |
| R (changed) | PUT `/user/password` | `{token, password}` (password URL-encoded in the original; plain in Tomoshibi) | sets a new password (token valid 24 h) | FU 2.4 |
| R | PUT `/user/prop/<uid>` | `{name}` (<= 32); admin: `{paid: bool}` or `{prop: [..]}` | **full user object** (the original UI replaced its session object with the response) | FU 2.5, FU 12 |
| R | GET `/userProps?uid=` (2017 name: `/user/prop?uid=`) | none (public) | `{name?}` | FU 2.5, WB 6 |
| R (admin) | GET `/users?page=<n>[&prop=<p>]` | admin | `{users:[{email, uid, userKey, created, lastlogin?, channels, paid?, prop[]}], pagination:{page, per_page, total_count}}`; Tomoshibi omits `userKey` from listings | FU 12 |
| R (admin) | GET `/user/prop?email=<pattern>` ; `?paid=true` | admin | array of users (the original took a regular expression; Tomoshibi takes a plain substring) | FU 12; 7 |
| P2 | GET `/msgs` ; GET `/msgs?type=all` (admin) | | array `[{id, created, msg}]` (must be `[]` when empty, never an error); admin rows add `to`, `read` | FU 2.6, WB 6 |
| P2 | PUT `/msgs/` | `{msgIds:[n,...]}` | dismisses messages for the calling user; returns the remaining list | FU 2.6 |
| P2 (admin) | POST `/msgs` `{to, msg}` ; DELETE `/msgs/<id>` | | create / delete an operator message (`to` was free text; Tomoshibi: `"all"` or a uid) | FU 2.6 |

No percent-decoding of credentials [D]: e-mail and password are taken literally from the JSON body. The original
page's encode-inside-JSON convention is not reproduced, because no known client other than the original pages used
these calls, no password hashes can be imported from the original, and decoding would corrupt passwords that
legitimately contain a percent sequence. Tomoshibi's own pages send plain values.

### 3.3 Boards

| Class | Call | Body / query | Response / notes | Evidence |
|---|---|---|---|---|
| R | GET `/boards/?type=my` | owner | array of own boards (owner fields incl. `firstTime`); 403 without auth | FC 8, WB 2 |
| R | GET `/boards/?type=open&page=<p>` | none | `{"pagination":{"page":p,"per_page":16,"total_count":N},"boards":[{id,user,ch?,created,name,desc,photoid,userName}]}` ordered by `score` descending | WB 2, FC 6 |
| R | GET `/boards/<id>` | none for a public board; owner auth for a private one | board object (2.6). Private board without owner auth: non-2xx (Tomoshibi: 403); unknown: 404 | WB 2, FC 3.1 |
| R | POST `/boards` | `{}` or `{name, ch}` | new board; with `ch` it is that channel's default board (`firstTime` true). Tomoshibi: with `ch` the call is **idempotent** - if the channel already has a default board, that board is returned unchanged with 200 and nothing is created; otherwise the board is created and linked (no separate `PUT /channels/<ch> {bd}` needed, though that call stays accepted for a board of the same owner). Quota: **416** + `{"maxBd": n}` (default boards are exempt) | FU 4, FC 6 |
| R | PUT `/boards/<id>` | `{name, desc, public, bgimage}` or `{chartHeight}` | full board JSON | FC 3.2, FC 6 |
| R | DELETE `/boards/<id>` | | deletes the board and its charts; channels and data are untouched | FC 6 |

### 3.4 Charts

| Class | Call | Body / query | Response / notes | Evidence |
|---|---|---|---|---|
| R | GET `/charts/?bd=<id>` | none for a public board | bare array of chart objects (2.7) **sorted by chart id ascending**, each with a `readKey` member injected (original: the channel's real read key; Tomoshibi: real key for the owner, view token otherwise, S-07); length equals `board.charts` | WB 3 |
| P2 | GET `/charts/?ch=<ch>` | legacy channel page | charts bound to a channel | FU 10 |
| R | GET `/charts/<id>` | as board | chart | FC 8 |
| R | POST `/charts/` | `{bd, infotype, left, top, width, ch, name, opacity, zindex, type, n, datepick, calc, calcrange, v0Min, v0Max, v0log, v1Min, v1Max, v1log, d1..d8, GMin..RMax}`; legacy `{user, ch, dN:"0"}` | chart; quota: **416** + `{"maxCharts": n}` | FC 3.3, FC 8 |
| R | PUT `/charts/<id>` | full settings, or the partial `{bd, ch, infotype, left, top, width}` sent after drag/resize | chart (merged) | FC 3.2 |
| R | DELETE `/charts/<id>` | | 200 | FC 3.3 |

### 3.5 Monitors and notification targets

| Class | Call | Body / query | Response / notes | Evidence |
|---|---|---|---|---|
| R | PUT `/alives/<ch>` | `{notify, alive, active:false, notified:false}` (create/modify) or `{active, notified:false}` (switch); input typing per 2.9 (`alive` arrives as a string from the original form) | JSON; a 2020 version had GET `/alives/` before the config moved into the channel object | FU 8.3, WB 6 |
| R | DELETE `/alives/<ch>` | | removes the monitor | FU 8.3 |
| R | PUT `/dmon/<ch>` | `{index: -1 (add) or i (modify), field, num, calc, eval, val1, val2, notify, active:false, notified:false}` or `{index, active, notified:false}`; an empty `val2` arrived as 0; input typing per 2.9 | JSON | FU 8.2 |
| R | DELETE `/dmon/<ch>?index=<i>` | | removes rule i | FU 8.2 |
| R | GET `/notify/` | | array `[{id, name?, service, param}]` | FU 8.1 |
| R | POST `/notify/` | `{service, param[, name]}` | target; quota: **416** + `{"maxNtf": n}` | FU 8.1 |
| R | PUT `/notify/<id>` | `{service, param, name}` (service immutable) | target | FU 8.1 |
| R | DELETE `/notify/<id>` | | 200 | FU 8.1 |
| R | POST `/notify/<id>` | `{message}` | sends a test notification; JSON result describing the outcome; failure => non-2xx | FU 8.1 |

### 3.6 Quota errors [V] (FU 4, FU 8.1, FC 3.3, WB 6)

HTTP **416** with `Content-Type: application/json` and a one-member body naming the limit that was hit:
`{"maxCh":n}`, `{"maxBd":n}`, `{"maxCharts":n}`, `{"maxNtf":n}`. The server is authoritative; UI constants are only hints.

### 3.7 Other legacy endpoints (P2)

- socket.io on port 4002 (2017-01 only): the page announced its channel id and the server pushed a "refresh" event on
  new data; replaced by polling in 2017-07. Not to be reproduced; Tomoshibi may push updates over SSE/WebSocket for its
  own UI. [V] (WB 6, FU 10)
- CO2 "ventilation map" sub-site (2022): a public map of channels flagged `co2map`, member/admin lists by `prop`. Out of
  scope for the first release; if ever built, it must not expose read keys in an unauthenticated list. [V / D] (FU 12, SB 1.4, DF 2.9)

---

## 4. UI behaviour (P1)

This section defines *what the user can do and what is drawn*, in library-neutral terms. The original was a set of
static pages with jQuery, Bootstrap 4, Google Charts (line/column/scatter/timeline/gauge/table) and Leaflet with
OpenStreetMap tiles [V] (FC 1, FU 0, DF 2.4 item 21). Tomoshibi constraints [D]:

- **Charts must render with assets served by the instance itself** (Google Charts may only be loaded from Google's
  servers, which breaks offline/on-prem installs). The semantics below must therefore be implemented on a self-hostable
  chart library; pixel equality with the original is not a goal.
- **Maps**: Leaflet-style slippy map; the tile URL template, attribution and max zoom are instance settings (default:
  OpenStreetMap standard tiles); a "no map tiles" mode must degrade gracefully (markers on a blank canvas / plain
  coordinates) for sites without internet.
- The behaviour described is that of the final frontend (the archived versions and their dates are inventoried in WB 7; the last files equal the live copies).
- Sections 4.5-4.7 (and the page details of 4.9-4.11) come from the specification team's reading of the publicly served
  frontend (see "Provenance"). What is normative there is the **meaning of stored fields and the user-visible feature**
  (what a tile shows, which options exist). Pixel values, timer constants, cut-off lengths and quirks are marked (REF):
  they describe the original and are not requirements; Tomoshibi's own choice follows each mark. [D] (C-35)
- All UI strings, icons, CSS and layout are original work; Japanese is the default UI language, English second.
- The original showed its own name as a text logo inside every chart [V] (DF 2.4 item 20); Tomoshibi does not reproduce it.

### 4.1 URL shapes to preserve [V usage / D rule] (CW 2.7, SB 1.4, DF 2.6, CM 8)

Published links and kiosk configurations use these paths; each must resolve (directly or by a same-origin redirect that
keeps the query string):

| Original path | Target |
|---|---|
| `/bd/board.html?id=<boardId>` | board page (4.5) - the most widely published link form |
| `/bd/chart.html?bd=<boardId>&chart=<chartId>` with optional `n=` or `date=`, and `skip=` | stand-alone view of that single tile with the given count/date/skip (the original board page loaded every tile from such a URL; about 130 of them were crawled and archived as stand-alone pages, so users plausibly bookmarked or framed them). Access as for the board: public board, owner session or kiosk link; otherwise the "private" message |
| `/bd/map.html?bd=&chart=`, `/bd/location.html?bd=&chart=`, `/bd/photo.html?bd=&chart=`, `/bd/number.html?bd=&chart=` | the same stand-alone single-tile view for map, location, photo and number tiles |
| `/bd/openBoard.html` | public gallery (4.9) |
| `/ch/publicChannels.html` | public gallery (4.9); this was the 2016-2020 public channel directory, replaced by the board gallery |
| `/bd/boards.html`, `/bd/bdSetting.html?id=` | own board list, board settings |
| `/ch/channels.html`, `/ch/chSetting.html?id=`, `/ch/devKey.html` | channel list, channel settings, device keys |
| `/ch/channel.html?id=<ch>` with optional `private=true` | legacy channel page: redirect to the channel's default board if the viewer may see it (4.12) |
| `/ch/alive.html`, `/ch/dmon.html`, `/ntf/notify.html` | receive monitor, data monitor, notification targets |
| `/usr/login.html` with optional `boardId=<id>` **or** `board=<id>` | login page; after login the user lands on that board. Both parameter names are accepted because the original board page sent anonymous visitors to the login page with `board=` while the login page itself read `boardId` (so the return trip did not work in the original). Kiosk form with credentials: section 7, S-03 |
| `/usr/signup.html`, `/usr/mailsent.html`, `/usr/forget.html`, `/usr/reset.html?t=`, `/usr/activate.html?t=`, `/usr/update.html`, `/usr/msgs.html`, `/usr/logout.html` | account pages; `mailsent.html` shows the "mail sent" notice, or the login page when no sign-up is pending |

Framing of single-tile pages [D]: instance setting `ui.tile_framing` = `public` (default: single-tile pages of **public**
boards may be shown inside a frame on any site; everything else forbids cross-origin framing) or `same-origin`. The
original documented no embed feature (FC 7.2); this only keeps plausible existing uses working. Evidence for the rows
added in revision 2: FC 3.1, FC 3.2, FC 7.2, FU 2.1, FU 2.3, DF 2.3 item 17; EV capture recount.

### 4.2 Navigation [V] (FU 3, DF 13)

- Logged out: public boards, login, sign-up. Logged in: channel list, data monitor, notification targets, board list,
  public boards, then one entry per own board; an unread-message badge; a user menu (profile, logout). The header shows
  the display name or, if unset, the e-mail.
- Links to documentation (Tomoshibi: its own guide) replace the original's blog/tutorial/reference menus. [D]

### 4.3 Accounts [V flows] (FU 2, DF 2.1)

1. **Sign-up**: e-mail, password twice. Validation order: e-mail present, e-mail syntax, password present, both equal,
   minimum length. On success a mail with an activation link is sent and a "mail sent, link valid 24 hours" page shown.
2. **Activation**: opening the link (token in `t`) activates the account; failure text covers wrong token and expiry.
3. **Login**: e-mail + password; any failure gives one generic message; already-logged-in users go to the channel
   list; after login the user lands on the channel list, or on the board named by `boardId` (or `board`, 4.1) when given.
4. **Password reset**: request by e-mail, mail with link (24 h), new password twice.
5. **Profile**: the only editable field in the original was the display name (<= 32). Tomoshibi adds password change,
   e-mail change (re-verified), user-key regeneration, the "allow kiosk login by URL" switch (off by default; S-03) and
   account deletion. [D]
6. **Logout**. The original session lived in per-tab storage (closing the tab logged out); Tomoshibi uses a normal
   session cookie (section 7). [V / D]
7. Sign-up mails not arriving was a recurring user problem [V] (CM 8): instances without SMTP must still be usable
   (admin creates/activates accounts; first-run wizard creates the owner). [D]
8. The original terms allowed deleting accounts unused for 365 days [V] (AD 1, DF 2.1); Tomoshibi never deletes accounts automatically. [D]

### 4.4 Channel pages

**Channel list ("My channels")** [V] (FU 4, DF 13, DF 2.2):
- Shows the user's **user key** at the top, and a table: channel name (link), channel id, read key, write key, CSV
  download action, delete-data action, and a per-row menu (change settings, delete channel). Keys are shown in clear
  text (Tomoshibi: masked with reveal/copy buttons [D]). Row order: as returned by the server.
- Display name = `chName` cut to 20 chars, else a generic "channel <id>" label.
- "Create channel": no questions asked; the new row appears with id and keys. At the quota a message states the maximum (from the 416 body).
- Clicking the channel name opens its default board. In the original the page created and linked that board at this
  moment if it did not exist yet; in Tomoshibi the board normally exists since channel creation (2.2) and this path only
  recreates a default board the owner had deleted.
- Delete data and delete channel each ask for confirmation and are irreversible. Since 2020-07 these actions live on
  the list page, not on the channel page [V] (AD 1.1).
- A link leads to the device-key page.
- Admin-only in Tomoshibi: "create channel with id/keys" (import) [D].

**Channel settings** [V] (FU 5, DF 2.2 item 7): channel name; description; for each of data 1..8 a name and a colour
picker (12-colour palette, A.1); latitude/longitude number inputs plus a map ((REF) default centre Tokyo Station, zoom 12; Tomoshibi: instance-configurable default centre [D];
click places a marker and fills the inputs; the marker is draggable; with no stored location the browser's geolocation
centres the map); photo link/embed code (4.10). Blank location is stored as `[0,0]`. Tomoshibi adds: public flag
(key-less API read), per-field timeline threshold, key regeneration, "zone of zone-less timestamps" (automatic / instance
time zone / UTC; 1.3 C5a, with a one-line explanation of when a device needs UTC), per-channel limit overrides (admin). [D]
Field colours belong to the channel and are used consistently by every chart [V] (DF 2.2 item 8). Field names replace
`d1`..`d8` in chart dialogs, legends, axis titles, map popups, list headers and the CSV header [V] (DF 2.2 item 9).

**Device keys** [V] (FU 6, DF 13): shows the user key; table of channels with their device keys; add (dialog, max 20
characters) and delete (confirmation); maximum 4 per channel; duplicates rejected.

### 4.5 Board page

**Access** [V] (FC 3.1): owner view if the logged-in user owns the board; otherwise the board is shown read-only if it is
public; otherwise a "does not exist or is private" message. Anonymous visitors are then sent to the login page with the
board id (4.1 lists the accepted parameter names) so that they return to the board after login [D: Tomoshibi makes the
return trip work]. Page title = board name. The description is available from an
info control. The owner sees "add chart" and a link to board settings. A set background image covers the page width.

**Grid layout** [V semantics of the stored fields] (FC 3.2, WB 8, DF 2.6):
- 12 columns; square cells: cell size G = chart-area width / 12, rows are G high. This is what gives `left`, `top`,
  `width` and `chartHeight` of imported boards their meaning and is normative.
- A tile occupies x = `left`*G, y = `top`*G, width `width`*G, height `board.chartHeight`*G. **Height is one value per
  board**; width and position are per tile. (REF: the original left a 4-pixel margin around each tile and rounded G down
  to whole pixels; Tomoshibi chooses its own gap and rounding [D].)
- Tiles may overlap; there is no collision avoidance or packing; stacking follows `zindex`; tile background alpha follows `opacity`
  (meant for placing values over a floor-plan background) [V] (DF 2.4 item 29).
- Owner on a wide screen: drag a tile by its header (snaps to the grid, confined to the area) -> position saved;
  resize from the bottom-right corner (snaps, minimum 2 x 2 cells) -> the tile's width is saved **and the new height
  becomes the board's `chartHeight`, changing every tile**.
- Narrow screens: one column of full-width tiles, no editing. Tomoshibi [D]: all tiles are shown, ordered by
  (`top`, `left`) ascending, below a breakpoint of its own choosing. (REF: the original switched below about 430 px of
  chart-area width, sorted by the key `top`*6 + `left` - not the same as (`top`, `left`) when `left` > 5 - and showed
  only the first 6 tiles.)
- Maximum 12 tiles per board (server quota, 416). [V] (DF 2.6 item 42)

**Tile chrome** [V] (FC 3.2, DF 13): title (first 20 chars of the chart name); owner menu (change settings, delete with
confirmation). Viewer-side controls, **not persisted**, available to anonymous viewers too:
- date-mode charts: a date picker (default today in the viewer's local date; week starts Monday);
- count-mode charts: "<" [n] ">" - "<" moves to older data by adding n to `skip`, ">" moves back (not below 0), editing
  n resets `skip` to 0.
Tiles are isolated from each other (the original used one frame per tile with the URL shape
`/bd/chart.html?bd=&chart=` plus `n=` or `date=` and `skip=`; these URLs stay resolvable as stand-alone views, 4.1);
Tomoshibi need not use frames, but one failing tile must not break the board. [V / D]

**Add / edit / delete** [V] (FC 3.3, FC 3.4): "add chart" shows a placeholder tile (REF: 4 x 2 cells at the origin;
Tomoshibi may place it in the first free area [D]) that can
be moved/resized before the settings dialog is opened; on save the chart is created at that place and the board height
is set from the placeholder. The dialog has common fields - name (<= 32), channel (one of the owner's channels, shown as
"name (channel id)"), opacity (0.0..1.0), z-index - and three kinds chosen at creation and fixed afterwards:
**channel data**, **location**, **photo**. Location requires the channel to have a location; photo requires a photo link.

**First-time default charts** [V] (FC 3.5, DF 2.2 item 5): when the owner first opens a channel's default board and the
channel has data, one line chart per field present in the newest point is created, that field on the left axis, and
`firstTime` is cleared. (REF: the original placed three tiles per row (width 4), rows 3 units apart, n = 300,
`chartHeight` = 3; Tomoshibi uses the same simple layout as its own default [D] and may change it.) Tomoshibi performs this
server-side at first data arrival or first view, whichever comes first, so that "send data and a graph appears" holds
even before the owner opens the page. [D] This zero-configuration behaviour is the feature users value most (CM 0, CM 5).

### 4.6 Data loading and refresh (FC 4, FU 11, WB 5, WB 8)

Wire facts [V] (observable in archived request URLs and the read API, independent of the frontend code):
- Initial load: count mode `n=<N>` with optional `skip=<S>` (N from the viewer control, else `chart.n`); date mode
  `date=<YYYY-MM-DD>`.
- The response (newest first) is reversed to oldest-first for drawing.
- Incremental requests use `start` and `end` as full ISO UTC strings with milliseconds and `Z`; the server must make such
  small range reads and `n=1` polls cheap (Appendix E).

Tomoshibi requirements [D]:
- A tile showing current data (date = today, or skip = 0) updates within about one second of data arrival when server
  push (SSE/WebSocket) is available. Tiles showing past data do not refresh.
- Without push the tile polls incrementally (rows newer than the newest held row), appends the new rows and trims the
  window to N. Polling schedule of Tomoshibi's own design: estimate the sender's period as the median of the recent
  arrival intervals; poll shortly after the next expected arrival; bound the wait to `ui.poll_min_s`..`ui.poll_max_s`
  (defaults 5 and 300); use `ui.poll_max_s` when there is no estimate. Implementers may refine this freely.
- Gauge, current-value bar and number tiles need only the newest few points.
- A hidden browser tab stops its timers/stream and reloads the tile when it becomes visible again.
- The read API must remain pollable by third-party viewers exactly as in 1.7.

(REF) The original polled adaptively: it estimated a period from the arrival times of the last few points and scheduled
the next request just after the next expected arrival; for channels that were empty, irregular or stale it fell back
to a slow poll of a few minutes, and polled every few seconds right after a fresh point; gauge and bar tiles loaded
three points. History [V] (WB 8): the slow fallback was 60 s until 2020-10; in 2017-2019 the page polled `lastpost`
every 3 s. None of these constants is a requirement.

### 4.7 Chart types and options

Type list (12, in the original select order) [V] (FC 3.4, DF 2.5; types exercised by official samples: SB 5): line, smooth line, column (time series), stacked
column, scatter, map, operating state (`timeline`), meter (`gauge`), bar of current value (`bar`), list, state display
(`state`), box plot (`boxplot`, beta). `number` existed only as an unfinished stub [V] (FC 5); Tomoshibi implements it as
a big-number tile showing the latest value of each selected field [D].

**Options per type** [V] (FC 3.4):

| Type(s) | Field selector per d1..d8 | Other options |
|---|---|---|
| line, smooth, column, stackedcolumn | not shown / left axis / right axis | left and right axis min, max, log; count n (blank = 300); date mode; aggregation = (10/15/20/30/60 min) x (average/sum) |
| scatter | not shown / x axis / y axis (exactly one x and one y) | x and y min, max, log; n; date mode; aggregation |
| map, timeline, state | not shown / shown | n; date mode |
| gauge | not shown / shown | min, max (default 0..100); green, yellow, red zone each as min% and max% |
| bar | not shown / shown | min, max |
| list | none (always all eight fields) | n; date mode |
| boxplot | none (fixed d1..d5) | min, max; n; date mode |

Validation [V] (FC 3.4): at least one field (except list/boxplot); max > min when both are given (only one may be
given); a log axis requires min/max >= 0; a zone needs both ends with max > min; date mode disables n; n is limited to
1..`read.max_rows` in Tomoshibi (the 2017 docs said 6000 while the API returned at most 3000: C-11).

**Common rendering rules** [V] (FC 5, DF 2.4):
- Points with `hide` = true are skipped everywhere except in the list. Rows having none of the selected fields are skipped.
- Time axis in the viewer's local time; the original labelled it HH:mm:ss; Tomoshibi adds the date when the span
  exceeds one day [D]. Legend below the plot; series colour = the channel's field colour; axis title = comma-joined
  names of the fields on that axis; automatic "nice" range unless min/max are given; optional log scale.
- A point carrying a comment gets an annotation marker on the lowest-numbered displayed series with the comment as
  hover text (placement changed 2021-09-15 from "near the time axis"; marker glyph is not contractual) (DF 2.4 item 30, FC 5).
- Date mode shows the chosen date; count is ignored.

**Aggregation** (line, smooth, column, stackedcolumn, scatter; active only when both function and bucket are set) [V] (FC 5, DF 2.4 item 26):
computed in the browser over the fetched rows; bucket = viewer-local calendar date + hour + floor(minute / range) * range
(clock-aligned); value = sum, or average; hidden rows excluded; comments are not shown on aggregated charts.
(REF) Original quirk: the average divided by the number of rows in the bucket even if some lacked the field; Tomoshibi divides
by the number of rows that have the field [D]. Aggregation may be computed server-side as long as results match. [D]

| Type | Semantics | Tag | Evidence |
|---|---|---|---|
| line / smooth | time series polyline; `smooth` uses curve interpolation | V | FC 5 |
| column / stackedcolumn | vertical bars over time; stacked variant stacks the selected fields | V | FC 5 |
| scatter | x = the field marked x (`"0"`), y = the field marked y (`"1"`); `v0*` options apply to x, `v1*` to y; no legend; tooltip = local timestamp + all "name: value" pairs; comments not shown | V | FC 5, DF 2.5 item 32 |
| timeline (operating state) | one row per selected field; a bar starts at the first sample >= threshold and ends at the next sample < threshold (or at the last sample); threshold = `channel.thresh[dN]`, default 0.5 (so 1 = on, 0 = off; devices may send on change only or repeat values); bar colour = field colour; up to 8 rows | V | FC 5, DF 2.5 item 34 |
| state | one row per selected field; state = floor(value); a bar lasts from a sample until the state changes; state 0 = nothing drawn; states 1..64 use the 64-colour table (A.2); no bar labels. Tomoshibi [D]: 1..64 -> entries 1..64; values above 64 wrap as ((s-1) mod 64)+1; values < 1 or non-finite draw nothing. (REF: in the original, state 64 and its multiples did not reach entry 64 because of how the lookup was computed.) | V / D wrap | FC 5, DF 2.5 item 35, PL 8.1 |
| gauge (meter) | one dial per selected field showing its latest value (0 when no data); range `v0Min`..`v0Max` (default 0..100); the needle pegs at the ends; (REF: 6 major tick labels, 10 minor ticks; tick layout is Tomoshibi's choice); green/yellow/red arcs from percent p to q of the range, i.e. value = min + p/100 * (max - min); a zone with blank ends is not drawn | V | FC 5, DF 2.5 item 36 |
| bar (current value) | one bar per selected field = latest value, in the field colour, value printed on the bar, no legend, `v0Min/v0Max` respected | V | FC 5 |
| list | table, newest first; columns: time (local, `YYYY/MM/DD HH:mm:ss`), visible flag, d1..d8 (named), latitude, longitude, comment; missing values blank. The owner can toggle the visible flag and edit the comment (<= 64 chars, empty deletes) per row; both act through 1.9. Non-owners see a read-only list. | V / D read-only | FC 5, DF 2.5 item 38 |
| boxplot | each data point is one box: d1 = minimum, d2 = first quartile, d3 = median, d4 = third quartile, d5 = maximum; x axis labelled by date; the service does not compute quartiles (users write one summary point per day, conventionally stamped 23:59:59 local); comments shown | V | FC 5, DF 2.5 item 39 |
| map | a marker for every non-hidden point that has a location; hover/click popup with local time, all field values (labelled) and the comment; marker colour from the heat scale below; the view fits all markers; the last bounds are kept when a refresh brings nothing; a text message when no point has a location | V | FC 5, DF 2.5 item 33 |
| loc tile | map centred on the channel location ((REF) zoom 12), one marker; message when unset | V | FC 6 |
| photo tile | the channel photo, centred and scaled to cover the tile; message when unset | V | FC 6, DF 2.2 item 11 |

"Latest value" for gauge/bar/number = the value of the field in the newest non-hidden loaded point that has it. [D]

**Map heat colouring** [V feature / D arithmetic] (FC 5, DF 2.5 item 33; ten-step colour order: EV frontend): heat field = the lowest-numbered field selected
in the chart, if the located points carry it, otherwise the lowest-numbered field present (rule documented since
2017-09-02); minimum and maximum are taken over the shown located points and each marker gets one of ten steps from low
to high (A.3). Tomoshibi [D]: step = min(9, floor((v - min) / (max - min) * 10)); when min = max or no field exists
every marker uses a middle step. (REF: the original's rounding differed slightly at the step boundaries.)

### 4.8 CSV export [V original] (FU 7, AD 5.5, DF 2.7)

Original behaviour: a dialog with start date (default today), number of days (1..35, default 1) and a "local time"
checkbox (default on; off = UTC). The file was generated in the browser from the read API (days mode, 1.7).

| Aspect | Original | Tomoshibi [D] |
|---|---|---|
| File name | `data<ch>.csv` | same |
| Encoding / line ends | UTF-8 **with BOM**, CRLF | same |
| Row order | oldest first | same |
| Header | `created,<name of d1>,...,<name of d8>[,lat,lng],cmnt`; a field name replaces `dN` when set; `lat,lng` only if the first row has a location | same, except: an empty name falls back to `dN`; `lat,lng` present if any exported row has a location |
| `created` column | UTC ISO string (`YYYY-MM-DDTHH:mm:ss.sssZ`), or with "local time" a browser-locale string plus `.<ms>` | UTC mode identical; local mode `YYYY-MM-DD HH:mm:ss.SSS` in the instance time zone |
| Values | number text or empty; lat = `loc[1]`, lng = `loc[0]` | same |
| Comment | appended only on rows that have one (ragged rows), never quoted | always a (possibly empty) last cell; RFC 4180 quoting when a cell contains comma, quote or newline |
| Hidden flag | not exported | optional extra column `hide` (off by default) |
| Range | 1..35 days from a start date | any range or "all", streamed by the server |

History [V] (AD 1.1, DF 7.4): released 2016-11-30 with a Japanese first header cell and no location; since 2017-09-25
the first header is `created` and `lat,lng` exist; `cmnt` column by 2024-08. Downstream scripts read the file with pandas
by the `created` header (SB 4.2). CSV import of this same format is a Tomoshibi addition (2.11).

### 4.9 Public sharing and gallery

- A board is private by default; its settings page offers name (80), description (256), a "public board" checkbox with
  a hint to set a display name first, and a background image link. [V] (FC 6, DF 13)
- A public board is viewable by anyone at its board URL without login, including the viewer-side count/date controls;
  in the original the chart list served to anonymous viewers carried each channel's real read key [V] (FC 7.1, WB 3); Tomoshibi serves a board-scoped view token in its place, revoked when the board stops being public [D] (S-07).
- Gallery [V] (FC 6, WB 2): all public boards, 16 per page, ordered by `score` descending, previous/next
  paging; card = board name (link), author display name (placeholder when unset), an excerpt of the description, photo
  thumbnail. (REF: 4 cards per row and an excerpt of 109 characters in the original; Tomoshibi chooses its own card
  layout and excerpt length [D].)
- `score` [I/D] (WB 2; C-20): the original value was an opaque recency-like number. Tomoshibi: score = epoch seconds of
  the most recent data arrival on any channel of the board (boards with fresh data first), recomputed lazily.
- Privacy warnings existed in the docs (location and power data reveal presence) [V] (DF 2.2 item 10): show a short
  warning when publishing. Instance settings [D]: disable the gallery; require login to view "public" boards (intranet mode).
- History [V] (DF 2.3, DF 12): channel-level publication and a public-channel directory (2016-08) were replaced by
  public boards and the board gallery in 2020-08. No embed/iframe feature was ever documented (FC 7.2).
- Social share buttons of the 2017 UI are not reproduced. [D]

### 4.10 Photos and background images [V] (FC 7.3, FU 5, DF 2.2 item 11)

The original never hosted images: users pasted a share link or embed code, rewritten in the browser - a Google Drive
file link (`.../file/d/<ID>/view...` or `...open?id=<ID>`) to Drive's direct-view URL for that id; Flickr embed HTML to
the image URL inside it; a Dropbox share link ending `dl=0` to the same link with `raw=1`. Empty clears the image.
Tomoshibi [D]: accepts the same three link forms plus any direct https image URL, and additionally offers local upload
(the natural choice for on-prem); images load with no-referrer and are subject to the content-security policy in section 7.

### 4.11 Monitoring and notifications

The original gated these to users flagged `paid` or `admin` [V] (FU 8, DF 2.8 item 53); Tomoshibi offers them to everyone
(the `paid` flag is kept only as imported metadata) [D].

**Notification targets page** [V] (FU 8.1, DF 2.8 item 50): table of targets (name, id, method, test button, edit/delete);
create dialog: method, optional name, parameter; "test" sends a fixed test message and shows the result. Methods: 2.8.

**Receive ("alive") monitor** [V unless tagged] (FU 8.3, DF 2.8 item 51):
- One per channel: maximum receive interval (minutes) + target + on/off switch. New and edited monitors start **off** in
  the original; Tomoshibi keeps the switch state on edit but always resets the latch [D].
- Page: per channel the time of the last reception (`lastpost`; "-" if never) coloured "ok" while now < lastpost +
  interval and "late" otherwise; the switch; the interval; the target.
- Trigger: when the monitor is on and no data has arrived for the interval, **exactly one** notification is sent and
  `notified` becomes true. Re-arm: the latch clears when data next arrives or when the monitor is edited/switched [I/D].
  Checker resolution: at most 60 s late [D]. A channel that never received data is measured from the moment the
  monitor was switched on [D].
- Message content: a product tag, the channel name (or the generic channel label with its id) and the configured
  number of minutes [V content]. Tomoshibi writes its own sentence and may add an optional "data resumed" message [D].

**Data monitor** [V unless tagged] (FU 8.2, DF 2.8 item 52, DF 13; EV frontend):
- Rule: when the **aggregate** (average / minimum / maximum / sum) of the **latest N values (1 <= N <= 10)** of one
  **field** satisfies the **condition**, notify the target. Conditions: agg < v1; agg > v1; agg <= v1; agg >= v1;
  agg = v1; agg != v1; inside (v1 < agg < v2); outside (agg < v1 or agg > v2). Validation: v1 required; for
  inside/outside both required and v1 < v2.
- Page: per channel the switch, field, N, aggregate, condition, values, target; configured channels first.
- Evaluation [D] (C-24): after every accepted ingest request for the channel, over the N newest (by `created`)
  non-hidden points that carry the field (fewer than N available: use what exists, at least one). If the condition holds
  and the latch is clear: send one notification and set `notified`; when the condition no longer holds the latch clears.
- Message content [D]: channel name/id, field name, aggregate kind and value, the condition and thresholds, time.

Delivery [D]: asynchronous with bounded retries; failures are recorded and shown on the targets page; ingest latency
must not depend on notification delivery.

### 4.12 Legacy and minor UI (P2)

- **Channel page** `/ch/channel.html?id=<ch>[&private=true]` [V] (FU 10, WB 8, DF 2.3): until 2020 the main view (owner
  "private view" with controls vs a public view for channels flagged public, charts sized M = half width / L = full
  width, per-chart date picker or count with paging, optional location and photo cards, share buttons). Dead code in
  the final site. Tomoshibi: redirect to the channel's default board when the viewer is the owner or that board is
  public; otherwise the "private" message. [D]
- **Kiosk auto-login** [V] (FU 2.3, DF 2.1 item 3, SB 1.4): `/usr/login.html?email=..&password=..&boardId=N` logged in
  without interaction and opened board N on a wall display; this was an officially documented set-up (2021-08).
  Tomoshibi keeps it working only for users who opt in (section 7, S-03; Appendix B.2 group E).
- **Operator messages** [V] (FU 2.6): an inbox with a count badge; list of time + text with checkboxes and "delete
  selected" (per-user dismissal). Admin: list with read counts, compose, delete.
- **Abuse banner** [V] (FU 4, WB 8): the operator hard-coded user ids into the page to warn accounts that sent faster
  than every 5 s (or faster than every 30 s continuously for over 24 h). Tomoshibi: per-channel diagnostics (ingest
  rate, and rejected request counts by reason when a limit is enabled) visible to owner and admin. [D]

### 4.13 Administration

Original [V] (FU 12): an admin-only user table (e-mail, uid, user key, registered, last login, channel count, paid,
props) with paging, e-mail search and a paid-only filter; setting `paid` and `prop` per user; operator messages. Plans
were a manual boolean; no billing integration existed.

Tomoshibi admin functions [D]: user list/search; create, activate, disable, delete users; set admin flag and per-user
quotas; import channels/keys/data (2.11); instance settings (time zone, limits of sections 1.6/1.7, retention, sign-up
policy, gallery policy, map tiles, SMTP, base URL, and the options introduced in this spec: `ids.native_start`,
`compat.zoneless_t`, `compat.trailing_newline`, `ingest.max_body_bytes`, `ingest.min_interval_ms`, `ingest.daily_cap`,
`http.read_timeout_s`, `ui.tile_framing`, `ui.poll_min_s`/`ui.poll_max_s`, `auth.legacy_kiosk_login`); per-channel limit overrides and diagnostics; backup/export of
everything a user owns.

---

## 5. Limits, plans and defaults, with history

### 5.1 Limits

| Limit | Original value | History / evidence | Tomoshibi default [D] |
|---|---|---|---|
| Channels per user | 8 free; paid blocks to 16 or 40; server-enforced (416 `maxCh`) | stated 2016-06; price page 2020-07 [V] (AD 1, DF 7) | `maxCh` = 100 per user, admin-editable; 0 = unlimited |
| Data fields per channel | 8 (`d1`..`d8`) + location + comment | [V] (AD 1) | same (wire format) |
| Minimum send interval | 5 s per channel, joint for single and bulk | since 2016-06; rationale "server load"; libraries self-limit at 4999 ms since 2022-10 / 2023-03 [V] (AD 1.1, DF 15, PL 2.1); server-side strictness and status never documented (C-07) | **off** (0); optional abuse control, suggested 4000 ms (1.6) |
| Daily points per channel | 3000 (about one per 28.8 s); bulk elements count; reset at 0:00 JST [V: EV capture recount]; delete does not reset | since 2016-06; over-cap status 413 until about 2021-05, then 429 [V] (AD 1, SB 3, CM 2, CM addendum) | unlimited; when set, 429 (1.6); counter resets at instance-zone midnight |
| Request body | about 100 KiB (413) | third-party test reconstruction [I] (PL 8.1) | 2 MiB |
| Rows per `n` read | 3000 | 2025 captures [V]; 2017 docs said charts show up to 6000 (DF 2.4 item 24) | 3000 (`read.max_rows`) |
| Rows per day/range read | not observed above 2867 | [V] (WB 5) | 100,000 safety limit |
| Comment length | 64 | [V] (AD 1) | 64 code points |
| Device keys | 4 per channel, 20 chars each (client-side) | 2020-04 feature; page 2023-09 [V] (FU 6, WB 8) | same, server-side |
| Boards per user | 12 (416 `maxBd`) | 2020-08 [V] (DF 2.6) | `maxBd` = 100 |
| Charts per board | 12 (416 `maxCharts`) | 2020-08 [V]; the spec page kept saying "8 charts per channel" (C-19) | 12 (layout assumes it; configurable) |
| Notification targets | server quota (416 `maxNtf`), value unknown | [V mechanism] (FU 8.1) | `maxNtf` = 20 |
| Names | channel/field/board name 80; descriptions 256; chart name 32; user name 32; target name 32; lists show 20 chars | client-side [V] (AD 1, FU 5, FC 2) | same, server-side |
| CSV export span | 35 days per download | 2019 [V] (FU 7, WB 8) | unlimited |
| Data monitor window | N = 1..10 | [V] (FU 8.2) | same |
| Receive-monitor interval | 15 min .. 24 h (9 fixed choices) | 2020-07 [V] (FU 8.3) | 1 min .. 7 days |
| Retention | none stated before 2016-11; 1 year 2016-11..2023-04; from 2023-05-01 free 4 months / paid 1 year | [V] (AD 1.1, DF 7.3, CM 6) | forever; optional pruning |
| Activation / reset link lifetime | 24 h | [V] (FU 2) | same |
| Inactive accounts | deletable after 365 days (terms) | [V] (AD 1) | never auto-deleted |
| Gallery page size | 16 | [V] (WB 2) | same |
| Read rate | no limit documented | [V absence] (CM 3) | none (optional per-IP protection, off by default) |

Whether paid plans changed the 5 s / 3000 limits is unknown [V absence] (DF 14 q5).

### 5.2 Plans [V] (AD 1.2, DF 7.2, DF 12, FU 12, FU 13)

Freemium, unchanged from 2020-07 to the end: 8 channels free; 16 channels 20,000 JPY/month or 200,000 JPY/year;
40 channels 40,000 JPY/month or 400,000 JPY/year (plus tax); by quotation, no self-service checkout; plan state was a
manual `paid` flag. Paid-only features: receive monitor, notification service and (by UI gating) data monitor; 1-year
retention after 2023-05. Tomoshibi has no plans or billing: every feature is available to every user of the instance [D].

### 5.3 Feature and limit timeline [V dates] (AD 1.1, DF 7.3, SB 2, WB 8, PL 2.1, PL 3.1)

| Date | Event |
|---|---|
| 2016-04 | Arduino library first written |
| 2016-06-13 | bulk send, delete-all-data; limits stated (5 s, 3000/day, 413, 8 channels) |
| 2016-07 | `time:1` seconds flag (07-08); Node.js library (07-11); chart names (07-13); field names in dialogs (07-29) |
| 2016-08 | public channels (08-13) and public channel list (08-27) |
| 2016-09 | per-field colours (09-11); sum aggregation (09-14); Node-RED node (09-20) |
| 2016-11-30 | CSV download; retention 1 year |
| 2016-12 | channel photo embedding |
| 2017-01 | axis min/max/log (01-15); socket.io push still present |
| 2017-02..03 | arrays in Node/Python send; Python read and getprop; terms of use published |
| 2017-04 | location on points; map chart |
| 2017-06..07 | MicroPython support; socket.io replaced by polling |
| 2017-09 | map heat field rule (09-02); CSV `created` header and `lat,lng` (09-25) |
| 2017-12 | Node.js read |
| 2019-01 | CSV dialog with start date and days (max 35); adaptive refresh |
| 2020-03..04 | operating-state chart; device keys / getchannel; Arduino host changed from IP literal to host name (v0.0.3, 04-15) |
| 2020-05-13 | UI on Bootstrap 4 |
| 2020-07 | channel actions moved to the list page (07-06); price page; receive monitor + LINE/Slack notification (07-31) |
| 2020-08 | boards/dashboards (08-09/10): 12 boards, 12 charts per board, public boards, gallery; library timeouts (08-21) |
| 2020-10 | incremental refresh with start/end; fallback poll 180 s |
| 2021-01 | gauge and current-value bar (01-05); list chart, hide flag, comments (01-21) |
| 2021-04 | state chart (beta), colour constants; Arduino `read()` and `status` (v1.0.0) |
| 2021-05 | JS library 1.0.x (axios, `/urldataarray`, HTTPS); daily-cap status changed 413 -> 429 |
| 2021-08..10 | kiosk URL login documented; comment annotation change; box plot; board background, opacity, z-index |
| 2021-11 | data monitor documented |
| 2022-03 | CO2 ventilation-map sub-site; Python `sethide` |
| 2022-10 / 2023-03 | client-side 5 s throttle (local 403) in Arduino / Python libraries; Python HTTPS option |
| 2023-05-01 | retention 4 months free / 1 year paid |
| 2023-09 | device-key page in its final form |
| 2024-04-10 | Arduino getchannel adds `level=1` |
| 2024-07..08 | state and boxplot types in settings; CSV local-time switch and `cmnt` column |
| 2025-11 | last edits (terms, sign-up, header) |

---

## 6. Contradictions and unknowns, with decisions

Format: evidence on each side, then the **DECISION** a compatible server takes. Items marked (open) remain listed in Appendix F.

**C-01 Time zone of zone-less `created` strings with a space separator.** Never stated in official docs (AD 3.2, DF 3.4).
For JST: the official box-plot sample writes a zone-less end-of-day stamp and expects it on that JST day (DF 3.4); an
Android client's design note records a 2026-10 test in which a zone-less 11:41:59 was stored as 02:41:59Z (CW 2.4);
`date=` is a JST day (WB 5). Against (client side only): one surveyed tracker sketch builds space-separated strings
from the date and time fields of a GNSS receiver, which are UTC, and adds no offset (PL 2.3, PL 8.5; EV GNSS tracker
sketch) - on the original its points would have been stored nine hours early; nothing shows the server treated them
as UTC. **DECISION:** instance time zone, default Asia/Tokyo; a per-channel override (C5a) lets the owner of such a
device declare its zone-less strings as UTC. Confidence high for the default.

**C-02 Zone-less strings with a `T` separator.** The only client evidence: a Java application deliberately converts to
UTC before formatting a zone-less ISO local string for `created` (CW 2.4; EV Java sender), and the Java library sends
the same form for `start/end` (PL 8.2). The JST evidence of C-01 concerns the space-separated form only; no evidence
exists for "T form = JST". The survey note itself offers the reconciliation "space form = local, ISO `T` form = UTC",
which is how JavaScript date parsing of that era could behave (CW 2.4) [I, unproven]. Revision 1 of this spec chose
the instance zone "so that one rule covers all zone-less input"; that put uniformity above the one real client and is
withdrawn. **DECISION:** UTC for the zone-less `T` form on ingest, PUT and `start/end` (C6); `compat.zoneless_t = local`
and the per-channel override (C5a) exist for sites whose clients mean local time. Cost of being wrong: a client that
meant JST is shifted by +9 h until the option is changed; cost of the previous default for the known client: -9 h. (open)

**C-03 Member order of the `level=1` getchannel reply.** A third-party mock shows `ch` first, `writeKey` last (PL 8.1), but
that mock is order-insensitive. The official parser needs a quote-comma after the key, and the official sample passes
a 20-byte buffer, so a key in last position would be returned corrupted (PL 2.4); one note assumed a 17-byte buffer
would hide this (AD 4.3). Checked against the library source (EV Ambient.cpp, getchannel): each closing quote-comma is searched from the opening match onward; with no quote-comma
found the extraction runs to the end of the line; the id is converted with a numeric parse that ignores trailing characters; the key is copied
truncated to the caller's buffer length minus one. So a key in last position is corrupted for any buffer longer than 17 bytes, while an id in last
position parses correctly. **DECISION:** emit `writeKey` first and `ch` second; a conformance test replays the substring algorithm with a 20-byte buffer.

**C-04 CORS.** Library notes list CORS as unknown (PL 11, CW 2.6, SB 7); archived response headers show
`Access-Control-Allow-Origin: *` on every API response (WB 1). **DECISION:** send it always (T9). Preflight handling was
never observed; **DECISION:** answer OPTIONS permissively (T10). Safe because device-facing authentication is by keys in
the URL/body, not by cookies (see S-09).

**C-05 Error statuses and bodies.** Docs give none (AD 3.5, DF 14 q2). Archived captures: 403 `Forbidden` for missing or
wrong read key and for list calls without a user key, 404 `Not Found` for a vanished channel, all text/plain (WB 1, WB 4).
A 2021 wire log: 413 `Payload Too Large`, text/plain (CM 2). A 2026-10 third-party probe (single secondary source, low
reliability): unknown channel 404, wrong write key 403 `Forbidden`, non-JSON body 400 `Invalid JSON format` (CM 0).
**DECISION:** as in 1.11 with the evaluation order I7; unregistered device key 404; unknown routes 404. (open: 400 body text, device-key miss status)
Additional conflicting observation (revision 2, outside the review issues): the Android design note cited in CW 2.4
states that the original answered a wrong write key with 404, not 403. Two single secondary sources disagree; I6 stays
at 403, and clients that inspect the code treat both as "do not retry". (open)

**C-06 Success body of POST/PUT/DELETE.** Undocumented; every client ignores it (CW 2.8). Error bodies are bare reason
phrases, the pattern of a framework's "send status" helper, which would yield `OK` for 200. **DECISION:** 200 with body
`OK`, text/plain. (open)

**C-07 Sends inside the 5-second window.** Spec page: "ignored"; a 2016 blog post: "error, not accepted"; a sample page:
"not received" (DF 3.5) - three wordings, no status code. Both official libraries later synthesise **403** locally with
commit messages describing it as the error for sub-5-second sends (AD 3.5, PL 2.1), so 403 is inferred from client
throttles only. Against strict enforcement: an official blog page describes a vendor rule that posts one field per
request, two requests per minute to the same channel, with both streams charted (SB 1.1). No surveyed client depends
on receiving a 403 (CW 2.8); the Android client in the survey discards any 4xx other than 429 without retrying
(EV Android design note, the file cited in CW 2.4), so a rejection there is silent data loss; silent loss of fast sends is a listed pain point of
the original (DF 9, SB 7, CM 8). Whether a rejected request restarted the timer is unknown. The same reasoning that
switched the daily cap off (C-08: no client depends on being rejected) applies. **DECISION:** shipped default
`ingest.min_interval_ms = 0` - accept everything. When an operator enables the limit (abuse control, or the
compat-strict profile): 403 `Forbidden`, nothing stored, the timer runs from the last *accepted* request; suggested
value 4000 ms, because clients already wait 4999 ms and a strict 5000 would reject legitimate edge cases (CW 6).
(open: original status and strictness)

**C-08 Daily-cap status and default.** 413 documented in 2016 (AD 1, SB 1.2); a user's log and the operator's change in
2021-05 show 429 afterwards (CM 2); most notes know only 413. Partial storage up to the cap is documented. The cap was
a recurring pain point (SB 7, CM 8). **DECISION:** when a cap is configured: partial store + 429 (option for 413); the
shipped default is no cap, since no client depends on being rejected.

**C-09 Body-size limit.** Third-party test brackets about 100 KiB (258 maximal points of 395 bytes = 102,208 bytes
accepted, 259 rejected: PL 8.1); samples stay below about 15 kB (DF 15); notes recommend accepting at least 64 kB and
3000 elements (SB 6, CW 2.5). 3000 maximal points are 1,185,000 bytes and would not fit in 1 MiB. **DECISION:** 2 MiB
default, 413 beyond; the byte limit is the only hard limit (no element or index count limits); compat-strict uses
102,400 bytes and thereby also limits the element count, as the original did.

**C-10 Key-less reads.** Docs and samples: the read key may be omitted for public channels (DF 2.3 item 18, SB 1.3); a 2018
capture returned data without any key (WB 5); a 2024 key-less request for channel *metadata* returned 403 (WB 4) - that
channel may simply not have been public, or behaviour changed (WB 9). The channel-level public flag disappeared from the
settings UI after 2020 (FU 5). The Arduino library sends an empty `readKey=` when none is configured (PL 2.3).
**DECISION:** key-less (or empty-key) data and metadata reads succeed only when the channel's `public` flag is true; the
flag is editable in Tomoshibi; default false. (open)

**C-11 Read limits and edge cases.** `n=6000` returned 3000 rows twice (WB 5) while docs and stored chart settings allow
6000 (DF 2.4, WB 3); a third party also claims 3000 (PL 8.1). No selector: one 2018 capture of a GET without read key
and without any selector returned 200 and a newest-first array of the channel's 8 rows (WB 5; EV capture recount), so
the call is legal, but whether a default `n` applied is unknown. `n=-1`, a one-sided range, and end-bound inclusivity
are unobserved (AD 4.1, WB 9); start is inclusive per third-party tests (PL 8.1). **DECISION:** cap `n` at 3000
(configurable); no selector / `n<=0` = the cap; ranges inclusive at both ends; one-sided ranges completed with now /
beginning; day and range modes uncapped up to a large safety limit. (open: default count without selector, paid users' cap, end inclusivity)

**C-12 Unusual `created` values.** The Unity client sends culture-formatted dates (PL 8.3); a surveyed Python script
sends a stringified zone-aware datetime - space between date and time, six fractional digits, the offset attached
directly (CW 2.4); form bodies carry numbers as strings (PL 4.2). Original handling unknown. **DECISION:** lenient
parser (C4, C7, C8) - C7 explicitly covers an attached `Z`/offset after either separator, which revision 1 did not; if
still unparseable, store with arrival time rather than reject (data loss is worse than a wrong stamp), and surface a
diagnostics counter.

**C-13 Non-numeric, null and empty values.** `null` is sent by an official sample (SB 1.1); strings with leading spaces
were accepted and charted (CM 2); behaviour for garbage is unknown (AD 2.1). **DECISION:** I8/I9/I14 - coerce what is
numeric, drop the individual field otherwise, keep the point, answer 200. (open)

**C-14 Comment length unit.** Docs and UI: 64 characters (AD 1); a third party observed truncation at 64 *bytes*
(PL 8.1); the Arduino buffer is 64 bytes. **DECISION:** truncate at 64 Unicode code points (a superset of both; never
splits a character).

**C-15 `hide` after un-hiding.** Described as "present only if set" (AD 2.1); whether `false` is emitted is unobserved
(no captured row carries the flag: WB 5). **DECISION:** tri-state; emit the member once it has ever been set.

**C-16 `dataperday`.** One note reads it as today's count (WB 4, FU 9), another as an average per day (AD 2.2, quoting a
third-party client's comment). Settled by recount (EV capture recount): for every channel capture that has a data
capture of the same minute reaching back past local midnight (14 pairs), `dataperday` equals the number of rows since
00:00 JST - exactly in 12 pairs (values 12, 47, 223..231, 1707, 1708), and short by one or two rows in 2 pairs whose
data capture was taken a little later; the count since UTC midnight is off by hundreds in every pair. Not an average,
not a UTC day. **DECISION:** today's accepted points, reset at 00:00 instance time zone. [V] Not open.

**C-17 Trailing newline.** Archived bodies end without one (PL 2.4; all parsed captures). The official Arduino
`read()` and `getchannel()` take the body with a read-until-LF call and set the stream timeout to the call timeout
(default 30,000 ms: EV Ambient.cpp, EV Ambient.h), so without an LF they return only when that timeout expires (how
long the stall really is depends on the Arduino core, which is not in the corpus - unmeasured). No client is known to
depend on the absence of the LF, and it is invisible to JSON parsers. **DECISION:** append one LF by default
(`compat.trailing_newline` on); off restores byte identity. The stall with and without LF must be measured on a real
ESP8266/ESP32 before the first release and the result recorded in the migration guide. (open: measurement)

**C-18 Cross-shape and Content-Type leniency.** Unknown whether `/dataarray` took a bare object, `/data` an array wrapper,
or `/urldataarray` un-nested forms (PL 11 q6, SB 8 q6); the JS library's Content-Type depends on the HTTP library version
(PL 4.2). **DECISION:** accept all of them (I1, 1.4, 1.5).

**C-19 Stale documentation numbers.** "8 charts per channel" stayed on the spec page (AD 1) although boards with 12
charts each replaced channel charts in 2020-08 (DF 7.4, FC 6); the channel-description field was documented as 256
characters but the last UI cut it to 80 (FU 5). **DECISION:** 12 charts per board, no per-channel chart limit; description 256.

**C-20 Board `score`.** Epoch-like integers in late captures, a small float on one stale board (WB 2). Meaning unknown.
**DECISION:** recency of data arrival (4.9). (open)

**C-21 User-key format.** Not documented (AD 2). One hint: a third-party Go client's test fixtures, whose other values
mirror real server output, use an 18-character lower-case hex user key in every place (EV Go fixture); every other
user-key literal in the corpus is an obvious placeholder. Single third-party source, so [I]. **DECISION:** generate
18 lower-case hex characters (native and imported keys look alike, and the request line stays short for the 180-byte
Arduino buffer); keep the lenient import rule of 1.2. (open)

**C-22 HTML-escaped stored text.** The original escaped on input and rendered raw (FU 5, FC 9), so API consumers saw
entities. **DECISION:** store and return raw text, escape on output, unescape once on import. API consumers that
displayed names verbatim will now see the intended characters.

**C-23 Data-monitor aggregate token.** One note lists `average` (AD 5.4), another `avg` (FU 8.2). The form's option values
are `avg`, `min`, `max`, `sum` (EV frontend). **DECISION:** `avg`; accept `average` as an alias on input.

**C-24 Monitor semantics.** Docs give the rule sentence, "notifies once", and that new monitors start off; evaluation
trigger, re-arm, the data-monitor message and whether N counts points or minutes were not documented (DF 14 q7, WB 6);
the dialog caption says "latest N values" (DF 13). The price page names only the receive monitor as paid while the UI
gated both (FU 13). **DECISION:** 4.11 (N = points; evaluate on ingest; latch re-arms when the condition clears; no paid gating). (open)

**C-25 Read order.** Library docs say ascending (DF 4, AD 4.1); every archived raw response is descending and the
libraries that document "ascending" reverse the array themselves (WB 5, PL 3.3). **DECISION:** the wire is newest-first. Not open.

**C-26 Protocol version of the status line.** Two clients send HTTP/1.0 (CW 2.3); the Arduino parser needs `HTTP/1.1`
(PL 2.4). A notes suggestion to answer "in the request's version family" (CW 2.3) conflicts with the original's
behaviour as a Node.js server, which always writes `HTTP/1.1` [I]. **DECISION:** always `HTTP/1.1` (T3).

**C-27 Hosts and schemes.** The 2016 blog shows the Node-RED node posting to the host name (DF 3.1) while the only
published npm version uses the IP literal (PL 6); both existed. Docs never announce HTTPS, yet it was served for years
(DF 3.6). **DECISION:** T1/T2; migration guidance in Appendix B.

**C-28 Client-library timeouts** (5 s in a 2020 post, 30 s in current code: AD 8, DF 6) and other documentation slips
(mbed `init` vs `begin`; comment marker glyph; phone breakpoint 420 vs 430 px: WB 8 vs FC 3.2; old CSV header with
Japanese first cell: DF 7.4) have no server-side consequence. **DECISION:** none needed; latest behaviour wins.

**C-29 Existing replacements.** One note found a third-party "compatible API" project and a commercial migration guide
(CW 5); another found none (CM 0). No behavioural consequence. **DECISION:** project documentation must not claim to be
the only alternative, and should aim at least at the `/data` + `/dataarray` + read baseline those efforts target.

**C-30 Retention.** Sequential changes, not a conflict (5.1). Retention was the most cited reason to copy data elsewhere
(CM 6). **DECISION:** keep forever by default.

**C-31 LINE Notify.** The original's main notification path ended on 2025-03-31 (EV closing notice). **DECISION:** 2.8.

**C-33 Channel object of a never-configured channel.** 26 archived channel objects all carry `chName`, `chDesc` and all eight `dN` objects
(WB 4); a third-party fixture of a fresh channel carries only the id, keys, owner, timestamps and counters - no `bd`, no names (PL 8.1; EV Go fixture),
and the frontend notes describe `dN` as absent until set (FU 9). The same third party's live-test instructions say the board is created by
clicking the channel name once (EV Go fixture), i.e. the default board was a page-driven second step (FU 4). The documented Python usage indexes
`prop['d1']['name']` directly (PL 3.3). **DECISION:** always emit `chName` and `chDesc` (default `""`) and all eight `dN` objects (`name` `""`,
`color` = field number), plus `public` false and `loc` `[0,0]`; create and link the default board inside channel creation so that `bd` is present
too (2.2); clients written against the sparse form are unaffected by extra members.

**C-34 Id ranges.** Legacy channel ids have 3-5 digits, board ids reach about 105,000 and chart ids about 255,000 in the archive (EV capture
recount; WB 2, WB 3). Revision 1 allocated native ids as small increasing integers and rejected conflicting imports, so an instance that had been
in use for a while would have occupied exactly the numbers that later migrants need, forcing them to reflash - against the central goal.
**DECISION:** native ids of every kind start at 1,000,000 (`ids.native_start`); the range below is reserved for imports (1.2, 2.11).

**C-35 Frontend-derived content.** Section 3 (management calls), sections 4.5-4.7 and Appendix A.3 were compiled from the publicly served
frontend files, and revision 1 nevertheless said the project rests only on libraries, documentation and observed protocol behaviour. The original
terms forbid reverse engineering of the service software (DF 8, AD 1). **DECISION:** (1) the provenance statement is corrected (Conventions,
Appendix D); (2) implementers never open those files and work from this spec; (3) UI constants are demoted to (REF) and Tomoshibi's own values
are given; (4) the exact 64-entry state-colour table that revision 1 copied as data is removed and replaced by an independently generated table
built from the documented description (A.2); (5) the project owner decides, before the first public release, whether class-R calls may keep the
original paths and shapes and whether an exact legacy colour table may be shipped. (Owner's decision of 2026-12-01: see
CLEANROOM.md. The class-R alias was not built (docs/ROADMAP.md), and no colour table of the original ships.)

**C-36 Raw space and `+` in request targets.** That MicroPython sends `start=YYYY-MM-DD HH:MM:SS` with a raw space is an inference from the
HTTP modules' behaviour (PL 3.3; the official module concatenates the values unencoded: EV ambient.py); no archived request contains a raw space
(the captured `start/end` values are ISO strings with `T` and `Z`), so acceptance by the original is unknown. Reviewer reasoning, not in the
corpus and unverified here: ordinary HTTP servers and reverse proxies end the target at the first space and answer 400. Separately, form-style
"`+` means space" decoding would alter device keys, which the Arduino library sends unencoded. **DECISION:** raw `:` required; raw space
optional and best effort on the built-in listener only (T12a); keys compared raw first and never `+`-decoded (T12, 1.8). (open)

**C-32 Outage chronology.** Removed from the published edition: it concerned the dates and a second-hand account of the
cause of the 2026 outage, which do not affect behaviour.

---

## 7. Original behaviours that must not be copied as-is, and the compatible alternative

Device-facing calls of section 1 are exempt from S-02: `DELETE .../data?userKey=`, `GET /channels/?userKey=...` and
`GET /channels/<ch>?userKey=` MUST keep accepting the user key in the query string, and ingest MUST keep working over
plain HTTP, because deployed firmware cannot change.

| # | Original behaviour | Risk | Tomoshibi alternative [D] | Evidence |
|---|---|---|---|---|
| S-01 | Login = `GET /api/v2/user?email=&password=` | credentials in URLs, logs, history, proxies | `POST` login with JSON/form body; server-side session; cookie `HttpOnly`, `SameSite=Lax`, `Secure` when on HTTPS; login rate limiting; the GET form is not implemented | FU 1, FU 2.3, AD 5.2 |
| S-02 | Web UI authenticated every call with the permanent `userKey` in query strings/bodies; no rotation; key displayed permanently | bearer secret leaks via logs/referrers; no revocation | UI uses the session; state-changing UI calls require a CSRF token or strict Origin check; `userKey` is only for the device-facing calls, can be regenerated, is shown masked; access logs redact `userKey`, `readKey`, `password` query values | FU 1, FU 15, FC 1 |
| S-03 | Kiosk auto-login URL carrying e-mail and password (an officially documented set-up) | account password stored in a kiosk's start-up URL, in history and in logs | Preferred: per-board **kiosk link** - a revocable, read-only token in the board URL, generated in board settings; or make the board public. Legacy form: a **per-user opt-in** "allow kiosk login by URL" in the profile, default off (instance setting `auth.legacy_kiosk_login` = `per_user` (default) or `forbid`). For a user who opted in, `/usr/login.html?email=..&password=..&boardId=N` with correct credentials opens board N in a **view-only** session limited to that user's boards; the request is rate-limited and its query string is never logged. With the opt-in, a DNS override, an imported board id and an account that has the **same e-mail and password** as before, an existing kiosk keeps working untouched (passwords cannot be imported, so the account is re-created with the old password; an old password of 6 or 7 characters is below Tomoshibi's minimum and must be set by an administrator, 2.1). Without the opt-in the URL lands on an explanation page that never echoes the credentials, tells the owner how to switch the opt-in on, and - once the owner has logged in normally - offers the ready-made kiosk link for board N to paste into the kiosk instead (a one-line URL change) | FU 2.3, DF 2.1 item 3, SB 1.4, SB 7 |
| S-04 | E-mail and password URL-encoded inside JSON; password minimum 6 | double-encoding bugs; weak passwords | plain JSON values, no percent-decoding (3.2); minimum 8; modern password hashing; single-use tokens with 24 h expiry | FU 2.1, FU 15 |
| S-05 | Sign-up and reset revealed whether an e-mail is registered | account enumeration | identical responses whether or not the address exists | FU 2.1, FU 2.4 |
| S-06 | Text stored HTML-escaped and inserted raw; operator messages were raw HTML | stored XSS on any path that bypasses the client-side escaping | store raw, context-escape on output, sanitise message markup, restrictive Content-Security-Policy | FU 5, FU 2.6, FU 15 |
| S-07 | Read keys handed to anonymous viewers inside public chart lists; an unauthenticated list endpoint returned read keys of flagged channels | a public board permanently discloses the channel read key (and thereby the channel's full history through the API) | the `readKey` member of chart objects served to non-owners carries a **board-scoped view token** (16 hex chars) that the read endpoints accept in the `readKey` parameter only while that board is public and only for that channel; the real read key is shown to the owner only; no unauthenticated endpoint lists keys | WB 3, FC 2.2, SB 1.4 |
| S-08 | Device traffic in clear text (write key in the body over HTTP port 80) | sniffing/replay on untrusted networks | unavoidable for unmodified devices: keep HTTP for `/api/v2`, document that the device network should be trusted (LAN/VPN), serve the web UI over HTTPS where possible, never set HSTS on a host name that devices use over HTTP, offer key regeneration | PL 1, CW 5, CM 8 |
| S-09 | `Access-Control-Allow-Origin: *` on everything | harmless for key-authenticated calls, dangerous if combined with cookie sessions | keep `*` without credentials on `/api/v2`; session-authenticated calls are same-origin only and never honour cross-origin credentials | WB 1 |
| S-10 | Admin user list exposed every user's `userKey`; admin search accepted a regular expression | secret exposure; regex denial of service / injection | omit keys from listings (explicit reveal action, audited); plain substring search | FU 12 |
| S-11 | Pasted "embed code" used to build image elements | HTML injection; tracking of viewers by third-party hosts | extract and validate an https URL only; never insert pasted markup; CSP image sources; optional local upload | FC 7.3, FU 5 |
| S-12 | Notification targets = arbitrary outbound URLs/tokens (new in Tomoshibi: generic webhooks) | server-side request forgery; secret tokens at rest | block loopback/link-local/metadata destinations by default (private LAN ranges allowed by setting, since on-prem hooks are legitimate); timeouts; store parameters encrypted or at least never return them in full to the UI | FU 8.1 |
| S-13 | Web server exposed directory listings; dead code in a page contained third-party credentials | information disclosure | no directory listings; no secrets in static assets | FU 0, FU 15 |
| S-14 | Abuse handled by hand-editing a page; no per-client protection | one misbehaving device degraded the service for all | limits of 1.6, constant-time key comparison, optional per-IP throttling of failed-key requests, body/row limits, diagnostics | FU 4, WB 8 |
| S-15 | Single server, no backup obligation, no status page; a long outage in 2026 | total data loss / long outage | documented backup and restore, upgrade path, least-privilege container defaults, health endpoint | CM 0, CM 8, DF 8 |
| S-16 | (Migration technique) answering for `ambidata.io` via local DNS or routing the legacy IP | legitimate only inside the operator's own network; cannot and must not be done for HTTPS without owning the name | guide restricts DNS/route overrides to the operator's own LAN/router; HTTPS clients must change their base URL (Appendix B) | PL 1, CW 2.2 |

---

## Appendix A. Palettes (functional data needed for interoperability)

Provenance: A.1 is listed in four notes; three of them cite the frontend script and one a third-party client library (PL 8.1), so it too is
part of the owner's review (Appendix F item 15); the meaning of its indices is kept because users chose field colours by these indices. A.2 is **not** the original table: it is
generated by Tomoshibi's own rule from the documented description of the colour chart (which numbers are greys, which are the eight named hues,
which rows are pale and which dark). A.3 gives the direction of the scale; the exact shades are Tomoshibi's choice. Revision 1 carried the original
64 hex values, read from the frontend script; they were removed in revision 2 (C-35). Whether an exact legacy table may be shipped is a question
for the project owner (Appendix F item 15); the implementation therefore reads the state palette from one replaceable data file.
Published edition: the colour values of the original's field colours (A.1) and the colour names and values of its heat scale
(A.3) are not reproduced here; only the meaning of each index is. The tables that Tomoshibi ships are its own, generated by the
rules in `internal/palette` (field.json, state.json, heat.json); no colour table of the original is in the repository.

### A.1 Field colours (channel `dN.color` = `"1"`..`"12"`; default for dN is N) [V] (AD 2.2, FC 2.3, FU 5)

Hue family of each index (the original's colour values are not reproduced):

| 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 | 10 | 11 | 12 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| blue | red | orange | purple | green | sky blue | pink | brown | yellow-green | cyan | yellow | black |

### A.2 State colours (state-chart data values 1..64; 0 = not drawn)

Documented facts [V] (DF 2.5 item 35, DF 13 colour-chart description, PL 8.1; EV Ambient.h): devices send these integers as ordinary data
values; 0 = nothing drawn; the chart is an 8 x 8 grid, states 1-8, 9-16, ... 57-64 per row; row 1 (1-8) is a grey ramp from black (1) to
white (8); row 2 (9-16) is the eight vivid hues red, orange, yellow, green, cyan, blue, purple, pink, which the official Arduino header names
together with 1 (black) and 8 (white); rows 3-4 (17-32) are pale versions of the same eight hues in the same column order; rows 5-8 (33-64)
are progressively darker versions. The original's exact RGB values are deliberately not reproduced here.

Tomoshibi table [D], generated independently (a sketch that used a state number for "a light green" or "a dark red" keeps that meaning, exact
shades differ from the original):

- Row 1, states 1-8: eight evenly spaced greys: #000000, #242424, #494949, #6D6D6D, #929292, #B6B6B6, #DBDBDB, #FFFFFF.
- Row 2, states 9-16 (base hues): red #FF0000, orange #FF8800, yellow #FFFF00, green #00CC00, cyan #00FFFF, blue #0000FF, purple #8800FF, pink #FF4DA6.
- Rows 3-8: for column c (the hue of state 9 + c) and base colour B, per RGB channel:
  row 3 (17-24) = B mixed with white, 80 % white; row 4 (25-32) = 60 % white; row 5 (33-40) = 35 % white;
  row 6 (41-48) = B mixed with black, 20 % black; row 7 (49-56) = 40 % black; row 8 (57-64) = 60 % black.
  "Mixed with white, w %" means channel = round(B + (255 - B) * w / 100); "mixed with black, k %" means channel = round(B * (100 - k) / 100).
- The table lives in one data file (`palette.state`, 64 hex values) that an operator may replace.

### A.3 Map heat steps 0..9 (low to high) [V cold-to-hot scale, colour order read from the frontend / D shades] (DF 2.5 item 33, FC 5; EV frontend)

A ten-step scale from cold (step 0, blue) to hot (step 9, red); the original's colour names and values are not reproduced.
Tomoshibi values [D]: its own scale (`internal/palette`, heat.json). Any monotone cold-to-hot scale of ten steps satisfies the requirement. Marker artwork must be drawn anew.

---

## Appendix B. Client inventory and redirect feasibility (basis of the migration guide)

### B.1 What each client puts on the wire [V] (PL 2-8, AD 6, CW 1, SB 1, CM 7)

| Client | Scheme / host | Send | Read / other | Notable |
|---|---|---|---|---|
| Official Arduino ESP8266/ESP32 library v0.0.3..v1.0.5 (2020-04..2024-04) | http, `ambidata.io`:80, raw socket, HTTP/1.1, headers Host + Content-Length + Content-Type only | `POST /data`, all values as JSON strings, `writeKey` first, fixed member order, body ends with CRLF (counted); `POST /dataarray` with caller-built JSON | `GET /data?readKey=&n=`; `DELETE /data?userKey=`; `GET /channels/?userKey=&devKey=[&level=1]` | needs T3/T4/T6; `send()` ignores status; local 403 throttle since v1.0.3; doubles sent with 2 decimals; host buffer 17 chars |
| Same library up to v0.0.2 (2017..2019) and vendored copies | http, IP literal `54.65.206.59`:80 (Host = the IP) | as above (no read/getchannel) | | cannot be redirected by DNS |
| mbed library (2016-17; source unavailable) | presumably IP literal | send, bulk, delete | | [I] |
| Official Python / MicroPython module (all versions) | http `ambidata.io` by default; https only with `ssl=True` on CPython (>= 0.2.1) | always `POST /dataarray` (single dict wrapped), native numbers | `GET /data` (date > start+end > n+skip; result reversed), `GET /channels/<ch>?readKey=`, `PUT /data` (cmnt / hide) | base URL is a run-time attribute; local 403 throttle since 0.2.0 |
| Official Node library 0.1.x (2017) | http, IP literal | `POST /dataarray` JSON | `GET /data`, reversed | |
| Official JS/Node library 1.0.x (2021), also in browsers | https `ambidata.io` | `POST /urldataarray` form-encoded | `GET /data` (not reversed) | host is an instance property; needs CORS |
| Official Node-RED node 0.0.4 | http, IP literal | `POST /data` = payload + `writeKey` | - | status ignored |
| UIFlow (Blockly) block | http `ambidata.io` | `POST /dataarray` via MicroPython | - | status ignored |
| Third-party Go client | https by default; scheme/host configurable | `/data`, `/dataarray`, `PUT /data`; RFC 3339 `created`; no User-Agent | `GET /channels/<ch>/` (trailing slash), `/data` (n/skip, start/end), channel list, devKey lookup, delete | requires exactly 200 |
| Third-party Java client | http, IP literal | `/dataarray` | date / start+end (ISO local with `T`) / n | requires 200 |
| Third-party Unity client | https `ambidata.io` | `/urldataarray` (culture-formatted dates) | date / start+end | requires 200 |
| Third-party HTTPS ESP32 client | https `ambidata.io` | `/data` (string values), `/dataarray` | n read, delete, getchannel `level=1` (JSON parser) | |
| LTE / modem ports, Spresense SDK, Ethernet, 3G shield ports | http, host name or IP literal (Spresense: build-time IP setting) | as the Arduino library; AT-command variants post `{"writeKey","d1":"<n>"}` | `n` read, text between the last `[` and `]` | carrier DNS: LAN override does not help |
| Webhook-style senders (Sigfox callback, sensor-cloud rules, no-code gateways, Apps Script, shell + curl, BASIC adapters, MSX0 BASIC) | http or https | `POST /data`, numbers or strings (some with a leading space), one field per request in one case | `n=1` polling by monitoring tools, RPA, voice assistants, low-code dashboards | HTTP/1.0 and odd header casing occur |
| Kiosk browsers (documented wall-display set-up) | http or https, browser | - | start URL `/usr/login.html?email=..&password=..&boardId=N`, or a public `/bd/board.html?id=N` | needs the board id imported; URL login needs the owner's opt-in (S-03) |

Survey figures [V within sample] (CW 0, CW 2; platforms: CW 3): of 37 repositories with hand-written requests, about two thirds use
plain HTTP on port 80, one third HTTPS (PCs, phones, cloud scripts); single-point `/data` dominates; `/dataarray` in 9;
`writeKey` always in the body; responses mostly ignored, otherwise compared with 200. Typical cadence 30 s, 60 s, 5 min,
10 min; nothing intentionally faster than 5 s (CW 2.9, SB 6). Library licences: Arduino library and UIFlow block carry
no licence; Python/Node/Node-RED are MIT; so the project ships its own client helpers and never copies the Arduino library (PL 10).

### B.2 Redirect feasibility [V per library / I consequences] (PL 1, CW 2.2, CW 4, SB 7)

| Group | Clients | How to point them at a self-hosted instance without reflashing |
|---|---|---|
| A: http + host name | Arduino library >= v0.0.3, Python/MicroPython, UIFlow, most hand-written microcontroller code | local DNS override (router, Pi-hole, hosts file) of `ambidata.io` to the instance, which must listen on port 80. Not possible for cellular devices (carrier DNS) |
| B: http + IP literal | Arduino library <= v0.0.2 and copies, Node library 0.1.x, Node-RED node, Java client, Spresense default, MSX0 sample | network-level redirection on the site router (static route or destination NAT of `54.65.206.59:80` to the instance), or a one-line source edit |
| C: https + host name | JS library 1.0.x, Unity, Go default, Python with `ssl=True`, HTTPS ESP32 client | no transparent redirect (a certificate for that name cannot be obtained): change the base URL where the client allows it (Go config, Python `url` attribute, JS `host` property) or edit/rebuild |
| D: cloud-originated senders | Sigfox custom callback (HTTPS with SNI), sensor-cloud forwarding rules, Apps Script, no-code gateways running in a vendor cloud, proxies on cloud functions, RPA and monitoring tools hosted elsewhere | They originate outside the operator's network, so neither a LAN DNS override nor router NAT can redirect them. They need (1) an instance that is **reachable from the internet** - a public host, a port-forward, or an outbound tunnel from the on-prem machine - with a **valid certificate** when the callback uses HTTPS, and (2) an edit of the callback URL in the vendor console (no device reflash). **A LAN-only instance cannot receive them**; the guide must say so in the "which install fits me" chooser |
| E: kiosk displays | browsers started with the documented login URL or a board URL | DNS override or a new start URL. Public boards: works once the board id is imported. Credential URL: works untouched only if the board owner switches on the per-user opt-in and the account has the same e-mail and password as on the original (a 6-7 character password needs the administrator, 2.1; S-03); otherwise replace the start URL by the board's kiosk link (one line) |
| Source-level options | Arduino: edit the two host/port definitions (host <= 17 chars) or run the instance at the library's fixed development address/port (1.12); Python: assign the base URL attribute; JS: assign `host` | |

Nothing in any library pins a certificate or checks the server identity beyond the above (PL 1).

---

## Appendix C. Conformance checklist (minimum automated tests) [D]

1. Raw-socket replay of the Arduino `send()` request (headers exactly Host/Content-Length/Content-Type, string values,
   CRLF-terminated body): response starts `HTTP/1.1 200 `, has Content-Length, no `Transfer-Encoding`.
2. Same with `Host: 54.65.206.59`, with `Host: ambidata.io:80`, with no Host and `HTTP/1.0`.
3. Arduino `read()` algorithm (skip headers to the blank line, take one line up to LF) yields the whole JSON for n = 1 and n = 3000; the documented fixed-pattern parse of `[{"d1":..,"d2":..,"d3":..` succeeds. Timing: with the default trailing LF the simulated reader obtains its line without waiting for end-of-stream or a timeout; with `compat.trailing_newline=off` the body has no LF and Content-Length is one less.
4. Arduino `getchannel()` substring algorithm with a 20-byte key buffer returns the exact id and key for both the `level=1` and the full reply, with the same timing check as item 3; device keys with raw colons, and with a literal `+` and `%` sent unencoded, are found.
5. Value coercion: `"23.5"`, `" 28"`, `23.5`, `null`, `""`, `"abc"`; read-back as numbers; sparse fields; d-field order.
6. `created`: absent; ms number; seconds + `time:1`; small integers (1970); zone-less **space** form = instance zone; zone-less **`T`** form = UTC (and = instance zone with `compat.zoneless_t=local`); channel override `utc` and `local` applied to both forms; RFC 3339 with offset; space-separated date-time with attached offset and six fractional digits; digit string in a form body; millisecond truncation; duplicates kept. The same zone cases for `start`/`end`.
7. `/dataarray` with 1, 600 and 3000 elements, including 3000 maximal elements (about 1.19 MB) under the default body limit, and a body one byte over the limit => 413; `/urldataarray` with encoded and raw brackets and each Content-Type variant.
8. Read modes and precedence; newest-first; `date` = instance-zone day boundaries; `skip`; row cap at 3000 for `n=6000`; `[]` when empty; unpadded date; unknown parameters ignored; no selector and no key on a public channel => 200 + array.
9. Errors: 400/403/404/413/429 bodies and Content-Types. Default configuration: two posts 100 ms apart are both stored (no interval limit). With `ingest.min_interval_ms` set: the second is rejected with 403 and does not restart the timer. Partial store at the daily cap when a cap is set.
10. PUT comment/hide: match, no match (200), duplicate timestamps (one updated), empty comment removes.
11. DELETE by user key; counter not reset.
12. CORS header on success and error; OPTIONS.
13. Channel object shapes: public vs owner; never-posted `lastpost`; ids as strings; `bd` present on a freshly created channel. Credential combinations: valid `readKey` + unknown `userKey` => 200 public shape; valid owner `userKey` + wrong `readKey` => 200 owner shape; both wrong => 403.
14. The same suite through the recommended reverse proxy and over HTTPS, except the optional raw-space case (T12a).
15. Slow sender (T17): header block, 30 ms pause, body dribbled in small pieces with 30 ms pauses, and a variant with a 10 s pause in the middle of the body; the response must not start before the last body byte; also through the reverse proxy. `Expect: 100-continue` gets one interim response (T18).
16. `dataperday` counts accepted points and resets at instance-zone midnight (clock-controlled test), not at UTC midnight; it is unaffected by DELETE.
17. Id allocation: the first native channel, board, chart, user and notification-target ids are >= `ids.native_start`. **Import after native objects exist**: with native channels and boards present, importing legacy channel, board and chart ids below the start value succeeds unchanged; importing an id that is in use is rejected and nothing is renumbered; an import at or above the start value is skipped by the allocator afterwards.
18. Default board: `POST /channels` returns `bd`; `POST /boards {name, ch}` for that channel returns the same board and creates nothing; channel creation succeeds when the user is at the `maxBd` quota.
19. Monitor input typing (2.9): `alive: "30"` is stored and returned as the number 30; numeric strings for `num`, `val1`, `val2`, `index`; `notify` returned as a string.
20. URL shapes of 4.1: each listed path resolves; both `boardId=` and `board=` work on the login page; single-tile URLs honour board visibility; kiosk URL login works only for an opted-in user and its query never appears in logs.
21. Optional (direct listener only): a request target with a raw space in `start=` is parsed per T12a.

---

## Appendix D. Context that shapes priorities (not normative)

- Typical users: hobbyists, schools/workshops, small farms and factories; 1-3 channels per user, 3-4 fields, 30 s to
  5 min cadence; many follow fixed recipes with the stock Arduino library, so library-level compatibility matters more
  than API elegance [V/I] (CM 8, DF 15, SB 4).
- What migrating users say they need: "send values and a dashboard appears" with no schema design, private by default,
  free, Japanese documentation, a script-friendly read API returning numbers (CM 0). Friction a compatible server
  removes: swapping libraries and reflashing, renaming fields, string-typed values, different array order (CM 0).
- Frequently cited pain points of the original: a single server without status page; retention;
  the daily cap and its confusing status code; silent loss of sub-5-second sends; clear-text device traffic; hanging
  sends before timeouts existed; sign-up mails not arriving; no partial delete; date-based navigation asked for
  instead of paging by count (CM 8, DF 9, SB 7).
- (Published edition: the chronology of the end of the original service in 2026 is not reproduced; it has no behavioural
  content.)
- Legal frame [V] (DF 8, AD 1): the original terms forbid reverse engineering of the service software and reserve all
  IP. Tomoshibi contains none of the original's code, assets or text. Its device-facing contract is built from public
  documentation, published client libraries, archived API responses and observed protocol behaviour; its management-call
  inventory and several UI details were compiled by the specification team from the publicly served browser frontend,
  and implementers work from this spec without access to those files (Conventions "Provenance"; C-35). This is a
  description of process, not a legal opinion; the owner's review is listed in Appendix F, and the owner's decision of
  2026-12-01 is recorded in CLEANROOM.md.

## Appendix E. Load model for "one ordinary company" [I] (SB 6, DF 15)

- Per channel: 5 min -> 288 points/day; 60 s -> 1440; 30 s -> 2880; at the legacy cap 3000/day (about 1.1 M/year).
- Assumed target: about 200 channels at mixed 60 s / 5 min cadence = 60k-290k points/day, 20-105 M rows/year; worst
  case at the legacy cap 600k/day (about 7 writes/s average). Write concurrency is trivial; storage size and range
  queries over months are the sizing factors. Index (channel, created descending); make "latest point" cheap.
- Requests: typical POST under 300 bytes; batches 0.5-15 kB; bursts of 360-600 points, sometimes preceded by a
  delete-all; one capture may be 3000 points.
- Read load comes from viewers: each open viewer may poll `n=1` every 5 s (about 17k requests/day); scripts pull a day
  or a week per channel.
- Devices rarely retry; device clocks drift and repeat, so `created` may be duplicated or out of order.

## Appendix F. Unresolved questions (behaviour chosen by DECISION; revisit if new evidence appears)

Sources of the open points: PL 11, AD 9, WB 9, DF 14, SB 8, FC 9.

1. Zone-less `T`-separated timestamps: UTC (chosen, after the one known client) or instance zone (C-02). Still open.
2. Original status for sends inside the 5 s window (403 assumed), how strictly it was enforced, and whether a rejection restarted the timer (C-07). Tomoshibi ships with the limit off.
3. Original success body and Content-Type of POST/PUT/DELETE (C-06); exact 400 body (C-05); status for an unregistered device key (C-05); status for a wrong write key (403 chosen; one source says 404: C-05).
4. Whether key-less reads of public channels still worked after 2020 and how a channel became public then (C-10).
5. Default row count of a read with no selector (the call itself is verified to return 200 + array), `n<=0`, one-sided ranges, end-bound inclusivity; whether day/range reads were capped; whether paid users had other caps (C-11).
6. Original handling of non-numeric values, `null`, empty points and unparseable `created` (C-12, C-13).
7. Original member order of the `level=1` reply (C-03) and position of `hide` in data rows (R2; `cmnt` before `created` is now supported by two sources).
8. User-key format/length: 18 hex inferred from a single third-party fixture (C-21); activation-token format beyond one sample.
9. Meaning of `d_ch` and of board `score` (C-20). (`dataperday` and its JST reset are settled: C-16.)
10. Data-monitor evaluation trigger, re-arm policy and message text; receive-monitor re-arm (C-24).
11. Server-side enforcement of name-length limits, device-key uniqueness and the `maxNtf` value.
12. Source of the mbed library and of about 89 sample listings embedded from an external gist host (PL 7, SB introduction) - believed equivalent to code that was read.
13. Whether the CO2 map sub-site needs any successor (3.7).
14. Owner/legal review of the provenance statement (C-35): section 3 (all management calls), sections 4.5-4.7 (grid, refresh, chart options) and parts of 4.9-4.11 were compiled from the publicly served frontend. Decide whether class-R calls keep the original paths and JSON shapes, and review the migration technique in S-16 (not behaviour questions). Owner's decision of 2026-12-01: CLEANROOM.md; the class-R alias was not built.
15. Clean-room review of Appendix A: A.1 (12 field colours; sources are the frontend script and a third-party client library) and the A.3 colour order (frontend); and whether an exact legacy 64-colour state table may be supplied as a data file - until the owner signs that off, only the independently generated table of A.2 ships. Owner's decision of 2026-12-01: CLEANROOM.md; no colour table of the original is in the repository, and Tomoshibi ships its own tables (`internal/palette`).
16. Whether the original accepted a raw unencoded space in the request target, and how often MicroPython range reads occur in practice (C-36, T12a).
17. Length of the Arduino `read()`/`getchannel()` stall without a trailing LF on real ESP8266/ESP32 hardware, and confirmation that the LF removes it (C-17); to be measured before release.
18. How the original answered `Expect: 100-continue` (T18); no client in the corpus sends it.
19. Whether third parties actually embedded single-tile URLs in frames (4.1); the framing default is a guess.

## Appendix G. Coverage of the investigator notes

| Note | Sections | Where used |
|---|---|---|
| PL | 0 summary, 1 redirect matrix, 2 Arduino, 3 Python, 4 JS, 5 UIFlow, 6 Node-RED, 7 mbed, 8 third-party, 9 consolidated facts, 10 licences, 11 open questions | 1, 2.2, 6, B, F |
| AD | 1 limits and history, 2 entities, 3 ingest, 4 read, 5 management, 6 libraries, 7 checklist, 8 contradictions, 9 unknowns | 1, 2, 3, 5, 6 |
| WB | 0 sources, 1 transport, 2 board, 3 chart, 4 channel, 5 data, 6 other endpoints, 7 frontend versions, 8 timeline, 9 contradictions | 1.1, 1.7, 2, 3, 5.3, 6 |
| CW | 0 method, 1 baseline, 2 request catalogue, 3 platforms, 4 forks, 5 pain points, 6 implications | 1, 4.1, 6, B, D |
| FC | 1 stack, 2 entities, 3 board page, 4 refresh, 5 chart types, 6 other pages, 7 sharing/images, 8 API calls, 9 gaps | 2.6, 2.7, 3, 4 |
| FU | 0 inventory, 1 session model, 2 account flows, 3 navigation, 4 channel list, 5 settings, 6 keys, 7 CSV, 8 monitors, 9 channel object, 10 legacy page, 11 helpers, 12 admin, 13 plans, 14 call list, 15 pain points | 2, 3, 4, 5, 7 |
| DF | 0 inventory, 1 model, 2 feature checklist, 3 ingest, 4 read, 5 management, 6 libraries, 7 plans/timeline, 8 terms, 9 usage, 12 doc history, 13 screenshots, 14 open questions, 15 addenda | 0.3, 4, 5, 6, D, E |
| SB | 0 scope, 1 wire surface, 2 timeline, 3 limits, 4 sample catalogue, 5 chart usage, 6 load model, 7 pain points, 8 open questions | 1, 5.3, B, D, E |
| CM | 0 outage timeline, 1 model, 2 ingest, 3 read, 4 management, 5 UI, 6 plans, 7 libraries, 8 usage and pain points | 1, 5, 6, D |

Facts from the notes that are deliberately not carried into this spec: personal names and handles, real keys and ids,
coordinates, verbatim UI/document wording, and frontend file-version digests (WB 7), which have no behavioural content.
Platform variety seen in the wild (ESP8266/ESP32/M5Stack family, Raspberry Pi and Pico W, micro:bit gateways, Spresense,
Ethernet shields, cellular modems, mruby/picoruby, QuickJS, Android, Unity, Apps Script: CW 3; fork survey showing no
fork changed host or added TLS: CW 4; management calls absent from all third-party code: CM 4; documented library call
signatures: DF 5, DF 6, AD 9) informs test selection only.


## Appendix H. Review log (review round 1, applied in revision 2)

Each issue was re-checked against the evidence by the reviser before acting. "Own check" gives what was found where it
differs from or adds to the reviewer's statement. No issue was rejected.

| # | Severity | Issue (short) | Result | What changed / own check |
|---|---|---|---|---|
| 1 | major | Zone-less `T`-form `created`/`start`/`end` defaulted to the instance zone against the only client evidence (UTC) | FIXED | C6 default is now UTC, option inverted to `compat.zoneless_t = utc / local`; space form stays instance zone; both cases in Appendix C item 6; C-02 rewritten and kept open (F.1). Own check: the Java sender converts to UTC and formats a zone-less ISO local string; the JST evidence concerns the space form only. |
| 2 | major | Native ids allocated as small integers collide with legacy ids of later imports | FIXED | `ids.native_start` = 1,000,000 for channels, boards, charts, users, notification targets (1.2, 2.11, C-34); chart ids importable; importer test "import after native objects exist" (C item 17). Own check: archive maxima are higher than the reviewer quoted (boards about 105,000, charts about 255,000; channels 3-5 digits, max about 77,000); 1,000,000 clears all; worst-case official request lines with a 7-digit id stay under 140 of the 180 buffer bytes. |
| 3 | major | Minimum interval shipped on (4000 ms) although the 403 is inferred and enforcement is contradicted | FIXED | Default `ingest.min_interval_ms = 0`; limit kept as opt-in abuse control and in compat-strict; C-07, 1.6, 1.11, 5.1, I7, C item 9 aligned. Own check: additionally, one surveyed client discards non-429 4xx without retry, so a rejection is silent loss. The "exempt disjoint field sets" fallback was not needed. |
| 4 | major | Raw space in the request target tagged [V] and required; `+` decoding could alter device keys | FIXED | T12 split: raw `:` required; raw space is T12a, optional, direct listener only, excluded from the proxy run (C items 14, 21); keys compared raw first, never `+`-decoded (T12, 1.8); guide note for MicroPython; C-36, F.16. Own check: the Python module concatenates `start`/`end` unencoded; no archived request has a raw space. The reviewer's statement about proxies answering 400 was not verified here and is recorded as such. |
| 5 | major | Provenance statements wrong; frontend-derived sections and the copied 64-colour table | FIXED | Conventions "Provenance" and Appendix D corrected; section 3 and 4 carry a source notice; UI constants demoted to (REF) with Tomoshibi's own values (tile margin, narrow-screen breakpoint, sort key and 6-tile limit, refresh timers, state lookup quirk, heat rounding, 109-character excerpt, placeholder size, default-chart layout, gauge ticks, map zoom, aggregation quirk). The demotion covers the constants so marked; other frontend-derived statements of 4.4-4.11 (option lists, validation rules, dialog fields) remain as feature descriptions under the section-level source notice and the owner's review; 4.6 rewritten as requirements plus a non-normative summary; A.2 hex table removed and replaced by an independently generated table from the documented description; C-35; F.14-15 extended. Owner sign-off cannot be obtained inside this revision and stays open. |
| 6 | minor | User-key format "never observed" | FIXED | C-21, 1.2, 2.1, F.8 record the 18-hex hint as [I]; generated keys are now 18 lower-case hex; lenient import kept. Own check: fixture constant is 18 lower-case hex characters; the 180-byte `delete_data` budget was recomputed (key + id digits + host <= 69). |
| 7 | minor | `dataperday` meaning and JST reset tagged [I] and open | FIXED | Tagged [V] in 1.6, 2.2, 5.1, C-16; removed from F.9; "up to 456" corrected to 1..1708; conformance item 16. Own check (recount): 14 capture pairs; 12 exact (incl. 1707 and 1708), 2 short by one or two rows (259 vs 261, 456 vs 457; the reviewer listed 259/260) because the captures were seconds apart; counts since UTC midnight are off by hundreds. |
| 8 | minor | C-11 "no selector unobserved"; R2 `cmnt` position pure [D] | FIXED | 2018 selector-less, key-less capture cited in 1.7 and C-11 (200, 8 rows, newest first; default count still open, F.5); `cmnt`-before-`created` upgraded to [I] in R2 with the two sources. |
| 9 | minor | No rule for slow / segmented request bodies | FIXED | T17 (exact Content-Length, >= 30 s read timeouts, never answer early, proxy config), T18 (`Expect: 100-continue`, marked as without evidence), raw-socket dribble test (C item 15). Own check: 30 ms pauses and the fixed 500 ms wait are in the library source. |
| 10 | minor | Trailing newline default off keeps a possible 30 s stall | FIXED | `compat.trailing_newline` default on for JSON success bodies (T7, C-17); timing check in C items 3-4; hardware measurement listed as open (F.17) because the stall length depends on the Arduino core, which is not in the corpus. |
| 11 | minor | (a) attached offset after a space-separated time not covered; (b) UTC space-form sender ignored, no option | FIXED | C7 covers `Z`/offset directly after the time with `T` or space; C8 keeps the space-separated offset; C-12 corrected; C-01 names the GNSS tracker; per-channel zone override C5a (auto / local / utc) for ingest, PUT and `start`/`end`. |
| 12 | minor | "3000 elements" guarantee inconsistent with the byte limits | FIXED | Body default raised to 2 MiB; byte limit declared the only hard limit; compat-strict overrides the size statement; 10,000-index cap dropped (1.3 I3, 1.4, 1.5, 1.6, 5.1, C-09). |
| 13 | minor | readKey and userKey both present: undefined | FIXED | 1.7 authorisation rewritten ("any valid credential"; owner level iff a valid owner/admin key or session); 1.8 shape rule; C item 13. |
| 14 | minor | URL shapes missing from 4.1 | FIXED | Added single-tile pages (chart, map, location, photo, number), `/ch/publicChannels.html`, `/usr/mailsent.html`, both `boardId=` and `board=`; framing setting. Own check: about 130 archived single-tile chart URLs (91 with `n=`, 39 with `date=`), plus a few photo and location ones; no `map.html` or `publicChannels.html` capture exists in the index (those rest on the notes). |
| 15 | minor | No redirect group for cloud-originated senders | FIXED | Appendix B.2 group D (public HTTPS endpoint or tunnel + callback URL edit; LAN-only instances cannot receive them). |
| 16 | minor | Kiosk auto-login broken by default without being listed as an exception | FIXED | S-03: secure default kept, per-user opt-in with a view-only session, explanation page offers the kiosk-link replacement; listed in B.1 and B.2 group E; 4.12 updated. |
| 17 | minor | Monitor input typing; inconsistent percent-decoding tolerance | FIXED | 2.9 typing rule (numbers or numeric strings in, numbers out; `notify` as id string), 3.5 rows, C item 19; the percent-decoding tolerance was dropped entirely (3.2, S-04) since decoding passwords would corrupt legitimate values and no known client uses these calls. |
| 18 | minor | "Channel creation creates the default board" tagged [V] | FIXED | 2.2 lifecycle now separates original [V: page-driven second step] from Tomoshibi [D: created inside `POST /channels` and on import]; `POST /boards {name, ch}` idempotent; default boards exempt from `maxBd`; 3.1, 3.3, 4.4, C-33, C item 18 reconciled. |
| 19 | minor | Narrow-screen order "top then left" vs the original key | FIXED | 4.5: Tomoshibi's own rule (`top`, `left`) tagged [D]; the original key recorded as (REF). |

Beyond the review: one conflicting observation found while re-checking evidence (a wrong write key answered with 404
according to one design note) was added to C-05 and F.3 without changing the decision.