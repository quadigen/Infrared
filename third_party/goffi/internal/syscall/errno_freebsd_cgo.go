//go:build freebsd && cgo && goffi_cgo_dl && (amd64 || arm64) && !goffi_static

package syscall

import "github.com/go-webgpu/goffi/internal/dl"

var freeBSDErrnoFnAddr = dl.ErrnoAddr()

func ErrnoFnAddr() uintptr {
	return freeBSDErrnoFnAddr
}
