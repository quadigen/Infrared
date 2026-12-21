// SPDX-License-Identifier: MIT
//go:build freebsd && (amd64 || arm64)

package dl

// Check that every FreeBSD loader profile exposes the same API and constants.
var (
	_ func(path string, mode int) (uintptr, error)       = Dlopen
	_ func(handle uintptr, name string) (uintptr, error) = Dlsym
	_ func(handle uintptr) error                         = Dlclose
)

const _ = RTLD_LAZY | RTLD_NOW | RTLD_GLOBAL | RTLD_LOCAL | RTLD_DEFAULT
