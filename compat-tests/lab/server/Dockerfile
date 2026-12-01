# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# Lab images built by compat-tests/lab/run.sh from binaries it cross-compiles
# into the build context: "tools" (labtool: seed, wait) and "server" (tools
# plus the tomoshibi binary under test). Not a deployment image (deploy/).
ARG IMAGE_ALPINE

FROM ${IMAGE_ALPINE} AS tools
COPY labtool /usr/local/bin/labtool
ENTRYPOINT ["/usr/local/bin/labtool"]

FROM tools AS server
COPY tomoshibi /usr/local/bin/tomoshibi
EXPOSE 80
ENTRYPOINT ["/usr/local/bin/tomoshibi"]
CMD ["serve", "--listen", ":80", "--data", "/data"]
