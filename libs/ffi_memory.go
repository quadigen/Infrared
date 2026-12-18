package libs

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/big"
	"runtime"
	"strconv"
	"strings"
	"unsafe"

	"github.com/Leoj030/go-luau/vm"
)

func (library *FFILibrary) structMetadata() map[string]any {
	result := make(map[string]any, len(library.structs))
	for key, record := range library.structs {
		fields := make([]any, 0, len(record.Fields))
		for _, field := range record.Fields {
			fields = append(fields, map[string]any{
				"name":     field.Name,
				"type":     field.Type,
				"offset":   uint64(field.Offset),
				"bitfield": field.BitField,
			})
		}
		result[strings.TrimPrefix(key, "struct ")] = map[string]any{
			"size":      uint64(record.Size),
			"alignment": uint64(record.Alignment),
			"fields":    fields,
		}
	}
	return result
}

func (library *FFILibrary) findStruct(name string) (*clangStruct, error) {
	name = strings.TrimSpace(name)
	if target, ok := library.aliases[name]; ok {
		name = strings.TrimSpace(target)
	}
	if !strings.HasPrefix(name, "struct ") {
		name = "struct " + name
	}
	record := library.structs[name]
	if record == nil {
		return nil, fmt.Errorf("unknown or incomplete C struct %q", name)
	}
	return record, nil
}

func (library *FFILibrary) readStruct(pointer *vm.Value, name string) (map[string]any, error) {
	record, err := library.findStruct(name)
	if err != nil {
		return nil, err
	}
	address, err := pointerValue(pointer)
	if err != nil {
		return nil, err
	}
	data := unsafe.Slice((*byte)(address), int(record.Size))
	return unmarshalCStruct(record, data, library.aliases, library.structs)
}

func (library *FFILibrary) writeStruct(pointer *vm.Value, name string, values map[string]any) error {
	record, err := library.findStruct(name)
	if err != nil {
		return err
	}
	address, err := pointerValue(pointer)
	if err != nil {
		return err
	}
	data, keepers, err := marshalCStruct(record, values, library.aliases, library.structs)
	if err != nil {
		return err
	}
	copy(unsafe.Slice((*byte)(address), int(record.Size)), data)
	runtime.KeepAlive(keepers)
	return nil
}

func pointerValue(value *vm.Value) (unsafe.Pointer, error) {
	if value == nil || value.IsNil() {
		return nil, fmt.Errorf("expected a non-nil FFI pointer handle")
	}
	raw, err := value.Any()
	if err != nil {
		return nil, err
	}
	pointer, _, err := toPointer(raw)
	if err != nil {
		return nil, err
	}
	if pointer == nil {
		return nil, fmt.Errorf("expected a non-nil FFI pointer handle")
	}
	return pointer, nil
}

func pointerOffset(pointer *vm.Value, offsets []uint64, width int) (unsafe.Pointer, error) {
	if width < 1 || width > 16 {
		return nil, fmt.Errorf("invalid native memory access width %d", width)
	}
	base, err := pointerValue(pointer)
	if err != nil {
		return nil, err
	}
	var offset uint64
	if len(offsets) > 0 {
		offset = offsets[0]
	}
	if offset > 1<<30 {
		return nil, fmt.Errorf("native memory offset exceeds 1 GiB safety limit")
	}
	return unsafe.Add(base, uintptr(offset)), nil
}

func readSigned(pointer *vm.Value, width int, offsets []uint64) (int64, error) {
	address, err := pointerOffset(pointer, offsets, width)
	if err != nil {
		return 0, err
	}
	bytes := unsafe.Slice((*byte)(address), width)
	switch width {
	case 1:
		return int64(int8(bytes[0])), nil
	case 2:
		return int64(int16(binary.NativeEndian.Uint16(bytes))), nil
	case 4:
		return int64(int32(binary.NativeEndian.Uint32(bytes))), nil
	case 8:
		return int64(binary.NativeEndian.Uint64(bytes)), nil
	default:
		return 0, fmt.Errorf("unsupported signed width %d", width)
	}
}

func readUnsigned(pointer *vm.Value, width int, offsets []uint64) (uint64, error) {
	address, err := pointerOffset(pointer, offsets, width)
	if err != nil {
		return 0, err
	}
	bytes := unsafe.Slice((*byte)(address), width)
	switch width {
	case 1:
		return uint64(bytes[0]), nil
	case 2:
		return uint64(binary.NativeEndian.Uint16(bytes)), nil
	case 4:
		return uint64(binary.NativeEndian.Uint32(bytes)), nil
	case 8:
		return binary.NativeEndian.Uint64(bytes), nil
	default:
		return 0, fmt.Errorf("unsupported unsigned width %d", width)
	}
}

