package luau

/*
#include "bridge.h"
*/
import "C"

// NativeCodeGenStats reports cumulative machine-code generation for a State.
type NativeCodeGenStats struct {
	CompileCalls               uint64
	FunctionsTotal             uint64
	FunctionsCompiled          uint64
	NativeCodeBytes            uint64
	NativeDataBytes            uint64
	CompilationTimeNanoseconds uint64
}

// NativeCodeGenSupported reports whether this Luau build and host CPU support
// native code generation. It does not enable code generation for any State.
func NativeCodeGenSupported() bool {
	return C.bridge_codegen_supported() != 0
}

// NativeCodeGenEnabled reports whether native code generation was successfully
// enabled for this State. Threads share their parent State's native codegen.
func (s *State) NativeCodeGenEnabled() bool {
	return s.open() && C.bridge_codegen_enabled(s.l) != 0
}

// NativeCodeGenStats returns cumulative code-generation counters for this
// State, including chunks loaded on its coroutines.
func (s *State) NativeCodeGenStats() NativeCodeGenStats {
	if !s.open() {
		return NativeCodeGenStats{}
	}
	var stats NativeCodeGenStats
	C.bridge_codegen_stats(
		s.l,
		(*C.uint64_t)(&stats.CompileCalls),
		(*C.uint64_t)(&stats.FunctionsTotal),
		(*C.uint64_t)(&stats.FunctionsCompiled),
		(*C.uint64_t)(&stats.NativeCodeBytes),
		(*C.uint64_t)(&stats.NativeDataBytes),
		(*C.uint64_t)(&stats.CompilationTimeNanoseconds),
	)
	return stats
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
