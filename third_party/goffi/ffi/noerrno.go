// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

package ffi

import (
	"fmt"
	"unsafe"

	"github.com/go-webgpu/goffi/internal/arch"
	"github.com/go-webgpu/goffi/types"
)

// CallFunctionNoErrno invokes a native function without capturing errno or
// Windows last-error. Unlike PreparedFunction, this still resolves the
// architecture's argument placement on every call. Use it when a call is
// infrequent or when comparing the generic and prepared paths.
func CallFunctionNoErrno(
	cif *types.CallInterface,
	fn unsafe.Pointer,
	rvalue unsafe.Pointer,
	avalue []unsafe.Pointer,
) error {
	if cif == nil {
		return &InvalidCallInterfaceError{Field: "cif", Reason: "must not be nil", Index: -1}
	}
	if fn == nil {
		return &InvalidCallInterfaceError{Field: "fn", Reason: "function pointer must not be nil", Index: -1}
	}
	if len(avalue) != len(cif.ArgTypes) {
		return &InvalidCallInterfaceError{
			Field:  "avalue",
			Reason: fmt.Sprintf("%d values for %d argument types", len(avalue), len(cif.ArgTypes)),
			Index:  -1,
		}
	}
	preparedCIF, err := callInterfaceForCall(cif)
	if err != nil {
		return err
	}
	caller := arch.Registry.Caller
	if caller == nil {
		return types.ErrUnsupportedArchitecture
	}
	if err := checkCgoRuntime(); err != nil {
		return err
	}
	_, err = caller.Execute(preparedCIF, fn, rvalue, avalue, 0)
	return err
}
