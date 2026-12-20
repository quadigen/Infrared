# Benchmark results

Run date: 2026-12-20  
Machine: Linux x86_64, Intel Core i7-13620H  
Odin: `dev-2026-12-nightly:709b1cf`  
Go: `go1.27.4-X:nodwarf5`  
Clang: `23.1.5`

## Optimized FFI results

Each result below is the median of three independent full benchmark runs. Each full run itself uses five samples per workload and reports the median of those five samples.

| Workload | C baseline | Odin | Infrared |
|---|---:|---:|---:|
| Scalar native call | 1.77 ns/call | 1.76 ns/call | 44.94 ns/call |
| Struct call with ordinary Luau tables | 1.63 ns/call | 1.78 ns/call | 2,071.11 ns/call |
| Struct call with packed snapshots | — | — | **987.66 ns/call** |
| Batched native draw | 1.68 ns/item | 1.61 ns/item | 1.82 ns/item |
| Entity table/struct update | 0.61 ns/entity-step | 0.66 ns/entity-step | 11.84 ns/entity-step |
| Pure arithmetic loop | 0.60 ns/iteration | 0.81 ns/iteration | 4.54 ns/iteration |

### Packed-struct improvement

| Metric | Ordinary table args | Packed struct args | Improvement |
|---|---:|---:|---:|
| Time per native call | 2,071.11 ns | 987.66 ns | **52.3% less time** |
| Allocations per 1,024-call benchmark batch | 16,387 | 8,195 | **50.0% fewer** |
| Bytes allocated per benchmark batch | 270,927 B | 205,291 B | **24.2% fewer** |

The packed path is approximately **2.10× faster** than passing the same structs as ordinary Luau tables. Struct-by-value calls still use the GoFFI callback path, so they remain much slower than Odin's direct compiled call.

The batch workload processed 2,500,000 native items in each runtime. The entity update checksum matched exactly across C, Odin, and Infrared: `11543855.0`.

### Luau native code generation A/B

Three paired full runs compared Infrared with native code generation enabled and disabled. Each run used `GOMAXPROCS=1`; each workload used five timed samples and reported its median.

| Infrared workload | NCG disabled | NCG enabled | Change |
|---|---:|---:|---:|
| Pure arithmetic loop | 10.86 ns/iteration | **4.54 ns/iteration** | **2.39× faster** |
| Entity update | 59.91 ns/entity-step | **11.84 ns/entity-step** | **5.06× faster** |
| Scalar native call | 50.99 ns/call | 44.94 ns/call | 1.13× faster |
| Struct call, ordinary tables | 2,134.04 ns/call | 2,071.11 ns/call | 1.03× faster |
| Struct call, packed snapshots | 994.40 ns/call | 987.66 ns/call | 1.01× faster |
| Batched native draw | 1.76 ns/item | 1.82 ns/item | 1.03× slower |

For the benchmark script, Luau compiled 10 functions and emitted 23,843 bytes of native code. Median compilation time at load was approximately 0.83 ms. The largest gains are in Luau compute loops; the struct/FFI and batched paths are effectively unchanged. This is expected because NCG optimizes Luau execution, not the code inside native libraries or callbacks.

## What changed

- Added `native.packStruct(name, table)`, which snapshots a Luau table into ABI-verified C struct bytes once.
- Added a per-library packed-struct cache and compact handles, avoiding extraction and copying of a binary string on every call.
- Added `native.releaseStruct(value)`; closing the library clears remaining packed values and cached reflect types.
- Added type and size checks before packed data is copied to native argument storage.
- Added tests for snapshot semantics, by-value calls, and releasing packed values.
- Kept the ordinary mutable table path and existing generic fallback intact.

## What this means

**Odin remains faster for direct compiled dispatch.** With generated scalar C stubs and Luau NCG enabled, Infrared is approximately 25.5× slower than Odin for scalar calls. Struct-by-value calls still use the GoFFI callback path: the ordinary-table path is approximately 1,163× slower and the packed snapshot path approximately 555× slower than Odin's direct call. Batching remains near native throughput.

**Batching reaches native throughput.** When one native API call performs the repeated operations inside C, Infrared is within measurement noise of the C and Odin results. This is the strongest current optimization strategy for high-volume engine APIs.

## Limits and next step

The scalar generated-stub path avoids the per-call Luau-to-Go callback and reaches roughly 45 ns/call, but still includes Luau's native-function dispatch and stack conversion. Reaching Odin's roughly 1–2 ns direct-call latency would require further call-site specialization that can inline or otherwise bypass that remaining dispatch. Structs, pointers, callbacks, variadics, and unsupported platforms still use the GoFFI fallback.

This benchmark does not measure GPU rendering, a real Raylib renderer, scene traversal, garbage collection under a changing scene, physics, or the cost of packing and uploading variable-size render batches.

## Native-call backend comparison

These focused microbenchmarks use the same dynamically loaded C function:

```c
float addf(float a, float b) { return a + b; }
```

Machine: Linux x86_64, Intel Core i7-13620H. Five benchmark samples per backend, with `GOMAXPROCS=1` and a 2-second sample duration; values below are the median.

| Backend | Median ns/call | Bytes/op | Allocs/op |
|---|---:|---:|---:|
| Typed cgo wrapper calling a dynamically resolved function pointer | **27.62** | 0 | 0 |
| goffi prepared call | 61.16 | 0 | 0 |
| goffi `CallFunction` | 68.22 | 0 | 0 |
| purego `RegisterLibFunc` | 249.6 | 268 | 5 |

The typed cgo bridge is about **2.21× faster** than the prepared goffi call in this workload. purego is slower here; this is an actual local measurement, not a claim that purego is always slower for every signature or platform.

### Generated Luau C-closure stubs

Infrared now generates a small C `lua_CFunction` wrapper for supported imported signatures. Luau calls that wrapper directly, and the wrapper invokes the resolved native function pointer. This removes the per-call Luau-to-Go callback and goffi dispatch.

| Infrared scalar call path | Median ns/call | Bytes / 1,024-call batch | Allocations / batch |
|---|---:|---:|---:|
| Generated native C closure | **60.58** | 164 B | 3 |
| Go callback + goffi fallback | 677.5 | 196,786 B | 7,171 |

That is approximately **11.2× faster** for this scalar workload. Five samples per path were run with `GOMAXPROCS=1` and a 2-second sample duration. Each sample batches 1,024 calls inside a precompiled Luau function. The result includes Luau's own call/number handling, not just the C function-pointer call.

The generated-stub path currently targets Linux AMD64 and non-variadic scalar signatures with up to eight arguments: bool, 8/16/32/64-bit integers, float, double, and void returns. Structs, pointers, callbacks, variadics, unsupported signatures, other architectures, and environments without Clang remain on the goffi fallback. The wrapper library is compiled when the FFI library is loaded and is kept mapped until the Luau VM closes.

`INFRARED_DISABLE_DIRECT_STUBS=1` disables generated stubs for fallback benchmarking.
