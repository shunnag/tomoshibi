#!/usr/bin/env bash
# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# Client lab (DESIGN 19.1 layer 3, SPEC Appendix B; docs/dev/lab.md).
# Runs unmodified client libraries against a Tomoshibi server container on an
# isolated Docker network on which the server owns the original host name
# (network alias ambidata.io) and the legacy IP literal (54.65.206.59).
#
#   compat-tests/lab/run.sh          build, start, run every client, print the table
#   compat-tests/lab/run.sh clean    remove the lab's containers, network, volume and images
#
# Environment (all optional):
#   SERVER_BIN    Linux executable of the server under test (default: built from this tree)
#   SERVER_IMAGE  server image under test instead of a binary
#   SERVER_ARGS   arguments for the server container (default: serve --listen :80 --data /data)
#   SERVER_DATA   data directory inside the server container (default: /data)
#   LAB_CLIENTS   space-separated subset of: $ALL_CLIENTS (below)
#   LAB_FLAGS     flags for "labtool report", e.g. -allow-501 (make lab sets it)
#   LAB_KEEP      1: leave the server container, network and volume for inspection
#   LAB_CLIENT_TIMEOUT  seconds before a client container is killed (default 300)
#   GO            Go command (default: go)
#
# No bind mounts are used (remote and VM-based Docker daemons work): images
# are built from contexts, fixtures travel as an env file, results as
# container output. Nothing in the lab reaches the internet at run time: the
# lab network is --internal, and every download happens during image builds.
set -euo pipefail

ALL_CLIENTS="python micropython node-lib1 node-lib0 node-red arduino-v1.0.5 arduino-v0.0.2"

root=$(cd "$(dirname "$0")/../.." && pwd)
lab="$root/compat-tests/lab"
work="$root/.cache/lab"
GO=${GO:-go}
NET=tomoshibi-lab
SUBNET=54.65.206.0/24
GATEWAY=54.65.206.1
SERVER_IP=54.65.206.59
ALIAS=ambidata.io
VOLUME=tomoshibi-lab-data
SERVER=tomoshibi-lab-server
LABEL=tomoshibi-lab
IMG=tomoshibi-lab

say() { printf '== %s\n' "$*" >&2; }
die() {
  printf 'lab: %s\n' "$*" >&2
  exit 1
}

remove_runtime() {
  local ids
  ids=$(docker ps -aq --filter "label=$LABEL")
  if [ -n "$ids" ]; then
    # shellcheck disable=SC2086
    docker rm -f $ids >/dev/null 2>&1 || true
  fi
  docker network rm "$NET" >/dev/null 2>&1 || true
  docker volume rm "$VOLUME" >/dev/null 2>&1 || true
}

# shellcheck disable=SC2329 # invoked by the EXIT trap
teardown() {
  if [ "${LAB_KEEP:-0}" = 1 ]; then
    say "LAB_KEEP=1: left $SERVER, network $NET and volume $VOLUME (remove with: $0 clean)"
    return
  fi
  remove_runtime
}

if [ "${1:-}" = clean ]; then
  remove_runtime
  for i in tools server python micropython node arduino; do docker rmi -f "$IMG/$i:local" >/dev/null 2>&1 || true; done
  rm -rf "$work"
  say "lab removed"
  exit 0
fi

command -v docker >/dev/null 2>&1 || die "docker is required"
docker info >/dev/null 2>&1 || die "the Docker daemon is not reachable"
arch=$(docker version --format '{{.Server.Arch}}')
case "$arch" in amd64 | arm64) ;; *) die "unsupported Docker architecture: $arch" ;; esac

# Pins: KEY=VALUE lines, exported so that "--build-arg KEY" picks them up.
while IFS='=' read -r key value; do
  case "$key" in '' | \#*) continue ;; esac
  export "$key=$value"
done <"$lab/clients.lock"

clients=${LAB_CLIENTS:-$ALL_CLIENTS}
for c in $clients; do
  case " $ALL_CLIENTS " in *" $c "*) ;; *) die "unknown client $c (known: $ALL_CLIENTS)" ;; esac
done
want() { case " $clients " in *" $1 "*) return 0 ;; esac; return 1; }

mkdir -p "$work/ctx" "$work/results" "$work/build"
rm -f "$work/results/"* "$work/build/"* "$work/ctx/"*
cd "$root"

