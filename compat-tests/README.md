<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# compat-tests

Compatibility harness of the device API `/api/v2` (DESIGN 19.1).

| Path | Content | Owner |
|---|---|---|
| `vectors/` | byte-level vectors (YAML), format in docs/dev/vectors.md | orchestrator only |
| `runner/` | runner command (in-process and TCP modes) | M0, then W8 |
| `runner/vector/` | format, loader, request builder, response checks, in-memory pipe | M0, then W8 |
| `spike/s1/` | wire spike S1 (docs/adr/0001-wire-layer.md) | orchestrator |
| `sim/` | device parser simulators (layer 2) | M1 W8 |
| `lab/` | real unmodified clients in Docker (layer 3) | M1 W9 |
| `arduino-host/` | host shim to compile the official Arduino library for tests | M1 W9 |
| `synthetic-allowlist.txt` | synthetic keys allowed by the clean-room scan | orchestrator |

The reverse-proxy matrix (`proxy/`) is deferred (docs/ROADMAP.md).
