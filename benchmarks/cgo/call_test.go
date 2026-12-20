//go:build linux && amd64

package cgobench

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

func benchmarkFunction(t testing.TB) (uintptr, *types.CallInterface, unsafe.Pointer, func(float32, float32) float32, func()) {
	t.Helper()
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is required for this benchmark")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "fixture.c")
	library := filepath.Join(directory, "libfixture.so")
	if err := os.WriteFile(source, []byte("float addf(float a, float b) { return a + b; }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(clang, "-shared", "-fPIC", "-O2", "-o", library, source)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("compile fixture: %v\n%s", err, output)
	}

	cgoHandle, err := OpenLibrary(library)
	if err != nil {
		t.Fatal(err)
	}
	cgoSymbol, err := GetSymbol(cgoHandle, "addf")
	if err != nil {
		CloseLibrary(cgoHandle)
		t.Fatal(err)
	}

	goffiHandle, err := ffi.LoadLibrary(library)
	if err != nil {
		CloseLibrary(cgoHandle)
		t.Fatal(err)
	}
	goffiSymbol, err := ffi.GetSymbol(goffiHandle, "addf")
	if err != nil {
		_ = ffi.FreeLibrary(goffiHandle)
		CloseLibrary(cgoHandle)
		t.Fatal(err)
	}

	puregoHandle, err := purego.Dlopen(library, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		_ = ffi.FreeLibrary(goffiHandle)
		CloseLibrary(cgoHandle)
		t.Fatal(err)
	}
	var puregoCall func(float32, float32) float32
	purego.RegisterLibFunc(&puregoCall, puregoHandle, "addf")

	cif := &types.CallInterface{}
	if err := ffi.PrepareCallInterface(cif, types.DefaultCall, types.FloatTypeDescriptor, []*types.TypeDescriptor{
		types.FloatTypeDescriptor, types.FloatTypeDescriptor,
	}); err != nil {
		_ = purego.Dlclose(puregoHandle)
		_ = ffi.FreeLibrary(goffiHandle)
		CloseLibrary(cgoHandle)
		t.Fatal(err)
	}

	cleanup := func() {
		_ = purego.Dlclose(puregoHandle)
		_ = ffi.FreeLibrary(goffiHandle)
		CloseLibrary(cgoHandle)
	}
	return cgoSymbol, cif, goffiSymbol, puregoCall, cleanup
}

var benchmarkResult float32

func BenchmarkCallBackends(b *testing.B) {
	cgoSymbol, cif, goffiSymbol, puregoCall, cleanup := benchmarkFunction(b)
	defer cleanup()

	a, second := float32(1.25), float32(2.5)
	var result float32
	arguments := []unsafe.Pointer{unsafe.Pointer(&a), unsafe.Pointer(&second)}
	prepared, err := ffi.PrepareFunction(cif, goffiSymbol)
	if err != nil {
		b.Fatal(err)
	}

	b.Run("CgoTypedDynamic", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			benchmarkResult = CallFloat2(cgoSymbol, a, second)
		}
	})

	b.Run("GoFFIPrepared", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := prepared.Call(unsafe.Pointer(&result), arguments); err != nil {
				b.Fatal(err)
			}
		}
		benchmarkResult = result
	})

	b.Run("GoFFICallFunction", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := ffi.CallFunction(cif, goffiSymbol, unsafe.Pointer(&result), arguments); err != nil {
				b.Fatal(err)
			}
		}
		benchmarkResult = result
	})

	b.Run("PuregoRegistered", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			benchmarkResult = puregoCall(a, second)
		}
	})

	if benchmarkResult != 3.75 {
		b.Fatalf("result = %v, want 3.75", benchmarkResult)
	}
}
