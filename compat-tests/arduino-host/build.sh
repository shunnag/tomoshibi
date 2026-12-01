#!/bin/sh
# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# Builds the Arduino host shim (compat-tests/arduino-host).
#
#   build.sh selftest OUT              build and run the shim self-test
#   build.sh library LIBDIR OUT        compile the library found in LIBDIR
#                                      (downloaded at test time, never
#                                      committed) with the shim and the lab
#                                      driver into the executable OUT
#
# Environment: CXX (default c++), ARDUINO_TARGET (default ESP8266: the core
# whose headers the library expects), EXTRA_CXXFLAGS, LDFLAGS.
# Diagnostics are printed without source excerpts (-fno-diagnostics-show-caret)
# so that build logs never quote the library's code.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
CXX=${CXX:-c++}
target=${ARDUINO_TARGET:-ESP8266}
nocaret=-fno-diagnostics-show-caret
if $CXX --version 2>/dev/null | grep -q clang; then nocaret=-fno-caret-diagnostics; fi
flags="-std=c++17 -O1 -Wall -Wno-unused-parameter $nocaret -DARDUINO=10819 -D$target ${EXTRA_CXXFLAGS:-}"
shim="$here/src/Arduino.cpp $here/src/WString.cpp $here/src/Print.cpp $here/src/Stream.cpp $here/src/IPAddress.cpp $here/src/WiFiClient.cpp"

case "${1:-}" in
selftest)
  out=$2
  # shellcheck disable=SC2086
  $CXX $flags -I"$here/include" -o "$out" "$here/selftest/selftest.cpp" $shim ${LDFLAGS:-} -lpthread
  "$out"
  ;;
library)
  lib=$2
  out=$3
  # Library sources: every .cpp outside examples/ and test directories; its
  # headers are found through the directories that hold its .h files.
  srcs=$(find "$lib" -name '*.cpp' -not -path '*/examples/*' -not -path '*/test*/*' | sort)
  incs=$(find "$lib" -name '*.h' -not -path '*/examples/*' -exec dirname {} \; | sort -u | sed 's/^/-I/')
  if [ -z "$srcs" ]; then
    echo "build.sh: no library sources under $lib" >&2
    exit 1
  fi
  # shellcheck disable=SC2086
  $CXX $flags -I"$here/include" $incs -o "$out" "$here/driver/ambient_lab.cpp" $srcs $shim ${LDFLAGS:-} -lpthread
  ;;
*)
  echo "usage: build.sh selftest OUT | build.sh library LIBDIR OUT" >&2
  exit 2
  ;;
esac
