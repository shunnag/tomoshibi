<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Client lab (compat-tests/lab)

The client lab is layer 3 of the compatibility harness (DESIGN 19.1): it runs **unmodified** official
and popular client libraries of the original service against a Tomoshibi server and prints one
PASS/FAIL row per client call. The vectors (layer 1) prove the bytes; the lab proves that real
clients, with their own request builders and response parsers, get what they expect.

## Running it

```sh
make lab                                  # build everything from this tree, run every client
make lab LAB_CLIENTS="python arduino-v1.0.5"   # a subset (names below)
make lab SERVER_BIN=bin/tomoshibi-linux   # test a given server binary (Linux, same CPU as the Docker daemon)
make lab SERVER_IMAGE=tomoshibi:dev       # test a given server image (see SERVER_ARGS below)
make lab LAB_FLAGS=                       # strict: FAIL rows answered 501 fail the run too
make lab-clean                            # remove the lab's containers, network, volume, images and .cache/lab
```

Requirements: Docker (Docker Desktop, Colima, or a Linux engine with BuildKit), Go 1.27, and internet
access while the images are built. The lab uses no bind mounts, so VM-based and remote Docker
daemons work. The first run downloads the base images and the clients (a few minutes); later runs
reuse the build cache.

Environment knobs of `compat-tests/lab/run.sh` (the Makefile passes them through):

| Variable | Meaning |
|---|---|
| `SERVER_BIN` | Linux executable to test. It is checked with `labtool checkbin` (ELF, CPU of the Docker daemon). Build one with `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o bin/tomoshibi-linux ./cmd/tomoshibi`. Default: the lab cross-compiles `./cmd/tomoshibi` itself. |
| `SERVER_IMAGE` | Image to test instead of a binary. The lab seeds a volume and mounts it at `SERVER_DATA` (default `/data`) and runs the image with `SERVER_ARGS` (default `serve --listen :80 --data /data`). The seed makes the data directory writable for any user, so non-root images work. |
| `LAB_CLIENTS` | Space-separated subset of `python micropython node-lib1 node-lib0 node-red arduino-v1.0.5 arduino-v0.0.2`. |
| `LAB_FLAGS` | Flags of `labtool report`. `make lab` sets `-allow-501` (see "Reading the table"). |
| `LAB_KEEP=1` | Keep the server container, network and volume after the run (`docker logs tomoshibi-lab-server`); `make lab-clean` removes them. |
| `LAB_CLIENT_TIMEOUT` | Seconds before a client container is killed (default 300). |

Outputs in `.cache/lab/` (git-ignored): `results/<client>.log` (result lines), `results/<client>.stderr`,
`results/server.txt` (server log), `build/<image>.log` (image builds), `fixtures.env`.

## The network trick

Real clients hard-code where they send: the Arduino library since v0.0.3, the Python module and
most hand-written firmware use `http://ambidata.io` (SPEC B.2 group A); the Arduino library up to
v0.0.2, the npm 0.1.x library and the Node-RED node use the literal address `http://54.65.206.59`
(group B). The lab reproduces both redirect methods of the migration guide inside Docker, without
touching a client:

```text
docker network "tomoshibi-lab"  --internal, subnet 54.65.206.0/24, gateway .1
  tomoshibi-lab-server   --ip 54.65.206.59   --network-alias ambidata.io
  tomoshibi-lab-<client> (one container per client, run in turn)
```

- **Host name (group A, "local DNS override").** Docker's embedded DNS answers the network alias
  `ambidata.io` with the server's address, the way a router or Pi-hole override would on a site.
- **IP literal (group B, "static route / destination NAT").** The network's own subnet contains the
  legacy address, so packets to `54.65.206.59:80` reach the server directly, as a static route on
  the site router would deliver them.
- **Isolation.** The network is created with `--internal`: it has no route to the internet, so no
  request of a client can ever reach the real host behind that name or address (CLEANROOM.md:
  nothing in Tomoshibi contacts the original service). All downloads happen while the images are
  built, before any client runs. Each client first runs a `preflight` scenario that checks, from
  its own runtime, that `ambidata.io` resolves to `54.65.206.59` and that `/healthz` answers by
  name and by address; that row also proves that requests reach the server for clients that ignore
  the HTTP status.