func writeSigned(pointer *vm.Value, value int64, width int, offsets []uint64) error {
	address, err := pointerOffset(pointer, offsets, width)
	if err != nil {
		return err
	}
	bytes := unsafe.Slice((*byte)(address), width)
	switch width {
	case 1:
		bytes[0] = byte(int8(value))
	case 2:
		binary.NativeEndian.PutUint16(bytes, uint16(int16(value)))
	case 4:
		binary.NativeEndian.PutUint32(bytes, uint32(int32(value)))
	case 8:
		binary.NativeEndian.PutUint64(bytes, uint64(value))
	default:
		return fmt.Errorf("unsupported signed width %d", width)
	}
	return nil
}

func writeUnsigned(pointer *vm.Value, value uint64, width int, offsets []uint64) error {
	address, err := pointerOffset(pointer, offsets, width)
	if err != nil {
		return err
	}
	bytes := unsafe.Slice((*byte)(address), width)
	switch width {
	case 1:
		bytes[0] = byte(value)
	case 2:
		binary.NativeEndian.PutUint16(bytes, uint16(value))
	case 4:
		binary.NativeEndian.PutUint32(bytes, uint32(value))
	case 8:
		binary.NativeEndian.PutUint64(bytes, value)
	default:
		return fmt.Errorf("unsupported unsigned width %d", width)
	}
	return nil
}

func releasePointerVMValue(value *vm.Value) bool {
	if value == nil || value.IsNil() {
		return false
	}
	raw, err := value.Any()
	if err != nil {
		return false
	}
	return releasePointerValue(raw)
}

func marshalCStruct(record *clangStruct, value any, aliases map[string]string, structs map[string]*clangStruct) ([]byte, []any, error) {
	values, ok := value.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("expected a table for struct %s, got %T", record.Name, value)
	}
	buffer := make([]byte, record.Size)
	keepers := make([]any, 0, len(record.Fields)*2)

	for _, field := range record.Fields {
		fieldValue, exists := values[field.Name]
		if !exists {
			continue
		}
		fieldType, err := resolveLibraryCType(field.Type, aliases, structs, false)
		if err != nil {
			return nil, nil, fmt.Errorf("%s.%s: %w", record.Name, field.Name, err)
		}
		encoded, keep, err := marshalCValue(fieldType, fieldValue, aliases, structs)
		if err != nil {
			return nil, nil, fmt.Errorf("%s.%s: %w", record.Name, field.Name, err)
		}
		size := cTypeSize(fieldType)
		if uintptr(len(encoded)) != size || field.Offset+size > uintptr(len(buffer)) {
			return nil, nil, fmt.Errorf("%s.%s has an invalid field layout", record.Name, field.Name)
		}
		copy(buffer[field.Offset:field.Offset+size], encoded)
		keepers = append(keepers, keep...)
	}
	return buffer, keepers, nil
}

func unmarshalCStruct(record *clangStruct, data []byte, aliases map[string]string, structs map[string]*clangStruct) (map[string]any, error) {
	if uintptr(len(data)) < record.Size {
		return nil, fmt.Errorf("not enough bytes to read struct %s", record.Name)
	}
	values := make(map[string]any, len(record.Fields))
	for _, field := range record.Fields {
		fieldType, err := resolveLibraryCType(field.Type, aliases, structs, false)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", record.Name, field.Name, err)
		}
		size := cTypeSize(fieldType)
		if field.Offset+size > uintptr(len(data)) {
			return nil, fmt.Errorf("%s.%s exceeds struct bounds", record.Name, field.Name)
		}
		value, err := unmarshalCValue(fieldType, data[field.Offset:field.Offset+size], aliases, structs)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", record.Name, field.Name, err)
		}
		values[field.Name] = value
	}
	return values, nil
}

func marshalCArray(valueType cType, value any, aliases map[string]string, structs map[string]*clangStruct) ([]byte, []any, error) {
	if valueType.element == nil {
		return nil, nil, fmt.Errorf("array type %q has no element type", valueType.name)
	}
	size := int(cTypeSize(*valueType.element))
	buffer := make([]byte, size*valueType.arrayLen)
	keepers := make([]any, 0)

	if valueType.element.kind == cInt8 || valueType.element.kind == cUint8 {
		if text, ok := value.(string); ok {
			if len(text) > len(buffer) {
				return nil, nil, fmt.Errorf("string is larger than fixed C array")
			}
			copy(buffer, text)
			return buffer, keepers, nil
		}
	}

	var values []any
	switch typed := value.(type) {
	case []any:
		values = typed
	case []byte:
		values = make([]any, len(typed))
		for i := range typed {
			values[i] = uint64(typed[i])
		}
	default:
		return nil, nil, fmt.Errorf("expected an array table for %s, got %T", valueType.name, value)
	}
	if len(values) > valueType.arrayLen {
		return nil, nil, fmt.Errorf("array has %d elements, C array only holds %d", len(values), valueType.arrayLen)
	}

	for i, item := range values {
		encoded, keep, err := marshalCValue(*valueType.element, item, aliases, structs)
		if err != nil {
			return nil, nil, fmt.Errorf("element %d: %w", i+1, err)
		}
		copy(buffer[i*size:(i+1)*size], encoded)
		keepers = append(keepers, keep...)
	}
	return buffer, keepers, nil
}

