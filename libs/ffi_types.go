package libs

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"

	"github.com/go-webgpu/goffi/types"
)

func resolveLibraryCType(original string, aliases map[string]string, structs map[string]*clangStruct, allowVoid bool) (cType, error) {
	name := cleanCTypeName(strings.TrimSpace(original))

	for depth := 0; depth < 24; depth++ {
		if target, ok := aliases[name]; ok {
			next := cleanCTypeName(target)
			if next == name || next == "" {
				break
			}
			name = next
			continue
		}
		if star := strings.IndexByte(name, '*'); star >= 0 {
			base := strings.TrimSpace(name[:star])
			suffix := strings.TrimSpace(name[star:])
			if target, ok := aliases[base]; ok {
				name = cleanCTypeName(target + " " + suffix)
				continue
			}
		}
		break
	}

	if returnName, parameters, variadic, ok := parseCallbackType(name); ok {
		callbackReturn, err := resolveLibraryCType(returnName, aliases, structs, true)
		if err != nil {
			return cType{}, fmt.Errorf("callback return: %w", err)
		}
		callbackArguments := make([]cType, len(parameters))
		for i, parameter := range parameters {
			callbackArguments[i], err = resolveLibraryCType(parameter, aliases, structs, false)
			if err != nil {
				return cType{}, fmt.Errorf("callback argument %d: %w", i+1, err)
			}
		}
		return cType{
			name: original, descriptor: types.PointerTypeDescriptor, kind: cCallback,
			callbackArgs: callbackArguments, callbackReturn: &callbackReturn,
			callbackVariadic: variadic,
		}, nil
	}

	if open := strings.LastIndexByte(name, '['); open >= 0 && strings.HasSuffix(name, "]") {
		length, err := strconv.Atoi(strings.TrimSuffix(name[open+1:], "]"))
		if err != nil || length < 1 || length > 1<<20 {
			return cType{}, fmt.Errorf("unsupported C array type %q", original)
		}
		element, err := resolveLibraryCType(strings.TrimSpace(name[:open]), aliases, structs, false)
		if err != nil {
			return cType{}, err
		}
		members := make([]*types.TypeDescriptor, length)
		for i := range members {
			members[i] = element.descriptor
		}
		descriptor := &types.TypeDescriptor{
			Kind: types.StructType, Size: cTypeSize(element) * uintptr(length),
			Alignment: cTypeAlignment(element), Members: members,
		}
		return cType{name: original, descriptor: descriptor, kind: cArray, element: &element, arrayLen: length}, nil
	}

	if strings.Contains(name, "*") {
		base := strings.TrimSpace(strings.SplitN(name, "*", 2)[0])
		var pointee cType
		if isStructPointee(base, aliases, structs) {
			// Struct pointers are opaque at the ABI boundary. Resolving their
			// complete layout here recursively follows self-referential fields
			// (for example, linked-list nodes) until the Go stack overflows.
			pointee = cType{name: base, descriptor: types.PointerTypeDescriptor, kind: cPointer}
		} else {
			var err error
			pointee, err = resolveLibraryCType(base, aliases, structs, false)
			if err != nil {
				pointee = cType{name: base, descriptor: types.PointerTypeDescriptor, kind: cPointer}
			}
		}
		if base == "char" && strings.Count(name, "*") == 1 {
			return cType{name: original, descriptor: types.PointerTypeDescriptor, kind: cCString, pointee: &pointee}, nil
		}
		return cType{name: original, descriptor: types.PointerTypeDescriptor, kind: cPointer, pointee: &pointee}, nil
	}

	if strings.HasPrefix(name, "union ") {
		return cType{}, fmt.Errorf("C unions are not supported yet")
	}
	if strings.HasPrefix(name, "struct ") || (structs != nil && structs["struct "+name] != nil) {
		key := name
		if !strings.HasPrefix(key, "struct ") {
			key = "struct " + key
		}
		if structs == nil || structs[key] == nil {
			return cType{}, fmt.Errorf("Clang did not emit a layout for %q", key)
		}
		return resolveStructCType(original, structs[key], aliases, structs)
	}

	if strings.HasPrefix(name, "enum ") {
		name = "int"
	}
	if name == "void" {
		if allowVoid {
			return cType{name: original, descriptor: types.VoidTypeDescriptor, kind: cVoid}, nil
		}
		return cType{}, fmt.Errorf("void is not a valid argument type")
	}
	if name == "__int128" || name == "__int128_t" || name == "unsigned __int128" || name == "__uint128_t" {
		if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
			return cType{}, fmt.Errorf("128-bit integer ABI mapping is currently verified only on Linux x86-64")
		}
		if strings.HasPrefix(name, "unsigned") || name == "__uint128_t" {
			return cType{name: original, descriptor: int128Descriptor(), kind: cUint128, bits: 128}, nil
		}
		return cType{name: original, descriptor: int128Descriptor(), kind: cInt128, signed: true, bits: 128}, nil
	}
	if name == "long double" || strings.Contains(name, "_Complex") || strings.Contains(name, "__vector") {
		return cType{}, fmt.Errorf("C ABI type %q is not supported by goffi's TypeDescriptor API", original)
	}

	switch strings.Join(strings.Fields(name), " ") {
	case "_Bool", "bool":
		return cType{name: original, descriptor: types.UInt8TypeDescriptor, kind: cBool, bits: 8}, nil
	case "char", "signed char":
		return cType{name: original, descriptor: types.SInt8TypeDescriptor, kind: cInt8, signed: true, bits: 8}, nil
	case "unsigned char":
		return cType{name: original, descriptor: types.UInt8TypeDescriptor, kind: cUint8, bits: 8}, nil
	case "short", "short int", "signed short", "signed short int":
		return cType{name: original, descriptor: types.SInt16TypeDescriptor, kind: cInt16, signed: true, bits: 16}, nil
	case "unsigned short", "unsigned short int":
		return cType{name: original, descriptor: types.UInt16TypeDescriptor, kind: cUint16, bits: 16}, nil
	case "int", "signed", "signed int":
		return cType{name: original, descriptor: types.SInt32TypeDescriptor, kind: cInt32, signed: true, bits: 32}, nil
	case "unsigned", "unsigned int":
		return cType{name: original, descriptor: types.UInt32TypeDescriptor, kind: cUint32, bits: 32}, nil
	case "long", "long int", "signed long", "signed long int":
		return platformLongType(original, true), nil
	case "unsigned long", "unsigned long int":
		return platformLongType(original, false), nil
	case "long long", "long long int", "signed long long", "signed long long int":
		return cType{name: original, descriptor: types.SInt64TypeDescriptor, kind: cInt64, signed: true, bits: 64}, nil
	case "unsigned long long", "unsigned long long int":
		return cType{name: original, descriptor: types.UInt64TypeDescriptor, kind: cUint64, bits: 64}, nil
	case "float":
		return cType{name: original, descriptor: types.FloatTypeDescriptor, kind: cFloat32, bits: 32}, nil
	case "double":
		return cType{name: original, descriptor: types.DoubleTypeDescriptor, kind: cFloat64, bits: 64}, nil
	default:
		return cType{}, fmt.Errorf("unsupported C type %q", original)
	}
}

