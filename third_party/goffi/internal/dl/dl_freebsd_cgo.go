// SPDX-License-Identifier: MIT
//go:build freebsd && cgo && goffi_cgo_dl && (amd64 || arm64) && !goffi_static

package dl

/*
#include <dlfcn.h>
#include <errno.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	void* value;
	char* error;
} goffi_dl_result;

static void goffi_capture_dlerror(goffi_dl_result* result) {
	const char* message = dlerror();
	result->error = message == NULL ? NULL : strdup(message);
}

static void goffi_cgo_dlopen(const char* path, int mode, goffi_dl_result* result) {
	result->value = dlopen(path, mode);
	result->error = NULL;
	if (result->value == NULL) {
		goffi_capture_dlerror(result);
	}
}

static void goffi_cgo_dlsym(uintptr_t handle, const char* name, goffi_dl_result* result) {
	dlerror();
	result->value = dlsym((void*)handle, name);
	result->error = NULL;
	if (result->value == NULL) {
		goffi_capture_dlerror(result);
	}
}

static void goffi_cgo_free(char* value) {
	free(value);
}

static uintptr_t goffi_errno_addr(void) {
	return (uintptr_t)&__error;
}
*/
import "C"

import "fmt"

// FreeBSD uses libc.so.7 for dlopen/dlsym, so no separate -ldl is required.
const (
	RTLD_LAZY   = 0x00001
	RTLD_NOW    = 0x00002
	RTLD_GLOBAL = 0x00100
	RTLD_LOCAL  = 0x00000
)

// RTLD_DEFAULT is FreeBSD's pseudo-handle for dlsym.
const RTLD_DEFAULT = 1<<64 - 2

func Dlopen(path string, mode int) (uintptr, error) {
	cpath := C.CString(path)
	defer C.goffi_cgo_free(cpath)

	var result C.goffi_dl_result
	C.goffi_cgo_dlopen(cpath, C.int(mode), &result)
	if result.value == nil {
		return 0, fmt.Errorf("dlopen failed: %s", takeFreeBSDLoaderError(result.error))
	}
	return uintptr(result.value), nil
}

func Dlsym(handle uintptr, name string) (uintptr, error) {
	cname := C.CString(name)
	defer C.goffi_cgo_free(cname)

	var result C.goffi_dl_result
	C.goffi_cgo_dlsym(C.uintptr_t(handle), cname, &result)
	if result.value == nil {
		return 0, fmt.Errorf("dlsym failed: %s", takeFreeBSDLoaderError(result.error))
	}
	return uintptr(result.value), nil
}

// Keep loader mappings alive for process lifetime, matching the existing
// Unix backend's current Dlclose behavior.
func Dlclose(uintptr) error { return nil }

func takeFreeBSDLoaderError(message *C.char) string {
	if message == nil {
		return "unknown error"
	}
	defer C.goffi_cgo_free(message)
	return C.GoString(message)
}

// ErrnoAddr returns the __error function address. GoFFI's assembly trampoline
// calls it after the target C function, on the same locked OS thread.
func ErrnoAddr() uintptr {
	return uintptr(C.goffi_errno_addr())
}
