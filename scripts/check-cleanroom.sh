#!/bin/sh
# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# Clean-room and privacy scan (DESIGN 21.5, CLEANROOM.md): fails on
#   - mentions of the research archive directory or the investigator notes,
#   - e-mail addresses outside the reserved example domains,
#   - 16/18/24-character hex strings not on the synthetic allow-list
#     in compat-tests/synthetic-allowlist.txt,
#   - the legacy service IP literal outside docs/, compat-tests/ and internal/doctor.
# Generated and third-party trees are skipped.
set -eu
cd "$(dirname "$0")/.."
list_files() {
  if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    git ls-files --cached --others --exclude-standard
  else
    find . -type f -not -path './.git/*' | sed 's|^\./||'
  fi
}
skip() {
  case "$1" in
    vendor/*|web/node_modules/*|web/dist/*|internal/webui/dist/*|bin/*|.cache/*|web/package-lock.json|go.sum|THIRD_PARTY_NOTICES|LICENSE-*|scripts/check-cleanroom.sh) return 0 ;;
  esac
  return 1
}
fail=0
archive_name="OpenAmbient""-archive"
allow=compat-tests/synthetic-allowlist.txt
for f in $(list_files); do
  skip "$f" && continue
  [ -f "$f" ] || continue
  if grep -n -e "$archive_name" -e "investigator notes/" "$f" >/dev/null 2>&1; then
    echo "$f: mentions the research archive"; fail=1
  fi
  emails=$(grep -o -E '[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}' "$f" 2>/dev/null | grep -v -i -E '@(example\.(invalid|com|org|net)|[a-z0-9.-]*\.invalid|noreply\.github\.com|anthropic\.com)$' || true)
  if [ -n "$emails" ]; then
    echo "$f: e-mail address(es): $emails"; fail=1
  fi
  case "$f" in
    # These fixtures and tests contain synthetic binary64 bit patterns and decimal spellings.
    internal/compat/jsnum/testdata/golden.tsv|\
    internal/compat/jsnum/testdata/gen-golden.cjs|\
    internal/compat/jsnum/jsnum_test.go) hexes= ;;
    *) hexes=$(grep -o -E '(^|[^0-9a-fA-F])[0-9a-f]{16}([0-9a-f]{2}|[0-9a-f]{8})?([^0-9a-fA-F]|$)' "$f" 2>/dev/null | grep -o -E '[0-9a-f]{16,24}' | sort -u || true) ;;
  esac
  for h in $hexes; do
    # The JSON string encoder indexes this alphabet to write Unicode escapes.
    case "$f:$h" in internal/compat/encode/string.go:0123456789abcdef) continue ;; esac
    n=$(printf %s "$h" | wc -c | tr -d ' ')
    case "$n" in 16|18|24) ;; *) continue ;; esac
    if ! grep -qx "$h" "$allow"; then
      echo "$f: hex string not on the synthetic allow-list: $h"; fail=1
    fi
  done
  case "$f" in
    docs/*|compat-tests/*|internal/doctor/*) ;;
    *) if grep -q "54\.65\.206\.59" "$f"; then echo "$f: legacy IP literal outside docs/compat-tests/doctor"; fail=1; fi ;;
  esac
done
if [ "$fail" -ne 0 ]; then
  exit 1
fi
echo "clean-room scan: ok"
