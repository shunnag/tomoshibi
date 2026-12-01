#!/usr/bin/env bash
# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# Smoke test of a built container image (make container-smoke; CI job
# "container"). Over a real TCP port published by Docker:
#
#   1. the image starts as shipped (its own CMD, fresh volume) and answers
#      /healthz and the web UI;
#   2. the transport set: every vector with -transport-only (no pre-state;
#      the transport invariants of SPEC 1.1 on every response);
#   3. the seeded set: each vector of SEEDED (below) with every check, run
#      against the image started on a data directory that "runner -seed"
#      wrote for that vector. The seed runs inside the image under test as
#      its own user, so the server opens the data directory it would own.
#
# Why not the full set with pre-state: every vector pins a fake server
# clock (given.clock) and many assert values derived from it (arrival
# timestamps, lastpost, day counters, advance_ms between steps). A shipped
# image has a real clock and must not get a test clock, and the vectors
# reuse channel ids with conflicting pre-state. The in-process run ("make
# vectors") covers the full set; this run covers the shipped image, its
# runtime user and its data volume.
#
#   scripts/container-smoke.sh IMAGE
#
# Environment: GO (default go), SMOKE_NAME (prefix of the Docker names,
# default tomoshibi-smoke). No bind mounts, so VM-based Docker daemons work;
# the published ports must reach 127.0.0.1 of this machine.
set -euo pipefail

image=${1:?usage: scripts/container-smoke.sh IMAGE}
GO=${GO:-go}
name=${SMOKE_NAME:-tomoshibi-smoke}
label=$name
volume=$name-fixtures

# The seeded set: vectors whose expectations do not depend on the server's
# clock. Rule: no step stores a point that the server accepts (an accepted
# post stamps arrival time, lastpost and the day counter), no advance_ms,
# no rate limits, and every read selects by count, by calendar days or by
# a closed range (an open range ends at the server's now, so
# c08-open-range is out). Reads, getchannel, the channel shapes (their
# timestamps come from the seed), annotations by explicit created,
# rejected writes, CORS and the raw space repair qualify. Full ids on
# purpose: a new vector joins only after it has been checked against the
# rule.
SEEDED="
c03-arduino-read-n1 c03-fixed-pattern c03-no-trailing-newline c03-read-n3000
c04-devkey-case-insensitive c04-devkey-errors c04-devkey-percent-decoded
c04-devkey-plus-percent-raw c04-getchannel-full c04-getchannel-level1
c08-date-instance-day c08-days-mode c08-empty-channel c08-latest-skip
c08-precedence c08-public-no-selector-no-key c08-range-inclusive c08-row-cap
c08-start-end-zones c08-unknown-params-ignored
c09-evaluation-order c09-invalid-json c09-not-found c09-wrong-write-key
c10-put-comment c10-put-duplicate-timestamp c10-put-empty-comment-removes
c10-put-errors c10-put-no-match
c11-delete-errors c12-cors
c13-channel-list c13-credential-combinations c13-owner-shape
c13-public-channel-keyless c13-public-shape
c21-raw-space-in-target
"

root=$(cd "$(dirname "$0")/.." && pwd)
work="$root/.cache/container-smoke"
cd "$root"

say() { printf '== %s\n' "$*" >&2; }
die() {
  printf 'container-smoke: %s\n' "$*" >&2
  exit 1
}

remove_runtime() {
  local ids
  ids=$(docker ps -aq --filter "label=$label")
  if [ -n "$ids" ]; then
    # shellcheck disable=SC2086
    docker rm -f -v $ids >/dev/null 2>&1 || true
  fi
  docker volume rm "$volume" >/dev/null 2>&1 || true
}

command -v docker >/dev/null 2>&1 || die "docker is required"
command -v curl >/dev/null 2>&1 || die "curl is required"
docker image inspect "$image" >/dev/null 2>&1 || die "no image $image (build it first: make docker)"
# The image's own platform (os/arch[/variant]): containers run on it, and
# the seeding runner is built for it.
platform=$(docker image inspect --format '{{.Os}}/{{.Architecture}}/{{.Variant}}' "$image")
platform=${platform%/}
os=${platform%%/*}
rest=${platform#*/}
arch=${rest%%/*}
variant=""
[ "$rest" = "$arch" ] || variant=${rest#*/}
remove_runtime
trap remove_runtime EXIT
mkdir -p "$work"

