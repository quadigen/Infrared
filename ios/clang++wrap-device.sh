#!/usr/bin/env bash
set -euo pipefail

SDK="iphoneos"
PLATFORM="ios"
ARCH="${GOARCH:-arm64}"

if [[ "$ARCH" != "arm64" ]]; then
  echo "Only physical iOS ARM64 devices are supported by this build." >&2
  exit 1
fi

SDK_PATH="$(xcrun --sdk "$SDK" --show-sdk-path)"
CLANGXX="$(xcrun --sdk "$SDK" --find clang++)"
exec "$CLANGXX" -arch "$ARCH" -isysroot "$SDK_PATH" -m${PLATFORM}-version-min=16.0 "$@"
