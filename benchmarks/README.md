# Odin vs Infrared benchmark

This compares:

- Odin compiled with `-o:speed`, calling a shared C library through Odin's native foreign-function bindings.
- Infrared running Luau and calling the same shared C library through `@infrared/ffi`.
- A C executable baseline compiled with Clang `-O2`.

All native-call workloads use the same `benchmarks/native/bench.c` shared library.

## Workloads

| Workload | Operations per sample | What it measures |
|---|---:|---|
| `scalar_addf` | 1,000,000 calls | Scalar native call with two f32 arguments and f32 return |
| `struct_drawCircleV` | 500,000 calls | Native call with Vec2 and Color passed as ordinary Luau tables |
| `packed_struct_drawCircleV` | 500,000 calls | Same native call using prepacked Vec2 and Color snapshots |
| `batched_drawCircleV` | 500,000 native items, one API call | One native crossing that performs the same draw operation repeatedly inside C |
| `entity_update` | 32,768 entities × 16 steps | Luau table-of-records updates versus Odin/C contiguous arrays of Entity structs |
| `pure_loop` | 10,000,000 iterations | Arithmetic-only language/runtime loop |

Each workload takes five timed samples and reports the median. The results aggregate three independent full runs by taking the median of those three per-run medians. Draw-call counters verify that 2,500,000 individual or batched native items were processed for each runtime. Entity checksums are compared across implementations.

The Luau script, FFI bindings, and entity tables are created before timing. The FFI call interfaces are prepared once at load time. Entity state is reset outside each timed sample. The Go-to-Luau invocation overhead is included once per sample.

## Packed C struct snapshots

Repeatedly passing an ordinary Luau table to a C struct parameter requires Infrared to fetch and convert each field on every call. For values that are reused without mutation, pack the C-layout bytes once:

```lua
local center = native.packStruct("Vec2", {x = 1.25, y = 2.5})
local color = native.packStruct("Color", {r = 255, g = 128, b = 64, a = 255})

for i = 1, 1000 do
    native.drawCircleV(center, 3.0, color)
end

native.releaseStruct(center)
native.releaseStruct(color)
```

A packed struct is an immutable snapshot. Changing the source table does not change the packed value; call `packStruct` again to create an updated snapshot. Call `releaseStruct` when finished. Closing the native library also releases its remaining packed structs. Packing is available for structs whose field types can be represented by Infrared's ABI-verified Luau struct decoder.

Ordinary table arguments remain supported and retain their existing mutable semantics.

## Run on Linux

Requirements: Go, Clang, Odin, and Infrared's runtime dependencies. The script defaults to `$HOME/odinlang-11a/odin` and `$HOME/.local/lib/infrared`; override them as needed.

```sh
./benchmarks/run.sh
```

Overrides:

```sh
ODIN=/path/to/odin SKIASHARP_DIR=/path/to/infrared/libs ./benchmarks/run.sh
```

## Interpretation

Odin's foreign declarations compile to direct native ABI calls. Infrared's supported scalar imports now use generated native Luau C closures, avoiding the per-call Go callback. Structs, pointers, callbacks, variadics, and unsupported platforms still use the GoFFI fallback and cross the Luau VM/Go boundary. Packed-struct snapshots reduce repeated field conversion for struct calls, but do not remove that fallback callback or dynamic ABI-call overhead.

The batched function performs the same 500,000 native operations inside C after only one Luau-to-native call. That isolates how effective a batched API can be; it does not measure the cost of copying a per-object transform buffer into native memory.

The entity workload compares idiomatic data representations: Luau tables containing entity records and an Odin contiguous slice of Entity structs. It includes dynamic table field access in Luau, so it is a practical scripting comparison rather than a storage-layout-identical test. Matching checksums ensure all three implementations performed the same arithmetic.

These results are specific to this Linux x86_64 machine, compiler versions, and build settings. They do not measure GPU rendering, garbage-collection stress from a changing scene, physics, or real asset uploads.

## Dynamic native-call backend benchmark

On Linux AMD64, compare the typed cgo bridge, goffi, and purego using the same dynamically loaded scalar C function:

```sh
GOMAXPROCS=1 go test -tags goffi_cgo_dl -run '^$' -bench BenchmarkCallBackends -benchmem -benchtime=2s -count=5 ./benchmarks/cgo
```

The package is Linux AMD64-only. The cgo benchmark uses a typed C function-pointer wrapper; it does not use libffi or goffi for the timed call.

Infrared's generated direct Luau C closures are exercised by the existing FFI hot-call benchmark:

```sh
GOMAXPROCS=1 LD_LIBRARY_PATH=/home/devcell/.local/lib/infrared go test -tags goffi_cgo_dl -run '^$' -bench BenchmarkFFIHotCalls -benchmem -benchtime=2s -count=5 ./libs
```

The benchmark runner prints Luau's native-codegen status, compiled function count, emitted code size, and compilation time. To compare against the bytecode interpreter, set `INFRARED_BENCH_DISABLE_NCG=1`. To measure the GoFFI callback fallback instead of generated C closures, set `INFRARED_DISABLE_DIRECT_STUBS=1`. Direct FFI stubs currently require Linux AMD64 and Clang at runtime; unsupported C signatures use the existing GoFFI path.
