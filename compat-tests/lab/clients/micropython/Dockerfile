# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# Official Ambient module on the MicroPython unix port. MicroPython is built
# from the commit pinned in compat-tests/lab/clients.lock (without TLS and
# btree, which the module does not use); urequests comes from the
# micropython-lib revision that MicroPython pins as a submodule; ambient.py
# from the pinned module commit. All downloaded at build time, never committed.
ARG IMAGE_ALPINE

FROM ${IMAGE_ALPINE} AS build
RUN apk add --no-cache build-base libffi-dev pkgconf python3 git linux-headers
ARG MICROPYTHON_REPO
ARG MICROPYTHON_COMMIT
RUN git init -q /mpy && cd /mpy && git remote add origin "${MICROPYTHON_REPO}" \
 && git fetch -q --depth 1 origin "${MICROPYTHON_COMMIT}" && git checkout -q FETCH_HEAD \
 && make -C mpy-cross -j4 >/dev/null && make -C ports/unix submodules >/dev/null \
 && make -C ports/unix -j4 MICROPY_PY_BTREE=0 MICROPY_PY_SSL=0 MICROPY_SSL_MBEDTLS=0 >/dev/null
ARG AMBIENT_PYTHON_REPO
ARG AMBIENT_PYTHON_COMMIT
RUN mkdir -p /lab/lib /tmp/ambient \
 && cp -R /mpy/lib/micropython-lib/python-ecosys/requests/requests /lab/lib/ \
 && cp /mpy/lib/micropython-lib/micropython/urequests/urequests.py /lab/lib/ \
 && wget -qO- "${AMBIENT_PYTHON_REPO}/archive/${AMBIENT_PYTHON_COMMIT}.tar.gz" | tar -xz --strip-components=1 -C /tmp/ambient \
 && cp /tmp/ambient/ambient.py /lab/lib/

FROM ${IMAGE_ALPINE}
RUN apk add --no-cache libffi
COPY --from=build /mpy/ports/unix/build-standard/micropython /usr/local/bin/micropython
COPY --from=build /lab/lib /lab/lib
COPY harness_mpy.py /lab/lib/harness_mpy.py
ARG AMBIENT_PYTHON_COMMIT
ENV AMBIENT_PYTHON_COMMIT=${AMBIENT_PYTHON_COMMIT} MICROPYPATH=.frozen:/lab/lib
ENTRYPOINT ["micropython", "/lab/lib/harness_mpy.py"]
