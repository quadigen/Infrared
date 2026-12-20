package libs

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"unsafe"

	"github.com/Leoj030/go-luau/vm"
)

type nativeFastPlan struct {
	argOffsets   []uintptr
	argBytes     uintptr
	resultOffset uintptr
	storageSize  uintptr
	alignment    uintptr
}

type ffiCallScratch struct {
	storage     []byte
	argPointers []unsafe.Pointer
	keepers     []any
	structArgs  []reflect.Value
}

func buildNativeFastPlan(function *nativeFunction) *nativeFastPlan {
	if function.variadic {
		return nil
	}
	for _, argument := range function.arguments {
		if argument.kind == cCallback {
			return nil
		}
	}

	plan := &nativeFastPlan{
		argOffsets: make([]uintptr, len(function.arguments)),
		alignment:  16,
	}
	var offset uintptr
	for i, argument := range function.arguments {
		alignment := cTypeAlignment(argument)
		if alignment > plan.alignment {
			plan.alignment = alignment
		}
		offset = alignUp(offset, alignment)
		plan.argOffsets[i] = offset
		offset += cTypeSize(argument)
	}
	plan.argBytes = offset

	resultAlignment := cTypeAlignment(function.result)
	if resultAlignment > plan.alignment {
		plan.alignment = resultAlignment
	}
	plan.resultOffset = alignUp(offset, resultAlignment)
	plan.storageSize = plan.resultOffset + cTypeSize(function.result)
	if plan.storageSize == 0 {
		plan.storageSize = 1
	}
	return plan
}

func alignedStoragePointer(storage []byte, alignment uintptr) unsafe.Pointer {
	base := unsafe.Pointer(&storage[0])
	if alignment <= 1 {
		return base
	}
	remainder := uintptr(base) & (alignment - 1)
	if remainder == 0 {
		return base
	}
	return unsafe.Add(base, alignment-remainder)
}

func (function *nativeFunction) newCallScratch() *ffiCallScratch {
	plan := function.fastPlan
	scratch := &ffiCallScratch{
		storage:     make([]byte, int(plan.storageSize+plan.alignment-1)),
		argPointers: make([]unsafe.Pointer, len(function.arguments)),
		keepers:     make([]any, 0, len(function.arguments)*2),
		structArgs:  make([]reflect.Value, len(function.arguments)),
	}
	for i, argument := range function.arguments {
		if argument.kind == cStruct && argument.vmStructOK {
			scratch.structArgs[i] = reflect.New(argument.vmType)
		}
	}
	return scratch
}

