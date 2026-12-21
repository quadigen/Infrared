//go:build freebsd && cgo && goffi_cgo_dl && (amd64 || arm64) && !goffi_static

package dl

import "testing"

func TestFreeBSDCgoLoaderBridge(t *testing.T) {
	handle, err := Dlopen("libc.so.7", RTLD_NOW|RTLD_LOCAL)
	if err != nil {
		t.Fatalf("Dlopen(libc.so.7): %v", err)
	}
	if handle == 0 {
		t.Fatal("Dlopen(libc.so.7) returned a null handle")
	}

	symbol, err := Dlsym(handle, "getpid")
	if err != nil {
		t.Fatalf("Dlsym(getpid): %v", err)
	}
	if symbol == 0 {
		t.Fatal("Dlsym(getpid) returned a null symbol")
	}

	if _, err := Dlsym(handle, "infrared_missing_freebsd_test_symbol"); err == nil {
		t.Fatal("Dlsym(missing symbol) succeeded")
	}
}
