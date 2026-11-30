# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# Official Ambient Python module (CPython), installed at test time from the
# commit pinned in compat-tests/lab/clients.lock; never committed.
ARG IMAGE_PYTHON
FROM ${IMAGE_PYTHON}
ARG AMBIENT_PYTHON_REPO
ARG AMBIENT_PYTHON_COMMIT
ARG PY_REQUESTS_VERSION
RUN pip install --no-cache-dir --disable-pip-version-check --root-user-action=ignore \
      "requests==${PY_REQUESTS_VERSION}" "${AMBIENT_PYTHON_REPO}/archive/${AMBIENT_PYTHON_COMMIT}.tar.gz"
ENV AMBIENT_PYTHON_COMMIT=${AMBIENT_PYTHON_COMMIT}
COPY harness.py /lab/harness.py
ENTRYPOINT ["python", "-I", "/lab/harness.py"]
