#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
NATIVE_DIR="$ROOT/benchmarks/native"
ODIN_DIR="$ROOT/benchmarks/odin"
ODIN="${ODIN:-$HOME/odinlang-11a/odin}"
CC="${CC:-clang}"
SKIASHARP_DIR="${SKIASHARP_DIR:-$HOME/.local/lib/infrared}"

cd "$ROOT"

command -v "$CC" >/dev/null
command -v go >/dev/null
test -x "$ODIN"

"$CC" -shared -fPIC -O2 -o "$NATIVE_DIR/libfixture.so" "$NATIVE_DIR/bench.c" -I "$NATIVE_DIR"
"$CC" -O2 -o "$NATIVE_DIR/c-bench" "$NATIVE_DIR/main.c" -I "$NATIVE_DIR" \
  -L "$NATIVE_DIR" -lfixture -Wl,-rpath,"$NATIVE_DIR"

"$ODIN" build "$ODIN_DIR" -out:"$ODIN_DIR/odin-bench" -o:speed \
  -extra-linker-flags:"-L$NATIVE_DIR -Wl,-rpath,$NATIVE_DIR"

echo
echo "=== C baseline ==="
"$NATIVE_DIR/c-bench"

echo
echo "=== Odin (optimized build) ==="
"$ODIN_DIR/odin-bench"

echo
echo "=== Infrared (Go/Luau FFI) ==="
export LD_LIBRARY_PATH="$SKIASHARP_DIR${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
go run -tags goffi_cgo_dl ./benchmarks/infrared "$NATIVE_DIR/libfixture.so"