# start NAME [docker run options...] -- [arguments...]: starts the image
# with port 8080 published on a free port of 127.0.0.1, waits for /healthz
# and sets $port.
start() {
  local cname=$1
  shift
  local opts=()
  while [ $# -gt 0 ] && [ "$1" != -- ]; do
    opts+=("$1")
    shift
  done
  [ $# -eq 0 ] || shift
  docker run -d --name "$cname" --label "$label" --platform "$platform" -p 127.0.0.1::8080 \
    ${opts[@]+"${opts[@]}"} "$image" "$@" >/dev/null
  port=$(docker port "$cname" 8080/tcp | head -n 1)
  port=${port##*:}
  for _ in $(seq 1 60); do
    if curl -fsS --max-time 2 "http://127.0.0.1:$port/healthz" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.5
  done
  docker logs "$cname" 2>&1 | tail -n 30 >&2
  die "$cname did not answer /healthz on 127.0.0.1:$port"
}

stop() { docker rm -f -v "$1" >/dev/null 2>&1 || true; }

# expect_summary OUTPUT PASS: the runner's summary line must be exactly
# "PASS n  FAIL 0  XFAIL 0  SKIP 0" (a SKIP would mean a vector silently
# did not run).
expect_summary() {
  if ! grep -qx "PASS $2  FAIL 0  XFAIL 0  SKIP 0" <<<"$1"; then
    printf '%s\n' "$1" >&2
    return 1
  fi
}

say "runner for this machine"
"$GO" build -o "$work/runner" ./compat-tests/runner
total=$(find compat-tests/vectors -name '*.yaml' | wc -l | tr -d ' ')

# ---------------------------------------------------------------- 1. start
say "starting $image as shipped"
start "$name-server" --
health=$(curl -fsS "http://127.0.0.1:$port/healthz")
[ "$health" = ok ] || die "/healthz answered: $health"
curl -fsS "http://127.0.0.1:$port/" | grep -q '<div id="root">' || die "/ does not serve the web UI"
user=$(docker inspect --format '{{.Config.User}}' "$image")
say "healthz ok, web UI served, image user $user"

# ------------------------------------------------------- 2. transport set
say "transport set: $total vectors, -transport-only, over TCP"
out=$("$work/runner" -addr "127.0.0.1:$port" -transport-only -allow-fail) || true
expect_summary "$out" "$total" || die "transport set failed"
tail -n 1 <<<"$out"
stop "$name-server"

# ---------------------------------------------------------- 3. seeded set
# shellcheck disable=SC2086
set -- $SEEDED
seeded=$#
regex="^($(tr ' ' '|' <<<"$*"))$"
say "seeding $seeded vectors into volume $volume (runner for $platform, as the image user)"
goarm=""
[ "$arch" != arm ] || goarm=${variant#v}
GOOS=$os GOARCH=$arch GOARM=$goarm CGO_ENABLED=0 "$GO" build -trimpath -o "$work/runner-image" ./compat-tests/runner
docker volume create --label "$label" "$volume" >/dev/null
docker create --name "$name-seed" --label "$label" --platform "$platform" --network none -v "$volume:/data" \
  --entrypoint /tmp/runner "$image" -vectors /tmp/vectors -seed /data -run "$regex" >/dev/null
docker cp "$work/runner-image" "$name-seed:/tmp/runner" >/dev/null
docker cp compat-tests/vectors "$name-seed:/tmp/vectors" >/dev/null
docker start -a "$name-seed" >&2 || die "seeding failed"
stop "$name-seed"

failed=""
passed=0
for id in "$@"; do
  start "$name-$id" -v "$volume:/data" -- serve --listen :8080 --data "/data/$id"
  if out=$("$work/runner" -addr "127.0.0.1:$port" -seeded -run "^$id\$" -v) && expect_summary "$out" 1; then
    passed=$((passed + 1))
  else
    printf '%s\n' "$out" >&2
    failed="$failed $id"
  fi
  stop "$name-$id"
done
say "seeded set: $passed of $seeded passed"
[ -z "$failed" ] || die "seeded vectors failed:$failed"
echo "container smoke: PASS (healthz, transport set $total/$total, seeded set $seeded/$seeded)"
