#!/bin/sh
# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
#
# Fails when a source file lacks the SPDX header "MIT OR Apache-2.0" in its
# first five lines. JSON files cannot carry comments and are exempt
# (package.json, lockfiles, tsconfig*.json allow comments and are checked).
set -eu
cd "$(dirname "$0")/.."
list_files() {
  if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    git ls-files --cached --others --exclude-standard
  else
    find . -type f -not -path './.git/*' | sed 's|^\./||'
  fi
}
missing=0
for f in $(list_files); do
  case "$f" in
    vendor/*|web/node_modules/*|web/dist/*|internal/webui/dist/*|bin/*|.cache/*) continue ;;
  esac
  case "$f" in
    *.go|*.ts|*.tsx|*.js|*.mjs|*.css|*.sh|*.sql|*.yaml|*.yml|*.html|Makefile|*/tsconfig*.json|tsconfig*.json) ;;
    *) continue ;;
  esac
  [ -f "$f" ] || continue
  if ! head -n 5 "$f" | grep -q "SPDX-License-Identifier: MIT OR Apache-2.0"; then
    echo "missing SPDX header: $f"
    missing=1
  fi
done
if [ "$missing" -ne 0 ]; then
  exit 1
fi
echo "SPDX headers: ok"