func parseCallbackType(name string) (returnType string, arguments []string, variadic bool, ok bool) {
	open := strings.Index(name, "(*")
	if open < 0 {
		return "", nil, false, false
	}
	closeRel := strings.Index(name[open+2:], ")")
	if closeRel < 0 {
		return "", nil, false, false
	}
	close := open + 2 + closeRel
	after := strings.TrimSpace(name[close+1:])
	if len(after) < 2 || after[0] != '(' || !strings.HasSuffix(after, ")") {
		return "", nil, false, false
	}
	returnType = strings.TrimSpace(name[:open])
	if returnType == "" {
		return "", nil, false, false
	}
	parameterText := strings.TrimSpace(after[1 : len(after)-1])
	if parameterText == "" || parameterText == "void" {
		return returnType, nil, false, true
	}
	for _, parameter := range splitCParameters(parameterText) {
		parameter = strings.TrimSpace(parameter)
		if parameter == "..." {
			variadic = true
		} else {
			arguments = append(arguments, parameter)
		}
	}
	return returnType, arguments, variadic, true
}

func splitCParameters(value string) []string {
	var result []string
	start, depthParen, depthBracket := 0, 0, 0
	for i, character := range value {
		switch character {
		case '(':
			depthParen++
		case ')':
			depthParen--
		case '[':
			depthBracket++
		case ']':
			depthBracket--
		case ',':
			if depthParen == 0 && depthBracket == 0 {
				result = append(result, strings.TrimSpace(value[start:i]))
				start = i + 1
			}
		}
	}
	return append(result, strings.TrimSpace(value[start:]))
}

