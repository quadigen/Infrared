#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
IOS_DIR="$ROOT/ios"
FRAMEWORKS="$IOS_DIR/Infrared/Frameworks"
HEADERS="$FRAMEWORKS/Headers"
CLANG_WRAPPER="$IOS_DIR/clangwrap-device.sh"
CLANGXX_WRAPPER="$IOS_DIR/clang++wrap-device.sh"

if ! command -v xcodebuild >/dev/null 2>&1; then
  echo "Xcode is required to build the iOS runtime." >&2
  exit 1
fi
if ! command -v xcodegen >/dev/null 2>&1; then
  echo "Install XcodeGen with: brew install xcodegen" >&2
  exit 1
fi

mkdir -p "$FRAMEWORKS"
rm -rf "$FRAMEWORKS/Infrared.xcframework" "$HEADERS" "$IOS_DIR/Infrared.xcodeproj"

(
  cd "$ROOT"
  GOOS=ios GOARCH=arm64 CGO_ENABLED=1 \
    CC="$CLANG_WRAPPER" CXX="$CLANGXX_WRAPPER" \
    CGO_LDFLAGS="-lc++ ${CGO_LDFLAGS:-}" \
    go build -trimpath -buildmode=c-archive \
      -o "$FRAMEWORKS/libinfrared.a" .
)

mkdir -p "$HEADERS"
cp "$FRAMEWORKS/libinfrared.h" "$HEADERS/libinfrared.h"
xcodebuild -create-xcframework \
  -library "$FRAMEWORKS/libinfrared.a" \
  -headers "$HEADERS" \
  -output "$FRAMEWORKS/Infrared.xcframework"

# The XCFramework now contains the archive and public header. Remove the
# temporary root copies so XcodeGen cannot treat them as app resources.
rm -rf "$HEADERS" "$FRAMEWORKS/libinfrared.a" "$FRAMEWORKS/libinfrared.h"

(
  cd "$IOS_DIR"
  xcodegen generate --spec project.yml
  xcodebuild \
    -project Infrared.xcodeproj \
    -scheme Infrared \
    -sdk iphoneos \
    -configuration Release \
    -destination 'generic/platform=iOS' \
    CODE_SIGNING_ALLOWED=NO \
    build
)

echo "Built iOS ARM64 XCFramework and unsigned sample app."
