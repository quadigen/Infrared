// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Andrey Kolkov and GoGPU Contributors

package ffi

import (
	"fmt"
	"unsafe"

	"github.com/go-webgpu/goffi/internal/arch"
	"github.com/go-webgpu/goffi/types"
)

// PreparedFunction is a function pointer paired with a validated, immutable
// call interface and an architecture-specific argument-placement plan.
//
// Call deliberately does not capture errno. Use CallFunction when errno or
// Windows last-error is part of the API contract. PreparedFunction is intended
// for hot runtime bindings that do not inspect errno.
type PreparedFunction struct {
	cif      types.CallInterface
	fn       unsafe.Pointer
	argCount int
	execute  func(unsafe.Pointer, unsafe.Pointer, []unsafe.Pointer) error
}

// PrepareFunction validates and snapshots a call interface and prepares its
// ABI argument-placement plan once. The caller must not mutate the supplied
// CallInterface or any TypeDescriptor after this function returns.
func PrepareFunction(cif *types.CallInterface, fn unsafe.Pointer) (*PreparedFunction, error) {
	if cif == nil {
		return nil, &InvalidCallInterfaceError{Field: "cif", Reason: "must not be nil", Index: -1}
	}
	if fn == nil {
		return nil, &InvalidCallInterfaceError{Field: "fn", Reason: "function pointer must not be nil", Index: -1}
	}
	preparedCIF, err := callInterfaceForCall(cif)
	if err != nil {
		return nil, err
	}
	if len(preparedCIF.ArgTypes) != preparedCIF.ArgCount {
		return nil, &InvalidCallInterfaceError{
			Field:  "argTypes",
			Reason: fmt.Sprintf("%d argument types for declared count %d", len(preparedCIF.ArgTypes), preparedCIF.ArgCount),
			Index:  -1,
		}
	}
	caller := arch.Registry.Caller
	if caller == nil {
		return nil, types.ErrUnsupportedArchitecture
	}
	if err := checkCgoRuntime(); err != nil {
		return nil, err
	}

	// Copy the top-level interface and argument slice so later reassignment of
	// the caller's slice cannot alter an in-flight prepared call.
	cifCopy := *preparedCIF
	cifCopy.ArgTypes = append([]*types.TypeDescriptor(nil), preparedCIF.ArgTypes...)

	prepared := &PreparedFunction{
		cif:      cifCopy,
		fn:       fn,
		argCount: len(cifCopy.ArgTypes),
	}

	if preparer, ok := caller.(arch.PreparedFunctionPreparer); ok {
		executor, prepareErr := preparer.PrepareFunction(&prepared.cif)
		if prepareErr != nil {
			return nil, prepareErr
		}
		prepared.execute = executor.Execute
	} else {
		prepared.execute = func(fn unsafe.Pointer, result unsafe.Pointer, arguments []unsafe.Pointer) error {
			_, callErr := caller.Execute(&prepared.cif, fn, result, arguments, 0)
			return callErr
		}
	}
	return prepared, nil
}

// Call invokes the prepared native function. The argument slice must contain
// one pointer to each argument value, following the same convention as
// CallFunction. No errno/last-error value is captured.
func (prepared *PreparedFunction) Call(result unsafe.Pointer, arguments []unsafe.Pointer) error {
	if prepared == nil {
		return &InvalidCallInterfaceError{Field: "prepared", Reason: "must not be nil", Index: -1}
	}
	if len(arguments) != prepared.argCount {
		return &InvalidCallInterfaceError{
			Field:  "avalue",
			Reason: fmt.Sprintf("%d values for %d argument types", len(arguments), prepared.argCount),
			Index:  -1,
		}
	}
	return prepared.execute(prepared.fn, result, arguments)
}