func unmarshalCArray(valueType cType, data []byte, aliases map[string]string, structs map[string]*clangStruct) (any, error) {
	if valueType.element == nil {
		return nil, fmt.Errorf("array type %q has no element type", valueType.name)
	}
	if valueType.element.kind == cInt8 || valueType.element.kind == cUint8 {
		if index := strings.IndexByte(string(data), 0); index >= 0 {
			data = data[:index]
		}
		return string(data), nil
	}
	size := int(cTypeSize(*valueType.element))
	values := make([]any, valueType.arrayLen)
	for i := range values {
		value, err := unmarshalCValue(*valueType.element, data[i*size:(i+1)*size], aliases, structs)
		if err != nil {
			return nil, err
		}
		values[i] = value
	}
	return values, nil
}

func marshalCValue(valueType cType, value any, aliases map[string]string, structs map[string]*clangStruct) ([]byte, []any, error) {
	size := int(cTypeSize(valueType))
	buffer := make([]byte, size)
	switch valueType.kind {
	case cBool:
		boolean, ok := value.(bool)
		if !ok {
			number, err := toUnsigned(value, 8)
			if err != nil {
				return nil, nil, err
			}
			boolean = number != 0
		}
		if boolean {
			buffer[0] = 1
		}
	case cInt8:
		number, err := toSigned(value, 8)
		if err != nil {
			return nil, nil, err
		}
		buffer[0] = byte(int8(number))
	case cUint8:
		number, err := toUnsigned(value, 8)
		if err != nil {
			return nil, nil, err
		}
		buffer[0] = byte(number)
	case cInt16:
		number, err := toSigned(value, 16)
		if err != nil {
			return nil, nil, err
		}
		binary.NativeEndian.PutUint16(buffer, uint16(int16(number)))
	case cUint16:
		number, err := toUnsigned(value, 16)
		if err != nil {
			return nil, nil, err
		}
		binary.NativeEndian.PutUint16(buffer, uint16(number))
	case cInt32:
		number, err := toSigned(value, 32)
		if err != nil {
			return nil, nil, err
		}
		binary.NativeEndian.PutUint32(buffer, uint32(int32(number)))
	case cUint32:
		number, err := toUnsigned(value, 32)
		if err != nil {
			return nil, nil, err
		}
		binary.NativeEndian.PutUint32(buffer, uint32(number))
	case cInt64:
		number, err := toSigned(value, 64)
		if err != nil {
			return nil, nil, err
		}
		binary.NativeEndian.PutUint64(buffer, uint64(number))
	case cUint64:
		number, err := toUnsigned(value, 64)
		if err != nil {
			return nil, nil, err
		}
		binary.NativeEndian.PutUint64(buffer, number)
	case cFloat32:
		number, err := toFloat(value)
		if err != nil {
			return nil, nil, err
		}
		binary.NativeEndian.PutUint32(buffer, math.Float32bits(float32(number)))
	case cFloat64:
		number, err := toFloat(value)
		if err != nil {
			return nil, nil, err
		}
		binary.NativeEndian.PutUint64(buffer, math.Float64bits(number))
	case cCString, cPointer:
		pointer, keep, err := pointerForField(valueType, value)
		if err != nil {
			return nil, nil, err
		}
		binary.NativeEndian.PutUint64(buffer, uint64(uintptr(pointer)))
		return buffer, keep, nil
	case cStruct:
		return marshalCStruct(valueType.record, value, aliases, structs)
	case cArray:
		return marshalCArray(valueType, value, aliases, structs)
	case cInt128, cUint128:
		data, err := encode128(value, valueType.kind == cInt128)
		return data, nil, err
	default:
		return nil, nil, fmt.Errorf("cannot marshal C type %q", valueType.name)
	}
	return buffer, nil, nil
}

func pointerForField(valueType cType, value any) (unsafe.Pointer, []any, error) {
	if value == nil {
		return nil, nil, nil
	}
	if valueType.kind == cCString {
		if text, ok := value.(string); ok {
			if strings.IndexByte(text, 0) >= 0 {
				return nil, nil, fmt.Errorf("C strings cannot contain NUL bytes")
			}
			buffer := append([]byte(text), 0)
			return unsafe.Pointer(&buffer[0]), []any{buffer}, nil
		}
	}
	pointer, keep, err := toPointer(value)
	return pointer, keep, err
}

