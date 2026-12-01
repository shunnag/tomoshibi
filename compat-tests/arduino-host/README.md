<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Arduino host shim

Our own minimal implementation of the Arduino core, network and `String` APIs, written from the
public Arduino language reference and the ESP8266/ESP32 core documentation, so that the official
Arduino library can be compiled for a Linux host and run unmodified against a test server (DESIGN
19.1 layer 3, docs/dev/lab.md). The library has no licence: it is downloaded inside the lab's image
build only (`compat-tests/lab/clients/arduino/Dockerfile`), never committed, and never read.

| Path | Content |
|---|---|
| `include/`, `src/` | `Arduino.h` (timing on the real clock, `dtostrf`, `Serial` on standard error), `String`, `Print`, `Stream` (timed reads with `setTimeout`), `Client`, `IPAddress`, `WiFiClient` (POSIX socket), `WiFi`, `pgmspace.h` |
| `driver/ambient_lab.cpp` | lab driver: detects the library's methods at compile time, runs the scenarios, checks the server through an independent socket, prints `@@LAB` result lines |
| `selftest/selftest.cpp` | self-test of the shim (run by every lab build) |
| `build.sh` | `build.sh selftest OUT`, `build.sh library LIBDIR OUT` (C++17; diagnostics without source excerpts) |

Behaviour that matters for compatibility: `Stream` reads wait until the stream timeout when no
byte arrives (so a body without its trailing LF stalls `readStringUntil('\n')` exactly as SPEC T7
describes); `WiFiClient::read()` returns -1 at once when nothing is buffered and `connected()` stays
true while unread bytes remain after the peer closed, as on the ESP cores.

Run the self-test on a development machine: `CXX=c++ compat-tests/arduino-host/build.sh selftest /tmp/shim-selftest`.