func (function *nativeFunction) callFixed(values []*vm.Value) (any, error) {
	library := function.library
	library.mu.RLock()
	defer library.mu.RUnlock()

	if !library.Loaded {
		return nil, fmt.Errorf("library %q has already been closed", library.Path)
	}
	if len(values) != len(function.arguments) {
		return nil, fmt.Errorf("%s expects %d arguments, got %d", function.name, len(function.arguments), len(values))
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
		value := values[i]
		if argumentType.kind == cStruct && argumentType.vmStructOK && value != nil && value.Type() == "table" {
			structValue := scratch.structArgs[i]
			structValue.Elem().SetZero()
			if err := value.Decode(structValue.Interface()); err != nil {
				return nil, fmt.Errorf("%s argument %d: %w", function.name, i+1, err)
			}
			scratch.argPointers[i] = structValue.UnsafePointer()
			continue
		}

		decoded, err := luaValueToGo(value)
		if err != nil {
			return nil, fmt.Errorf("%s argument %d: %w", function.name, i+1, err)
		}
		decoded, _, err = unwrapTaggedValue(decoded)
		if err != nil {
			return nil, fmt.Errorf("%s argument %d: %w", function.name, i+1, err)
		}

		destination := unsafe.Add(base, function.fastPlan.argOffsets[i])
		if err := writeFixedArgument(argumentType, decoded, destination, library, scratch); err != nil {
			return nil, fmt.Errorf("%s argument %d: %w", function.name, i+1, err)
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
		return nil, fmt.Errorf("%s: native call failed: %w", function.name, callErr)
	}

	return readFixedReturn(function.result, resultPointer, library)
}

func writeFixedArgument(valueType cType, value any, destination unsafe.Pointer, library *FFILibrary, scratch *ffiCallScratch) error {
	switch valueType.kind {
	case cBool:
		boolean, ok := value.(bool)
		if !ok {
			number, err := toUnsigned(value, 8)
			if err != nil {
				return err
			}
			boolean = number != 0
		}
		if boolean {
			*(*uint8)(destination) = 1
		} else {
			*(*uint8)(destination) = 0
		}
		return nil
	case cInt8:
		number, err := toSigned(value, 8)
		if err != nil {
			return err
		}
		*(*int8)(destination) = int8(number)
		return nil
	case cUint8:
		number, err := toUnsigned(value, 8)
		if err != nil {
			return err
		}
		*(*uint8)(destination) = uint8(number)
		return nil
	case cInt16:
		number, err := toSigned(value, 16)
		if err != nil {
			return err
		}
		*(*int16)(destination) = int16(number)
		return nil
	case cUint16:
		number, err := toUnsigned(value, 16)
		if err != nil {
			return err
		}
		*(*uint16)(destination) = uint16(number)
		return nil
	case cInt32:
		number, err := toSigned(value, 32)
		if err != nil {
			return err
		}
		*(*int32)(destination) = int32(number)
		return nil
	case cUint32:
		number, err := toUnsigned(value, 32)
		if err != nil {
			return err
		}
		*(*uint32)(destination) = uint32(number)
		return nil
	case cInt64:
		number, err := toSigned(value, 64)
		if err != nil {
			return err
		}
		*(*int64)(destination) = number
		return nil
	case cUint64:
		number, err := toUnsigned(value, 64)
		if err != nil {
			return err
		}
		*(*uint64)(destination) = number
		return nil
	case cFloat32:
		number, err := toFloat(value)
		if err != nil {
			return err
		}
		*(*float32)(destination) = float32(number)
		return nil
	case cFloat64:
		number, err := toFloat(value)
		if err != nil {
			return err
		}
		*(*float64)(destination) = number
		return nil
	}

	pointer, keepers, err := makeNativeArgument(valueType, value, library.aliases, library.structs)
	if err != nil {
		return err
	}
	size := int(cTypeSize(valueType))
	if size > 0 {
		copy(unsafe.Slice((*byte)(destination), size), unsafe.Slice((*byte)(pointer), size))
	}
	scratch.keepers = append(scratch.keepers, keepers...)
	runtime.KeepAlive(keepers)
	return nil
}

func readFixedReturn(valueType cType, pointer unsafe.Pointer, library *FFILibrary) (any, error) {
	switch valueType.kind {
	case cVoid:
		return nil, nil
	case cBool:
		return *(*uint8)(pointer) != 0, nil
	case cInt8:
		return int64(*(*int8)(pointer)), nil
	case cUint8:
		return uint64(*(*uint8)(pointer)), nil
	case cInt16:
		return int64(*(*int16)(pointer)), nil
	case cUint16:
		return uint64(*(*uint16)(pointer)), nil
	case cInt32:
		return int64(*(*int32)(pointer)), nil
	case cUint32:
		return uint64(*(*uint32)(pointer)), nil
	case cInt64:
		return *(*int64)(pointer), nil
	case cUint64:
		return *(*uint64)(pointer), nil
	case cFloat32:
		return float64(*(*float32)(pointer)), nil
	case cFloat64:
		return *(*float64)(pointer), nil
	case cCString:
		value := *(*unsafe.Pointer)(pointer)
		if value == nil {
			return nil, nil
		}
		return readCString(value)
	case cPointer:
		value := *(*unsafe.Pointer)(pointer)
		if value == nil {
			return nil, nil
		}
		return exposePointerHandle(value), nil
	case cStruct:
		data := unsafe.Slice((*byte)(pointer), int(cTypeSize(valueType)))
		return unmarshalCStruct(valueType.record, data, library.aliases, library.structs)
	case cArray:
		data := unsafe.Slice((*byte)(pointer), int(cTypeSize(valueType)))
		return unmarshalCArray(valueType, data, library.aliases, library.structs)
	case cInt128:
		data := unsafe.Slice((*byte)(pointer), 16)
		return decode128(data, true), nil
	case cUint128:
		data := unsafe.Slice((*byte)(pointer), 16)
		return decode128(data, false), nil
	default:
		return nil, fmt.Errorf("unsupported return type %q", valueType.name)
	}
}

func buildVMLuauStructType(record *clangStruct, aliases map[string]string, structs map[string]*clangStruct) (result reflect.Type, ok bool) {
	defer func() {
		if recover() != nil {
			result = nil
			ok = false
		}
	}()

	fields := make([]reflect.StructField, 0, len(record.Fields))
	for _, field := range record.Fields {
		if field.BitField || field.Name == "" {
			return nil, false
		}
		fieldType, err := resolveLibraryCType(field.Type, aliases, structs, false)
		if err != nil {
			return nil, false
		}
		goType, supported := cTypeToVMReflectType(fieldType)
		if !supported {
			return nil, false
		}
		name := strings.ToUpper(field.Name[:1]) + field.Name[1:]
		if !tokenIsExportedIdentifier(name) {
			return nil, false
		}
		fields = append(fields, reflect.StructField{
			Name: name,
			Type: goType,
			Tag:  reflect.StructTag(`luau:"` + field.Name + `"`),
		})
	}

	result = reflect.StructOf(fields)
	if result.Size() != record.Size || uintptr(result.Align()) != record.Alignment {
		return nil, false
	}
	for i, field := range record.Fields {
		if result.Field(i).Offset != field.Offset {
			return nil, false
		}
	}
	return result, true
}

func cTypeToVMReflectType(valueType cType) (reflect.Type, bool) {
	switch valueType.kind {
	case cBool:
		return reflect.TypeOf(false), true
	case cInt8:
		return reflect.TypeOf(int8(0)), true
	case cUint8:
		return reflect.TypeOf(uint8(0)), true
	case cInt16:
		return reflect.TypeOf(int16(0)), true
	case cUint16:
		return reflect.TypeOf(uint16(0)), true
	case cInt32:
		return reflect.TypeOf(int32(0)), true
	case cUint32:
		return reflect.TypeOf(uint32(0)), true
	case cInt64:
		return reflect.TypeOf(int64(0)), true
	case cUint64:
		return reflect.TypeOf(uint64(0)), true
	case cFloat32:
		return reflect.TypeOf(float32(0)), true
	case cFloat64:
		return reflect.TypeOf(float64(0)), true
	case cStruct:
		return valueType.vmType, valueType.vmStructOK
	case cArray:
		// The VM decoder maps Luau strings directly to []byte, not fixed Go
		// byte arrays. Keep C char buffers on the compatibility marshaller.
		if valueType.element == nil || valueType.element.kind == cInt8 || valueType.element.kind == cUint8 {
			return nil, false
		}
		element, ok := cTypeToVMReflectType(*valueType.element)
		if !ok {
			return nil, false
		}
		return reflect.ArrayOf(valueType.arrayLen, element), true
	default:
		return nil, false
	}
}

func tokenIsExportedIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for i, r := range value {
		if i == 0 {
			return r >= 'A' && r <= 'Z'
		}
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
