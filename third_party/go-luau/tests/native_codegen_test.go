package tests

import (
	"testing"

	"github.com/Leoj030/go-luau/luau"
	"github.com/Leoj030/go-luau/vm"
)

func TestNativeCodeGenCompilesLoadedFunctions(t *testing.T) {
	if !luau.NativeCodeGenSupported() {
		t.Skip("Luau native code generation is not supported by this host")
	}

	v := newVM(t, vm.WithNativeCodeGen(true), vm.WithNativeCodeGenColdFunctions(true))
	if !v.NativeCodeGenEnabled() {
		t.Fatal("native code generation was requested but not enabled")
	}

	err := v.Do(`
		local function sum(n)
			local result = 0
			for i = 1, n do
				result += i
			end
			return result
		end

		assert(sum(50000) == 1250025000)
	`)
	if err != nil {
		t.Fatalf("execute Luau with native code generation: %v", err)
	}

	stats := v.NativeCodeGenStats()
	if stats.CompileCalls == 0 {
		t.Fatal("loading the chunk did not invoke the native compiler")
	}
	if stats.FunctionsCompiled == 0 {
		t.Fatalf("native compiler emitted no functions: %+v", stats)
	}
	if stats.NativeCodeBytes == 0 {
		t.Fatalf("native compiler emitted no machine code: %+v", stats)
	}
}