- **HTTPS-only clients (group C).** The npm `ambient-lib` 1.0.x defaults to
  `https://ambidata.io`. The lab does **not** create a certificate for that name, not even from a
  lab-only CA (CLEANROOM.md rule 6, SPEC S-16); it uses the library's documented `host` property
  and sets it to `http://ambidata.io`: the migration guide tells users to set it to `http://`
  followed by the Tomoshibi address, and the lab uses the name `ambidata.io` as that address
  (SPEC B.2, "JS: assign host").

The lab refuses to start when another Docker network already uses `54.65.206.0/24`; it removes its
own network, volume and containers on exit (unless `LAB_KEEP=1`).

## Clients and scenarios

Versions are pinned in `compat-tests/lab/clients.lock` (base images by multi-arch digest, git
sources by commit, npm and PyPI packages by exact version). Clients are downloaded when the images
are built and are never committed (CLEANROOM.md rule 5).

| Client (`LAB_CLIENTS` name) | How it runs | Scenarios |
|---|---|---|
| Official Python module, newest commit (`python`) | CPython image; `pip install` of the commit archive; our `harness.py` | `send`, `bulk_send` (= `send(list)`), `read_n`, `read_date`, `read_range`, `getprop`, `putcmnt`, `sethide`, `delete_data` |
| The same module on the MicroPython unix port v1.29.0 (`micropython`) | MicroPython built from source; `urequests` from the micropython-lib revision it bundles; our `harness_mpy.py` | as `python` minus `delete_data`; `read_range` is XFAIL when the server rejects its raw-space target (see below) |
| npm `ambient-lib` 1.0.4 (`node-lib1`) | Node image; host property set to `http://ambidata.io` | `send`, `bulk_send`, `read_n`, `read_date`, `read_range` |
| npm `ambient-lib` 0.1.5 (`node-lib0`) | Node image; built-in IP literal | `send`, `bulk_send`, `read_n`, `read_date`, `read_range` |
| npm `node-red-contrib-ambient` 0.0.4 (`node-red`) | the unmodified node module loaded into a minimal stand-in of the Node-RED runtime API (`createNode`, `registerType`, `input`, `status`, `error`) | `send` |
| Official Arduino library v1.0.5 (`arduino-v1.0.5`) | compiled for Linux with `compat-tests/arduino-host`; host name | `send`, `bulk_send`, `read`, `getchannel`, `read_wrong_key`, `getchannel_wrong_key`, `delete_data` |
| Official Arduino library v0.0.2 (`arduino-v0.0.2`) | same; IP literal era | the same list; `read`, `getchannel` and their `_wrong_key` variants are SKIP (not in that version) |

Every client also runs `preflight` first. Each scenario asserts what the client itself reports
(return value, status code, delivered rows, timing for the Arduino read-until-LF calls) **and** what
the server stored, through an independent `GET /api/v2/channels/<ch>/data` over a plain socket.

Notes on individual clients:

- **Python.** The module at the pinned commit has no `bulk_send()` and no `delete_data()`; the bulk
  form is `send()` with a list (one `/dataarray` request), and `delete_data` is reported as SKIP. It
  reverses read results (SPEC 1.7), so expectations are reversed too. `read()`/`getprop()` raise on a
  non-JSON body; the harness reports the module's `r.status_code` in that case.
- **MicroPython.** The module's MicroPython path sends `HTTP/1.0` through `urequests` and puts the
  `start`/`end` values into the request target unencoded, so `read_range` sends a raw space in the
  target: SPEC T12a, which the SPEC makes optional (best effort, built-in listener only). When the
  server rejects that request (an HTTP error status) the row is reported as `XFAIL`, as optional
  vectors are; wrong rows after an accepted request are a real `FAIL`. Stock `net/http`
  answers it with 400 before any handler runs; the request-head repair of ADR 0001 is meant to fix it.
- **npm 1.0.x** never calls its callback on an HTTP error; it only logs the error. The harness
  captures that log output to obtain the status, and times out after 15 s otherwise.
- **Node-RED node** and **Arduino `send()`** ignore the HTTP status by design (SPEC 1.11); their verdict
  comes from the read-back. The Arduino library also refuses sends less than 4999 ms apart, so the
  driver spaces its sends by 5.2 s.
