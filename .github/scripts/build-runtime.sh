#!/usr/bin/env bash
set -euo pipefail

if [ "$GOARCH" = "native" ]; then
  unset GOARCH
  export GOARCH="$(go env GOARCH)"
fi

if [ "$RUNNER_OS" = "macOS" ]; then
  export CGO_LDFLAGS_ALLOW='-Wl,-rpath,@loader_path'
elif [ "$RUNNER_OS" = "Windows" ]; then
  if [ "$GOARCH" = "arm64" ]; then
    export CC=clang
    export CXX=clang++
  else
    export CC=gcc
    export CXX=g++
  fi
fi

mkdir -p dist
if [ -n "$BUILD_TAGS" ]; then
  go build -trimpath -tags "$BUILD_TAGS" -o dist/infrared .
else
  go build -trimpath -o dist/infrared .
fi

skia_dir="$(go list -m -f '{{.Dir}}' github.com/hoonfeng/goskia)"
if [ "$RUNNER_OS" = "Windows" ]; then
  skia_dir="$(cygpath -u "$skia_dir")"
fi

case "$RUNNER_OS" in
  Linux)
    skia_library="$skia_dir/skia/lib/linux_${GOARCH}/libSkiaSharp.so"
    soname="$(readelf -d "$skia_library" | sed -n 's/.*(SONAME).*\[\(.*\)\].*/\1/p')"
    test -n "$soname"
    cp "$skia_library" "dist/$soname"
    cp "$skia_library" dist/libSkiaSharp.so
    ;;
  Windows)
    cp "$skia_dir/skia/lib/windows_${GOARCH}/libSkiaSharp.dll" dist/
    mv dist/infrared dist/infrared.exe
    ;;
  macOS)
    cp "$skia_dir/skia/lib/darwin_${GOARCH}/libSkiaSharp.dylib" dist/
    cp "$(brew --prefix molten-vk)/lib/libMoltenVK.dylib" dist/
    ;;
  *)
    echo "Unsupported runner OS: $RUNNER_OS" >&2
    exit 1
    ;;
esac