func isStructPointee(name string, aliases map[string]string, structs map[string]*clangStruct) bool {
	name = cleanCTypeName(strings.TrimSpace(name))
	for depth := 0; depth < 24; depth++ {
		target, ok := aliases[name]
		if !ok {
			break
		}
		next := cleanCTypeName(strings.TrimSpace(target))
		if next == "" || next == name {
			break
		}
		name = next
	}
	if strings.HasPrefix(name, "struct ") {
		return true
	}
	return structs != nil && structs["struct "+name] != nil
}

type cStructField struct {
	name   string
	offset uintptr
	typ    cType
}

func resolveStructCType(original string, record *clangStruct, aliases map[string]string, structs map[string]*clangStruct) (cType, error) {
	if record.Size == 0 || record.Alignment == 0 {
		return cType{}, fmt.Errorf("Clang did not provide size/alignment for struct %s", record.Name)
	}
	members := make([]*types.TypeDescriptor, len(record.Fields))
	fields := make([]cStructField, len(record.Fields))
	var offset, maximumAlignment uintptr = 0, 1
	for i, field := range record.Fields {
		if field.BitField {
			return cType{}, fmt.Errorf("struct %s contains bitfields, which are not supported", record.Name)
		}
		fieldType, err := resolveLibraryCType(field.Type, aliases, structs, false)
		if err != nil {
			return cType{}, fmt.Errorf("struct %s field %s: %w", record.Name, field.Name, err)
		}
		members[i] = fieldType.descriptor
		fields[i] = cStructField{name: field.Name, offset: field.Offset, typ: fieldType}
		alignment := cTypeAlignment(fieldType)
		if alignment > maximumAlignment {
			maximumAlignment = alignment
		}
		expectedOffset := alignUp(offset, alignment)
		if expectedOffset != field.Offset {
			return cType{}, fmt.Errorf("struct %s field %s has offset %d; natural layout expects %d (packed/bitfield layouts are unsupported)", record.Name, field.Name, field.Offset, expectedOffset)
		}
		offset = expectedOffset + cTypeSize(fieldType)
	}
	if alignUp(offset, maximumAlignment) != record.Size || maximumAlignment != record.Alignment {
		return cType{}, fmt.Errorf("struct %s layout does not match natural C layout (size=%d align=%d)", record.Name, record.Size, record.Alignment)
	}
	descriptor := &types.TypeDescriptor{Kind: types.StructType, Size: record.Size, Alignment: record.Alignment, Members: members}
	vmType, vmStructOK := buildVMLuauStructType(record, aliases, structs)
	return cType{
		name: original, descriptor: descriptor, kind: cStruct, record: record, fields: fields,
		vmType: vmType, vmStructOK: vmStructOK,
	}, nil
}

func cTypeSize(valueType cType) uintptr {
	if valueType.descriptor == nil {
		return 0
	}
	return valueType.descriptor.Size
}

func cTypeAlignment(valueType cType) uintptr {
	if valueType.descriptor == nil || valueType.descriptor.Alignment == 0 {
		return 1
	}
	return valueType.descriptor.Alignment
}

func alignUp(value, alignment uintptr) uintptr {
	if alignment <= 1 {
		return value
	}
	return (value + alignment - 1) &^ (alignment - 1)
}

func int128Descriptor() *types.TypeDescriptor {
	return &types.TypeDescriptor{
		Kind: types.StructType, Size: 16, Alignment: 16,
		Members: []*types.TypeDescriptor{types.UInt64TypeDescriptor, types.UInt64TypeDescriptor},
	}
}
