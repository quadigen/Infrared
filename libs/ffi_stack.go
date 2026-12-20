package libs

import (
	"fmt"
	"runtime"
	"strings"
	"unsafe"

	"github.com/Leoj030/go-luau/luau"
)

func (function *nativeFunction) canCallFromStack() bool {
	if function.variadic || function.fastPlan == nil {
		return false
	}
	for _, argument := range function.arguments {
		if !stackArgumentSupported(argument) {
			return false
		}
	}
	switch function.result.kind {
	case cVoid, cBool, cInt8, cUint8, cInt16, cUint16, cInt32, cUint32,
		cInt64, cUint64, cFloat32, cFloat64, cPointer, cCString, cStruct, cArray, cInt128, cUint128:
		return true
	default:
		return false
	}
}

func stackArgumentSupported(valueType cType) bool {
	switch valueType.kind {
	case cBool, cInt8, cUint8, cInt16, cUint16, cInt32, cUint32,
		cInt64, cUint64, cFloat32, cFloat64, cPointer, cCString:
		return true
	case cStruct:
		for _, field := range valueType.fields {
			if !stackArgumentSupported(field.typ) {
				return false
			}
		}
		return true
	case cArray:
		if valueType.element == nil {
			return false
		}
		if valueType.element.kind == cInt8 || valueType.element.kind == cUint8 {
			return true
		}
		return stackArgumentSupported(*valueType.element)
	default:
		return false
	}
}

func (function *nativeFunction) callStack(state *luau.State) (int, error) {
	library := function.library
	library.mu.RLock()
	defer library.mu.RUnlock()

	if !library.Loaded {
		return 0, fmt.Errorf("library %q has already been closed", library.Path)
	}
	if got, want := state.Top(), len(function.arguments); got != want {
		return 0, fmt.Errorf("%s expects %d arguments, got %d", function.name, want, got)
	}

	var scratch *ffiCallScratch
	if pooled := function.scratchPool.Get(); pooled != nil {
		scratch = pooled.(*ffiCallScratch)
	} else {
		scratch = function.newCallScratch()
	}
	defer func() {
		clear(scratch.keepers)
		scratch.keepers = scratch.keepers[:0]
		for i := range scratch.argPointers {
			scratch.argPointers[i] = nil
		}
		function.scratchPool.Put(scratch)
	}()

	base := alignedStoragePointer(scratch.storage, function.fastPlan.alignment)

	for i, argumentType := range function.arguments {
		destination := unsafe.Add(base, function.fastPlan.argOffsets[i])
		clear(unsafe.Slice((*byte)(destination), int(cTypeSize(argumentType))))
		if err := readStackArgument(state, i+1, argumentType, destination, library, scratch); err != nil {
			return 0, fmt.Errorf("%s argument %d: %w", function.name, i+1, err)
		}
		scratch.argPointers[i] = destination
	}

	var resultPointer unsafe.Pointer
	if function.result.kind != cVoid {
		resultPointer = unsafe.Add(base, function.fastPlan.resultOffset)
		clear(unsafe.Slice((*byte)(resultPointer), int(cTypeSize(function.result))))
	}

	callErr := function.prepared.Call(resultPointer, scratch.argPointers)
	runtime.KeepAlive(scratch)
	if callErr != nil {
		return 0, fmt.Errorf("%s: native call failed: %w", function.name, callErr)
	}

	result, err := readFixedReturn(function.result, resultPointer, library)
	if err != nil {
		return 0, err
	}
	if function.result.kind == cVoid {
		return 0, nil
	}
	if err := state.Push(result); err != nil {
		return 0, fmt.Errorf("%s: push native result: %w", function.name, err)
	}
	return 1, nil
}