# ---------------------------------------------------------------- build
say "cross-compiling labtool for linux/$arch"
GOOS=linux GOARCH=$arch CGO_ENABLED=0 "$GO" build -trimpath -o "$work/ctx/labtool" ./compat-tests/lab/labtool
if [ -n "${SERVER_IMAGE:-}" ]; then
  server_image=$SERVER_IMAGE
  say "server under test: image $server_image"
else
  if [ -n "${SERVER_BIN:-}" ]; then
    "$GO" run ./compat-tests/lab/labtool checkbin -arch "$arch" "$SERVER_BIN" || die "SERVER_BIN is not usable"
    cp "$SERVER_BIN" "$work/ctx/tomoshibi"
    say "server under test: $SERVER_BIN"
  else
    rev=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
    say "server under test: cross-compiling ./cmd/tomoshibi ($rev) for linux/$arch"
    GOOS=linux GOARCH=$arch CGO_ENABLED=0 "$GO" build -trimpath -ldflags "-X main.version=$rev" \
      -o "$work/ctx/tomoshibi" ./cmd/tomoshibi
  fi
  server_image=$IMG/server:local
fi

# build NAME TAG DOCKERFILE CONTEXT [--build-arg KEY ...]: the build log goes
# to .cache/lab/build/NAME.log; failure is reported, not fatal, for clients.
build() {
  local name=$1 tag=$2 file=$3 ctx=$4
  shift 4
  say "building image $tag"
  if docker build --progress=plain -t "$tag" -f "$file" "$@" "$ctx" >"$work/build/$name.log" 2>&1; then
    return 0
  fi
  tail -n 25 "$work/build/$name.log" >&2
  return 1
}

build tools "$IMG/tools:local" "$lab/server/Dockerfile" "$work/ctx" --target tools --build-arg IMAGE_ALPINE ||
  die "cannot build the tools image"
if [ -z "${SERVER_IMAGE:-}" ]; then
  build server "$IMG/server:local" "$lab/server/Dockerfile" "$work/ctx" --target server --build-arg IMAGE_ALPINE ||
    die "cannot build the server image"
fi

broken=""
if want python; then
  build python "$IMG/python:local" "$lab/clients/python/Dockerfile" "$lab/clients/python" \
    --build-arg IMAGE_PYTHON --build-arg AMBIENT_PYTHON_REPO --build-arg AMBIENT_PYTHON_COMMIT \
    --build-arg PY_REQUESTS_VERSION || broken="$broken python"
fi
if want micropython; then
  build micropython "$IMG/micropython:local" "$lab/clients/micropython/Dockerfile" "$lab/clients/micropython" \
    --build-arg IMAGE_ALPINE --build-arg MICROPYTHON_REPO --build-arg MICROPYTHON_COMMIT \
    --build-arg AMBIENT_PYTHON_REPO --build-arg AMBIENT_PYTHON_COMMIT || broken="$broken micropython"
fi
if want node-lib1 || want node-lib0 || want node-red; then
  build node "$IMG/node:local" "$lab/clients/node/Dockerfile" "$lab/clients/node" \
    --build-arg IMAGE_NODE --build-arg AMBIENT_LIB_V1 --build-arg AXIOS_VERSION --build-arg QS_VERSION \
    --build-arg AMBIENT_LIB_V0 --build-arg REQUEST_VERSION --build-arg NODE_RED_AMBIENT ||
    broken="$broken node-lib1 node-lib0 node-red"
fi
if want arduino-v1.0.5 || want arduino-v0.0.2; then
  build arduino "$IMG/arduino:local" "$lab/clients/arduino/Dockerfile" "$root/compat-tests/arduino-host" \
    --build-arg IMAGE_ALPINE --build-arg ARDUINO_LIB_REPO --build-arg ARDUINO_V105_COMMIT \
    --build-arg ARDUINO_V002_COMMIT || broken="$broken arduino-v1.0.5 arduino-v0.0.2"
fi

# -------------------------------------------------------------- network
remove_runtime
trap teardown EXIT
taken=$(docker network ls -q | xargs docker network inspect --format '{{.Name}} {{range .IPAM.Config}}{{.Subnet}} {{end}}' 2>/dev/null |
  grep -F "54.65.206." || true)
[ -z "$taken" ] || die "another Docker network already uses $SUBNET: $taken"
say "network $NET: $SUBNET, internal (no route out); server $SERVER_IP, alias $ALIAS"
docker network create --driver bridge --internal --subnet "$SUBNET" --gateway "$GATEWAY" \
  --label "$LABEL" "$NET" >/dev/null
