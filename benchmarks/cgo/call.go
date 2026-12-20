//go:build linux && amd64

package cgobench

/*
#cgo linux LDFLAGS: -ldl
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>

static uintptr_t ir_open_library(const char* path) {
	return (uintptr_t)dlopen(path, RTLD_NOW | RTLD_LOCAL);
}

static uintptr_t ir_get_symbol(uintptr_t handle, const char* name) {
	return (uintptr_t)dlsym((void*)handle, name);
}

static void ir_close_library(uintptr_t handle) {
	if (handle) dlclose((void*)handle);
}

static const char* ir_dlerror(void) {
	const char* message = dlerror();
	return message ? message : "dynamic library operation failed";
}

typedef float (*ir_float2_fn)(float, float);

// A compiled, typed C call site. The target itself is dynamically resolved,
// matching the symbol-loading model used by Infrared.
static float ir_call_float2(uintptr_t function, float a, float b) {
	return ((ir_float2_fn)function)(a, b);
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

func OpenLibrary(path string) (uintptr, error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	handle := uintptr(C.ir_open_library(cpath))
	if handle == 0 {
		return 0, errors.New(C.GoString(C.ir_dlerror()))
	}
	return handle, nil
}

func GetSymbol(handle uintptr, name string) (uintptr, error) {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	address := uintptr(C.ir_get_symbol(C.uintptr_t(handle), cname))
	if address == 0 {
		return 0, errors.New(C.GoString(C.ir_dlerror()))
	}
	return address, nil
}

func CloseLibrary(handle uintptr) {
	C.ir_close_library(C.uintptr_t(handle))
}

func CallFloat2(function uintptr, a, b float32) float32 {
	return float32(C.ir_call_float2(C.uintptr_t(function), C.float(a), C.float(b)))
}