func readStackArgument(state *luau.State, index int, valueType cType, destination unsafe.Pointer, library *FFILibrary, scratch *ffiCallScratch) error {
	switch valueType.kind {
	case cBool, cInt8, cUint8, cInt16, cUint16, cInt32, cUint32,
		cInt64, cUint64, cFloat32, cFloat64:
		raw, err := state.Get(index)
		if err != nil {
			return err
		}
		return writeFixedArgument(valueType, raw, destination, library, scratch)

	case cStruct:
		if packed, err := readPackedStruct(state, index, valueType, destination, library); err != nil {
			return err
		} else if packed {
			return nil
		}
		if state.TypeName(index) != "table" {
			return fmt.Errorf("expected a table for struct %s, got %s", valueType.record.Name, state.TypeName(index))
		}
		for _, field := range valueType.fields {
			if err := state.GetField(index, field.name); err != nil {
				return err
			}
			if state.TypeName(-1) == "nil" {
				if err := state.Pop(1); err != nil {
					return err
				}
				continue
			}
			fieldDestination := unsafe.Add(destination, field.offset)
			fieldErr := readStackArgument(state, -1, field.typ, fieldDestination, library, scratch)
			popErr := state.Pop(1)
			if fieldErr != nil {
				return fmt.Errorf("%s.%s: %w", valueType.record.Name, field.name, fieldErr)
			}
			if popErr != nil {
				return popErr
			}
		}
		return nil

	case cArray:
		if valueType.element == nil {
			return fmt.Errorf("array type %q has no element type", valueType.name)
		}
		if valueType.element.kind == cInt8 || valueType.element.kind == cUint8 {
			raw, err := state.Get(index)
			if err != nil {
				return err
			}
			var bytes []byte
			switch typed := raw.(type) {
			case string:
				bytes = []byte(typed)
			case []byte:
				bytes = typed
			default:
				return fmt.Errorf("expected a string for C character array %s, got %T", valueType.name, raw)
			}
			if len(bytes) > valueType.arrayLen {
				return fmt.Errorf("string is larger than fixed C array")
			}
			copy(unsafe.Slice((*byte)(destination), valueType.arrayLen), bytes)
			return nil
		}
		if state.TypeName(index) != "table" {
			return fmt.Errorf("expected an array table for %s", valueType.name)
		}
		count, err := state.Len(index)
		if err != nil {
			return err
		}
		if count > valueType.arrayLen {
			return fmt.Errorf("array has %d elements, C array only holds %d", count, valueType.arrayLen)
		}
		elementSize := cTypeSize(*valueType.element)
		for i := 0; i < count; i++ {
			if err := state.GetIndex(index, i+1); err != nil {
				return err
			}
			elementDestination := unsafe.Add(destination, uintptr(i)*elementSize)
			elementErr := readStackArgument(state, -1, *valueType.element, elementDestination, library, scratch)
			popErr := state.Pop(1)
			if elementErr != nil {
				return fmt.Errorf("[%d]: %w", i+1, elementErr)
			}
			if popErr != nil {
				return popErr
			}
		}
		return nil

	case cCString:
		switch state.TypeName(index) {
		case "nil":
			*(*unsafe.Pointer)(destination) = nil
			return nil
		case "string":
			raw, err := state.Get(index)
			if err != nil {
				return err
			}
			value, ok := raw.(string)
			if !ok {
				return fmt.Errorf("expected a string or FFI pointer for C char*")
			}
			if strings.IndexByte(value, 0) >= 0 {
				return fmt.Errorf("C strings cannot contain NUL bytes")
			}
			data := append([]byte(value), 0)
			scratch.keepers = append(scratch.keepers, data)
			*(*unsafe.Pointer)(destination) = unsafe.Pointer(&data[0])
			return nil
		default:
			pointer, err := readStackPointer(state, index)
			if err != nil {
				return err
			}
			*(*unsafe.Pointer)(destination) = pointer
			return nil
		}

	case cPointer:
		if state.TypeName(index) == "nil" {
			*(*unsafe.Pointer)(destination) = nil
			return nil
		}
		pointer, err := readStackPointer(state, index)
		if err != nil {
			return err
		}
		*(*unsafe.Pointer)(destination) = pointer
		return nil

	default:
		return fmt.Errorf("unsupported argument type %q", valueType.name)
	}
}

func readStackPointer(state *luau.State, index int) (unsafe.Pointer, error) {
	if state.TypeName(index) != "table" {
		return nil, fmt.Errorf("expected nil or an opaque FFI pointer handle")
	}

	if err := state.GetField(index, "__infrared_ffi_type"); err != nil {
		return nil, err
	}
	tagValue, tagErr := state.Get(-1)
	popErr := state.Pop(1)
	if tagErr != nil {
		return nil, tagErr
	}
	if popErr != nil {
		return nil, popErr
	}
	if tag, ok := tagValue.(string); ok && tag == "pointer" {
		if err := state.GetField(index, "value"); err != nil {
			return nil, err
		}
		if state.TypeName(-1) == "nil" {
			if err := state.Pop(1); err != nil {
				return nil, err
			}
			return nil, nil
		}
		pointer, err := readStackPointer(state, -1)
		popErr := state.Pop(1)
		if err != nil {
			return nil, err
		}
		if popErr != nil {
			return nil, popErr
		}
		return pointer, nil
	}

	if err := state.GetField(index, pointerHandleKey); err != nil {
		return nil, err
	}
	raw, err := state.Get(-1)
	popErr = state.Pop(1)
	if err != nil {
		return nil, err
	}
	if popErr != nil {
		return nil, popErr
	}
	id, err := toUnsigned(raw, 64)
	if err != nil || id == 0 {
		return nil, fmt.Errorf("invalid FFI pointer handle")
	}
	pointerHandleMu.RLock()
	pointer, ok := pointerHandles[id]
	pointerHandleMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("FFI pointer handle has been released")
	}
	return pointer, nil
}