func unmarshalCValue(valueType cType, data []byte, aliases map[string]string, structs map[string]*clangStruct) (any, error) {
	switch valueType.kind {
	case cBool:
		return data[0] != 0, nil
	case cInt8:
		return int64(int8(data[0])), nil
	case cUint8:
		return uint64(data[0]), nil
	case cInt16:
		return int64(int16(binary.NativeEndian.Uint16(data))), nil
	case cUint16:
		return uint64(binary.NativeEndian.Uint16(data)), nil
	case cInt32:
		return int64(int32(binary.NativeEndian.Uint32(data))), nil
	case cUint32:
		return uint64(binary.NativeEndian.Uint32(data)), nil
	case cInt64:
		return int64(binary.NativeEndian.Uint64(data)), nil
	case cUint64:
		return binary.NativeEndian.Uint64(data), nil
	case cFloat32:
		return float64(math.Float32frombits(binary.NativeEndian.Uint32(data))), nil
	case cFloat64:
		return math.Float64frombits(binary.NativeEndian.Uint64(data)), nil
	case cCString, cPointer:
		addressBits := binary.NativeEndian.Uint64(data)
		address := *(*unsafe.Pointer)(unsafe.Pointer(&addressBits))
		if address == nil {
			return nil, nil
		}
		if valueType.kind == cCString {
			return readCString(address)
		}
		return exposePointerHandle(address), nil
	case cStruct:
		return unmarshalCStruct(valueType.record, data, aliases, structs)
	case cArray:
		return unmarshalCArray(valueType, data, aliases, structs)
	case cInt128:
		return decode128(data, true), nil
	case cUint128:
		return decode128(data, false), nil
	default:
		return nil, fmt.Errorf("cannot unmarshal C type %q", valueType.name)
	}
}

func encode128(value any, signed bool) ([]byte, error) {
	number := new(big.Int)
	switch typed := value.(type) {
	case string:
		if _, ok := number.SetString(typed, 0); !ok {
			if _, ok := number.SetString(typed, 10); !ok {
				return nil, fmt.Errorf("invalid 128-bit integer %q", typed)
			}
		}
	case map[string]any:
		low, err := parseUint64Exact(typed["low"])
		if err != nil {
			return nil, fmt.Errorf("int128.low: %w", err)
		}
		high, err := parseUint64Exact(typed["high"])
		if err != nil {
			return nil, fmt.Errorf("int128.high: %w", err)
		}
		data := make([]byte, 16)
		binary.NativeEndian.PutUint64(data[:8], low)
		binary.NativeEndian.PutUint64(data[8:], high)
		return data, nil
	default:
		return nil, fmt.Errorf("128-bit values must be decimal strings or {low, high} uint64 words")
	}
	limit := new(big.Int).Lsh(big.NewInt(1), 127)
	if signed {
		minimum := new(big.Int).Neg(new(big.Int).Set(limit))
		maximum := new(big.Int).Sub(new(big.Int).Set(limit), big.NewInt(1))
		if number.Cmp(minimum) < 0 || number.Cmp(maximum) > 0 {
			return nil, fmt.Errorf("signed 128-bit integer is out of range")
		}
		if number.Sign() < 0 {
			number.Add(number, new(big.Int).Lsh(big.NewInt(1), 128))
		}
	} else {
		maximum := new(big.Int).Lsh(big.NewInt(1), 128)
		if number.Sign() < 0 || number.Cmp(maximum) >= 0 {
			return nil, fmt.Errorf("unsigned 128-bit integer is out of range")
		}
	}
	data := make([]byte, 16)
	little := number.FillBytes(make([]byte, 16))
	for i := range little {
		data[i] = little[len(little)-1-i]
	}
	return data, nil
}

func decode128(data []byte, signed bool) string {
	if len(data) < 16 {
		return "0"
	}
	reversed := make([]byte, 16)
	for i := range reversed {
		reversed[15-i] = data[i]
	}
	number := new(big.Int).SetBytes(reversed)
	if signed && data[15]&0x80 != 0 {
		number.Sub(number, new(big.Int).Lsh(big.NewInt(1), 128))
	}
	return number.String()
}

func parseUint64Exact(value any) (uint64, error) {
	switch typed := value.(type) {
	case string:
		result, err := strconv.ParseUint(typed, 0, 64)
		if err != nil {
			result, err = strconv.ParseUint(typed, 10, 64)
		}
		return result, err
	case float64:
		if typed < 0 || typed > 9007199254740991 || math.Trunc(typed) != typed {
			return 0, fmt.Errorf("number must be an exact non-negative integer or decimal string")
		}
		return uint64(typed), nil
	case uint64:
		return typed, nil
	case int64:
		if typed < 0 {
			return 0, fmt.Errorf("number cannot be negative")
		}
		return uint64(typed), nil
	default:
		return 0, fmt.Errorf("expected uint64 decimal string or exact number")
	}
}