- **Arduino.** The library has no licence: it is downloaded inside the image build only, compiled
  with `-fno-diagnostics-show-caret` so that build logs never quote it, and nobody on the project
  reads it. `compat-tests/arduino-host` is our own implementation of the Arduino `String`, `Print`,
  `Stream`, `Client`, `IPAddress`, `WiFiClient` and `WiFi` APIs written from the public Arduino
  reference; its driver (`driver/ambient_lab.cpp`) detects at compile time which methods a library
  version offers (C++17 expression SFINAE), so one driver builds against every tag. `read` and
  `getchannel` fail when the call takes as long as its timeout: that is the stall of SPEC T7/C-17 when
  a body has no trailing LF. `getchannel` uses the 20-byte key buffer of the documented usage (C-03).
  `read_wrong_key` (a wrong read key on a private channel) and `getchannel_wrong_key` (a wrong user
  key) expect the call to fail with 403 **in under 1 s** (the driver's call timeout is 5 s): the library
  reads a non-200 body up to LF as well, so an error body without LF stalls it for the whole timeout
  (SPEC amendment A1). They also send the same request over a plain socket and check that the error
  body ends with LF.

## Fixtures

`labtool seed` (run in a container on the lab volume before the server starts) creates user 70001
and five channels per client: `W` receives sends, `R` holds five fixture points for reads, `A` the same
points for `putcmnt`/`sethide`, `D` the same points for `delete_data`, `G` has a device key for
`getchannel`. Ids are legacy-range imports (`711xx` Python, `712xx` npm 1.0.x, `713xx` npm 0.1.x,
`714xx` Node-RED, `715xx` Arduino v1.0.5, `716xx` Arduino v0.0.2, `717xx` MicroPython); keys come from
`compat-tests/synthetic-allowlist.txt`. The fixture points straddle the instance-zone day
2026-11-30 (Asia/Tokyo) so that `date=` and zone-less `start`/`end` reads have exact expected lists;
`labtool seed` computes those lists and passes everything to the clients as an env file
(`.cache/lab/fixtures.env`). While the store's point methods are stubs the points cannot be
stored; the seed then prints a warning, sets `LAB_SEEDED=0`, and the read rows say so.

## Reading the table

```text
CLIENT          VERSION                 SCENARIO   RESULT  HTTP  MS    DETAIL
python          0.2.1 @ e3f97b8         send       FAIL    501   12    send(): status_code 501; read-back HTTP 501 Not Implemented
```

- `PASS`: the client got what it expects and the server stored the right data.
- `FAIL`: an assertion failed; `HTTP` is the first non-200 status seen (reported by the client or by
  the read-back), `200` when the exchange worked but the content was wrong.
- `XFAIL`: an optional scenario (best-effort behaviour such as T12a) failed; it never fails the run.
- `SKIP`: the client version has no such call.
- `ERROR`: the lab itself did not work (image build, DNS, connection, timeout, crashed harness, a
  planned scenario without result). Always fails the run.

Exit status: non-zero on any `ERROR`, on any `FAIL` whose status is not 501, and, without
`-allow-501`, on any `FAIL`. In M1 the `/api/v2` handlers answer 501, so `make lab` passes
`-allow-501` and every FAIL must carry HTTP 501; once the handlers exist, any FAIL is a real
incompatibility. A failure in this layer outranks inference in the SPEC (DESIGN 19.1): record it in
`spec/open-questions.md` and report it to the orchestrator.

## Result line protocol

Harnesses write lines `@@LAB {json}` to standard output; other output is ignored:

```json
{"client":"python","version":"0.2.1 @ e3f97b8","plan":["preflight","send"]}
{"client":"python","version":"0.2.1 @ e3f97b8","scenario":"send","result":"FAIL","http":501,"ms":12,"detail":"..."}
```

`"optional": true` on a result line turns a `FAIL` into `XFAIL`.

A planned scenario without a result line becomes an `ERROR` row, so a harness that crashes half-way
cannot pass silently. `run.sh` adds an `ERROR` line when a container exits non-zero or an image
fails to build.

## CI

`.github/workflows/compat-lab.yml` runs the lab on `ubuntu-latest` nightly, on demand (input `strict`
runs with `LAB_FLAGS=`) and on pull requests to `main`, and uploads `.cache/lab/results` as an
artifact. The server under test is the shipped image: the workflow builds `deploy/docker/Dockerfile`
for `linux/amd64` and runs `make lab SERVER_IMAGE=tomoshibi:lab`.

## Adding a client

1. Pin it in `clients.lock`; download it in a Dockerfile under `clients/<name>/` (never into the
   repository).
2. Write a harness that prints a plan line and one result line per scenario, checks the client's own
   report and the stored data, and reads its fixtures from the env file (add a client prefix and
   channels in `labtool/seed.go`).
3. Add it to `ALL_CLIENTS` and to the run section of `run.sh`, and to the tables above.
