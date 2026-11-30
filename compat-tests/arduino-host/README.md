<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Arduino host shim (milestone M1 W9)

Our own minimal implementation of the Arduino network and String APIs, written from public API
documentation, so that the official Arduino library can be compiled for the host and run unmodified
against a test server (DESIGN 19.1 layer 3). The library itself is fetched at test time and never
committed. Nothing is here yet.
