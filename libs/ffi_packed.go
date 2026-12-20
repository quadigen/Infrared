package libs

import (
	"fmt"
	"reflect"
	"strings"
	"unsafe"

	"github.com/Leoj030/go-luau/vm"
)

type packedStruct struct {
	name string
	data []byte
}

const packedStructHandleKey = "__infrared_ffi_packed_struct"

// packStruct snapshots a Luau table into its verified native C layout. The
// returned value is immutable from the FFI's perspective; repack it after
// changing fields in the source table.
func (library *FFILibrary) packStruct(name string, value *vm.Value) (map[string]any, error) {
	if value == nil || value.Type() != "table" {
		return nil, fmt.Errorf("packStruct expects a table for %s", name)
	}

	name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "struct "))
	if name == "" {
		return nil, fmt.Errorf("packStruct requires a C struct name")
	}

	library.mu.Lock()
	defer library.mu.Unlock()

	if !library.Loaded {
		return nil, fmt.Errorf("library %q has already been closed", library.Path)
	}

	record := library.structs["struct "+name]
	if record == nil {
		return nil, fmt.Errorf("C struct %q was not found in the loaded headers", name)
	}

	if library.packedStructTypes == nil {
		library.packedStructTypes = make(map[string]reflect.Type)
	}
	goType, ok := library.packedStructTypes[record.Name]
	if !ok {
		goType, ok = buildVMLuauStructType(record, library.aliases, library.structs)
		if ok {
			library.packedStructTypes[record.Name] = goType
		}
	}
	if !ok {
		return nil, fmt.Errorf("C struct %q cannot be packed: it contains fields unsupported by the Luau struct decoder", name)
	}

	decoded := reflect.New(goType)
	if err := value.Decode(decoded.Interface()); err != nil {
		return nil, fmt.Errorf("decode C struct %s: %w", name, err)
	}

	bytes := unsafe.Slice((*byte)(decoded.UnsafePointer()), int(record.Size))
	data := append([]byte(nil), bytes...)

	if library.packedStructs == nil {
		library.packedStructs = make(map[uint64]packedStruct)
	}
	handle := packedStructHandleCounter.Add(1)
	if handle == 0 || handle >= 1<<53 {
		return nil, fmt.Errorf("packed struct handle space exhausted")
	}
	library.packedStructs[handle] = packedStruct{name: record.Name, data: data}

	return map[string]any{packedStructHandleKey: handle}, nil
}

// readPackedStruct is called while callStack holds library.mu.RLock.
func readPackedStruct(state interface {
	TypeName(int) string
	GetField(int, string) error
	Get(int) (any, error)
	Pop(int) error
}, index int, valueType cType, destination unsafe.Pointer, library *FFILibrary) (bool, error) {
	if state.TypeName(index) != "table" {
		return false, nil
	}

	if err := state.GetField(index, packedStructHandleKey); err != nil {
		return false, err
	}
	rawHandle, getErr := state.Get(-1)
	popErr := state.Pop(1)
	if getErr != nil {
		return false, getErr
	}
	if popErr != nil {
		return false, popErr
	}
	if rawHandle == nil {
		return false, nil
	}

	handle, err := toUnsigned(rawHandle, 64)
	if err != nil || handle == 0 {
		return false, fmt.Errorf("invalid packed C struct handle")
	}
	packed, exists := library.packedStructs[handle]
	if !exists {
		return false, fmt.Errorf("packed C struct has been released or its library is closed")
	}
	if packed.name != valueType.record.Name {
		return false, fmt.Errorf("packed struct type %s cannot be passed as %s", packed.name, valueType.record.Name)
	}

	expectedSize := int(cTypeSize(valueType))
	if len(packed.data) != expectedSize {
		return false, fmt.Errorf("packed struct %s has %d bytes; expected %d", packed.name, len(packed.data), expectedSize)
	}
	copy(unsafe.Slice((*byte)(destination), expectedSize), packed.data)
	return true, nil
}

func (library *FFILibrary) releasePackedStruct(value *vm.Value) (bool, error) {
	if value == nil || value.Type() != "table" {
		return false, fmt.Errorf("releaseStruct expects a packed struct value")
	}
	var descriptor map[string]any
	if err := value.Decode(&descriptor); err != nil {
		return false, err
	}
	rawHandle, exists := descriptor[packedStructHandleKey]
	if !exists {
		return false, fmt.Errorf("value is not a packed C struct")
	}
	handle, err := toUnsigned(rawHandle, 64)
	if err != nil || handle == 0 {
		return false, fmt.Errorf("invalid packed C struct handle")
	}

	library.mu.Lock()
	defer library.mu.Unlock()
	if _, exists := library.packedStructs[handle]; !exists {
		return false, nil
	}
	delete(library.packedStructs, handle)
	return true, nil
}
