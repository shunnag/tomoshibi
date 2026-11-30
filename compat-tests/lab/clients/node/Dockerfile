# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# npm clients, installed at test time at the versions pinned in
# compat-tests/lab/clients.lock; never committed. Each client gets its own
# node_modules so that their dependency trees do not mix.
ARG IMAGE_NODE
FROM ${IMAGE_NODE}
ARG AMBIENT_LIB_V1
ARG AXIOS_VERSION
ARG QS_VERSION
ARG AMBIENT_LIB_V0
ARG REQUEST_VERSION
ARG NODE_RED_AMBIENT
ENV NPM_CONFIG_AUDIT=false NPM_CONFIG_FUND=false NPM_CONFIG_UPDATE_NOTIFIER=false NPM_CONFIG_LOGLEVEL=error
WORKDIR /lab
RUN mkdir lib1 lib0 nodered \
 && cd /lab/lib1 && npm install --omit=dev "ambient-lib@${AMBIENT_LIB_V1}" "axios@${AXIOS_VERSION}" "qs@${QS_VERSION}" \
 && cd /lab/lib0 && npm install --omit=dev "ambient-lib@${AMBIENT_LIB_V0}" "request@${REQUEST_VERSION}" \
 && cd /lab/nodered && npm install --omit=dev "node-red-contrib-ambient@${NODE_RED_AMBIENT}" "request@${REQUEST_VERSION}"
COPY common.js lib1.js lib0.js nodered.js /lab/
ENTRYPOINT ["node"]
