package luau

/*
#include <stdlib.h>
#include "bridge.h"
*/
import "C"

import (
	"errors"
	"sync"
	"unsafe"
)

// CClosureContext owns a C-side native function context shared by one or more
// Lua closures. Close disables future invocations; Lua userdata references keep
// the context alive until every closure is collected.
type CClosureContext struct {
	mu     sync.Mutex
	handle uintptr
}

// NewCClosureContext creates a C-owned context for a native function pointer.
func NewCClosureContext(function unsafe.Pointer) (*CClosureContext, error) {
	if function == nil {
		return nil, errors.New("luau: native closure context needs a non-nil function")
	}
	handle := uintptr(C.bridge_newnativecontext(C.uintptr_t(uintptr(function))))
	if handle == 0 {
		return nil, errors.New("luau: failed to allocate native closure context")
	}
	return &CClosureContext{handle: handle}, nil
}

// Close invalidates the context. Closures already pushed into Luau remain safe
// and raise an error rather than calling an unloaded function pointer.
func (context *CClosureContext) Close() {
	if context == nil {
		return
	}
	context.mu.Lock()
	defer context.mu.Unlock()
	handle := context.handle
	context.handle = 0
	if handle != 0 {
		C.bridge_disablenativecontext(C.uintptr_t(handle))
	}
}

// CClosure is a native lua_CFunction plus an owned C-side function context.
// It is pushed directly by vm.VM without creating a Go callback.
type CClosure struct {
	Function unsafe.Pointer
	Context  *CClosureContext
}

// PushCClosure pushes a native C closure with one userdata upvalue.
func (s *State) PushCClosure(closure CClosure) error {
	if !s.open() {
		return ErrClosed
	}
	if closure.Function == nil || closure.Context == nil {
		return errors.New("luau: PushCClosure needs a native function and context")
	}
	closure.Context.mu.Lock()
	defer closure.Context.mu.Unlock()
	handle := closure.Context.handle
	if handle == 0 {
		return errors.New("luau: PushCClosure context is closed")
	}
	if C.bridge_pushcclosure(s.l, C.uintptr_t(uintptr(closure.Function)), C.uintptr_t(handle)) != 0 {
		return errors.New("luau: failed to push native C closure")
	}
	return nil
}
