#!/usr/bin/env bash
set -euo pipefail

platform="${1:?usage: package-runtime.sh <platform>}"
archive="infrared-${platform}.tar.gz"

if [ ! -f "dist/infrared" ] && [ ! -f "dist/infrared.exe" ]; then
  echo "dist/infrared or dist/infrared.exe is missing; build the runtime first." >&2
  exit 1
fi

tar -czf "$archive" -C dist .
echo "Packaged $archive"
