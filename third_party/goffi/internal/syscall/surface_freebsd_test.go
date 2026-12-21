// SPDX-License-Identifier: MIT
//go:build freebsd && (amd64 || arm64)

package syscall

var _ func() uintptr = ErrnoFnAddr
