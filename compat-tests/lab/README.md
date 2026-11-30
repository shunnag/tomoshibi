<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Client lab (layer 3)

Runs unmodified client libraries against a Tomoshibi container on an isolated Docker network where
the server answers for the original host name and the legacy IP literal (DESIGN 19.1). Clients are
fetched at pinned revisions at test time and never committed. How to run it and how the network
trick works: [docs/dev/lab.md](../../docs/dev/lab.md).

| Path | Content |
|---|---|
| `run.sh` | builds the images, creates the network, seeds and starts the server, runs the clients, prints the table (`make lab`) |
| `clients.lock` | every pinned version: base images, client libraries and their dependencies |
| `labtool/` | Go helper: `seed` (fixtures), `wait` (health), `checkbin` (SERVER_BIN), `report` (table and exit status) |
| `server/Dockerfile` | lab images for labtool and the server under test |
| `clients/python/` | official Python module on CPython: image and harness |
| `clients/micropython/` | the same module on the MicroPython unix port: image and harness |
| `clients/node/` | npm `ambient-lib` 1.0.x and 0.1.x, `node-red-contrib-ambient`: image and harnesses |
| `clients/arduino/` | official Arduino library compiled with `../../arduino-host` |
