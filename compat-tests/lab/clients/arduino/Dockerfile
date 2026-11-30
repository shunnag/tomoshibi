# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# Official Arduino library compiled for the host (build context:
# compat-tests/arduino-host). The library is downloaded here, at the commits
# pinned in compat-tests/lab/clients.lock, and exists only inside this build
# stage: it is never committed, and build.sh prints diagnostics without
# source excerpts.
ARG IMAGE_ALPINE

FROM ${IMAGE_ALPINE} AS build
RUN apk add --no-cache g++
COPY . /src/arduino-host
RUN CXX=g++ LDFLAGS=-static /src/arduino-host/build.sh selftest /tmp/selftest
ARG ARDUINO_LIB_REPO
ARG ARDUINO_V105_COMMIT
ARG ARDUINO_V002_COMMIT
RUN mkdir -p /lib/v105 /lib/v002 /out \
 && wget -qO- "${ARDUINO_LIB_REPO}/archive/${ARDUINO_V105_COMMIT}.tar.gz" | tar -xz --strip-components=1 -C /lib/v105 \
 && wget -qO- "${ARDUINO_LIB_REPO}/archive/${ARDUINO_V002_COMMIT}.tar.gz" | tar -xz --strip-components=1 -C /lib/v002
RUN CXX=g++ LDFLAGS=-static /src/arduino-host/build.sh library /lib/v105 /out/arduino-v1.0.5 \
 && CXX=g++ LDFLAGS=-static /src/arduino-host/build.sh library /lib/v002 /out/arduino-v0.0.2

FROM ${IMAGE_ALPINE}
COPY --from=build /out/ /usr/local/bin/
