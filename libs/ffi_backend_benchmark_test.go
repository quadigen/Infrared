package libs

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

func BenchmarkGoFFIBackends(b *testing.B) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		b.Skip("clang is required for GoFFI benchmarks")
	}

	dir := b.TempDir()
	source := `
float addf(float a, float b) { return a + b; }
`
	sourcePath := filepath.Join(dir, "fixture.c")
	libraryPath := filepath.Join(dir, "libfixture.so")
	if err := os.WriteFile(sourcePath, []byte(source), 0644); err != nil {
		b.Fatal(err)
	}
	build := exec.Command(clang, "-shared", "-fPIC", "-O2", "-o", libraryPath, sourcePath)
	if output, err := build.CombinedOutput(); err != nil {
		b.Fatalf("build C fixture: %v\n%s", err, output)
	}

	handle, err := ffi.LoadLibrary(libraryPath)
	if err != nil {
		b.Fatal(err)
	}
	defer ffi.FreeLibrary(handle)

	symbol, err := ffi.GetSymbol(handle, "addf")
	if err != nil {
		b.Fatal(err)
	}
	cif := &types.CallInterface{}
	argTypes := []*types.TypeDescriptor{types.FloatTypeDescriptor, types.FloatTypeDescriptor}
	if err := ffi.PrepareCallInterface(cif, types.DefaultCall, types.FloatTypeDescriptor, argTypes); err != nil {
		b.Fatal(err)
	}
	prepared, err := ffi.PrepareFunction(cif, symbol)
	if err != nil {
		b.Fatal(err)
	}

	a, c := float32(1.25), float32(2.5)
	var result float32
	args := []unsafe.Pointer{unsafe.Pointer(&a), unsafe.Pointer(&c)}
	direct := func(x, y float32) float32 { return x + y }

	benchmarks := []struct {
		name string
		call func() error
	}{
		{
			name: "CallFunction",
			call: func() error {
				_, callErr := ffi.CallFunction(cif, symbol, unsafe.Pointer(&result), args)
				return callErr
			},
		},
		{
			name: "CallFunctionNoErrno",
			call: func() error {
				return ffi.CallFunctionNoErrno(cif, symbol, unsafe.Pointer(&result), args)
			},
		},
		{
			name: "PreparedFunction",
			call: func() error {
				return prepared.Call(unsafe.Pointer(&result), args)
			},
		},
		{
			name: "DirectGo",
			call: func() error {
				result = direct(a, c)
				return nil
			},
		},
	}

	for _, benchmark := range benchmarks {
		b.Run(benchmark.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := benchmark.call(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	if result != 3.75 {
		b.Fatalf("last native result = %v, want 3.75", result)
	}
}