docker volume create --label "$LABEL" "$VOLUME" >/dev/null

say "seeding the fixtures"
docker run --rm --label "$LABEL" --network none -v "$VOLUME:/data" "$IMG/tools:local" \
  seed -data /data -host "$ALIAS" -ip "$SERVER_IP" >"$work/fixtures.env"

say "starting the server"
# shellcheck disable=SC2086
docker run -d --name "$SERVER" --label "$LABEL" --network "$NET" --ip "$SERVER_IP" --network-alias "$ALIAS" \
  -v "$VOLUME:${SERVER_DATA:-/data}" "$server_image" ${SERVER_ARGS:-serve --listen :80 --data /data} >/dev/null
if ! docker run --rm --label "$LABEL" --network "$NET" "$IMG/tools:local" wait -url "http://$ALIAS/healthz" -timeout 60s; then
  docker logs "$SERVER" 2>&1 | tail -n 30 >&2
  die "the server did not answer http://$ALIAS/healthz"
fi

# -------------------------------------------------------------- clients
# run_client NAME IMAGE [docker run options...] -- [command...]
run_client() {
  local name=$1 image=$2 rc=0 wd
  shift 2
  local opts=()
  while [ $# -gt 0 ] && [ "$1" != -- ]; do
    opts+=("$1")
    shift
  done
  [ $# -eq 0 ] || shift
  local out="$work/results/$name.log"
  case " $broken " in *" $name "*)
    printf '@@LAB {"client":"%s","scenario":"(build)","result":"ERROR","detail":"image build failed: see .cache/lab/build/"}\n' "$name" >"$out"
    return
    ;;
  esac
  say "client $name"
  docker run --rm --name "tomoshibi-lab-$name" --label "$LABEL" --network "$NET" \
    --env-file "$work/fixtures.env" -e "LAB_CLIENT=$name" ${opts[@]+"${opts[@]}"} "$image" "$@" >"$out" 2>"$work/results/$name.stderr" &
  local pid=$!
  (
    for _ in $(seq "${LAB_CLIENT_TIMEOUT:-300}"); do
      sleep 1
      kill -0 "$pid" 2>/dev/null || exit 0
    done
    docker kill "tomoshibi-lab-$name" >/dev/null 2>&1 || true
  ) &
  wd=$!
  wait "$pid" || rc=$?
  kill "$wd" 2>/dev/null || true
  wait "$wd" 2>/dev/null || true
  if [ "$rc" -ne 0 ]; then
    printf '@@LAB {"client":"%s","scenario":"(container)","result":"ERROR","detail":"container exited with status %s; see .cache/lab/results/%s.stderr"}\n' \
      "$name" "$rc" "$name" >>"$out"
  fi
}

want python && run_client python "$IMG/python:local" --
want micropython && run_client micropython "$IMG/micropython:local" --
want node-lib1 && run_client node-lib1 "$IMG/node:local" -- /lab/lib1.js
want node-lib0 && run_client node-lib0 "$IMG/node:local" -- /lab/lib0.js
want node-red && run_client node-red "$IMG/node:local" -- /lab/nodered.js
want arduino-v1.0.5 && run_client arduino-v1.0.5 "$IMG/arduino:local" -e LAB_PREFIX=A105 \
  -e "LAB_VERSION=$ARDUINO_V105_TAG @ ${ARDUINO_V105_COMMIT:0:7}" -- /usr/local/bin/arduino-v1.0.5
want arduino-v0.0.2 && run_client arduino-v0.0.2 "$IMG/arduino:local" -e LAB_PREFIX=A002 \
  -e "LAB_VERSION=$ARDUINO_V002_TAG @ ${ARDUINO_V002_COMMIT:0:7}" -- /usr/local/bin/arduino-v0.0.2

docker logs "$SERVER" >"$work/results/server.txt" 2>&1 || true

# --------------------------------------------------------------- report
echo
status=0
# shellcheck disable=SC2086
"$GO" run ./compat-tests/lab/labtool report ${LAB_FLAGS:-} -expect "$(echo $clients | tr ' ' ',')" "$work/results/"*.log || status=$?
echo
say "logs: .cache/lab/results (client output, server.txt), .cache/lab/build (image builds)"
exit "$status"
