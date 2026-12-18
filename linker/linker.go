package linker

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"unsafe"
)

var (
	ErrUnsupportedTarget = errors.New("linker: unsupported target")
	ErrClosed            = errors.New("linker: linked image is closed")
)

const (
	rX86_64None         = 0
	rX86_64_64          = 1
	rX86_64PC32         = 2
	rX86_64PLT32        = 4
	rX86_64GOTPCREL     = 9
	rX86_64_32          = 10
	rX86_64_32S         = 11
	rX86_64GOTPCRELX    = 41
	rX86_64REXGOTPCRELX = 42

	maxLinkedImageSize = 1 << 30
)

type Options struct {
	Symbols map[string]uintptr
}

type Image struct {
	mu        sync.RWMutex
	memory    []byte
	symbols   map[string]uintptr
	functions map[string]unsafe.Pointer
	closed    bool
}

func (image *Image) Lookup(name string) (uintptr, bool) {
	if image == nil {
		return 0, false
	}
	image.mu.RLock()
	defer image.mu.RUnlock()
	if image.closed {
		return 0, false
	}
	address, ok := image.symbols[name]
	return address, ok
}

func (image *Image) LookupFunction(name string) (unsafe.Pointer, bool) {
	if image == nil {
		return nil, false
	}
	image.mu.RLock()
	defer image.mu.RUnlock()
	if image.closed {
		return nil, false
	}
	address, ok := image.functions[name]
	return address, ok
}

func (image *Image) Symbols() []string {
	if image == nil {
		return nil
	}
	image.mu.RLock()
	defer image.mu.RUnlock()
	if image.closed {
		return nil
	}
	names := make([]string, 0, len(image.symbols))
	for name := range image.symbols {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (image *Image) Close() error {
	if image == nil {
		return nil
	}
	image.mu.Lock()
	defer image.mu.Unlock()
	if image.closed {
		return nil
	}
	image.closed = true
	if len(image.memory) == 0 {
		return nil
	}
	err := freeExecutableMemory(image.memory)
	image.memory = nil
	image.symbols = nil
	image.functions = nil
	return err
}

func LinkArchive(archive []byte, options Options) (*Image, error) {
	objects, err := Decode(archive)
	if err != nil {
		return nil, err
	}
	return Link(objects, options)
}

type objectSymbol struct {
	name    string
	info    byte
	other   byte
	section uint16
	value   uint64
	size    uint64
}

type linkedSection struct {
	index      int
	section    *elf.Section
	data       []byte
	size       uint64
	offset     uint64
	reserve    uint64
	protection int
}

type relocation struct {
	targetSection int
	offset        uint64
	symbolIndex   uint32
	kind          uint32
	addend        int64
}

type parsedObject struct {
	name     string
	file     *elf.File
	sections []*linkedSection
	symbols  []objectSymbol
	symtab   int
	relocs   []relocation
}

type symbolKey struct {
	object int
	index  uint32
}

type symbolDefinition struct {
	object int
	index  uint32
	weak   bool
}

func Link(objects []Object, options Options) (*Image, error) {
	if len(objects) == 0 {
		return nil, errors.New("linker: no input objects")
	}
	if len(objects) > maxArchiveObjects {
		return nil, errors.New("linker: too many input objects")
	}

	pageSize := uint64(memoryPageSize())
	if pageSize == 0 {
		return nil, errors.New("linker: invalid system page size")
	}

	parsed := make([]*parsedObject, len(objects))
	for i, object := range objects {
		if len(object.Data) == 0 {
			return nil, fmt.Errorf("linker: object %q is empty", object.Name)
		}
		item, err := parseObject(object)
		if err != nil {
			return nil, err
		}
		parsed[i] = item
	}

	definitions := make(map[string]symbolDefinition)
	for objectIndex, object := range parsed {
		for symbolIndex, symbol := range object.symbols {
			if symbol.name == "" || symbol.section == uint16(elf.SHN_UNDEF) {
				continue
			}
			if symbol.section != uint16(elf.SHN_ABS) {
				sectionIndex := int(symbol.section)
				if sectionIndex < 0 || sectionIndex >= len(object.sections) || object.sections[sectionIndex] == nil {
					continue
				}
			}
			binding := elf.ST_BIND(symbol.info)
			if binding != elf.STB_GLOBAL && binding != elf.STB_WEAK {
				continue
			}
			candidate := symbolDefinition{
				object: objectIndex,
				index:  uint32(symbolIndex),
				weak:   binding == elf.STB_WEAK,
			}
			current, exists := definitions[symbol.name]
			if !exists {
				definitions[symbol.name] = candidate
				continue
			}
			if !current.weak && !candidate.weak {
				return nil, fmt.Errorf("linker: duplicate strong symbol %q", symbol.name)
			}
			if current.weak && !candidate.weak {
				definitions[symbol.name] = candidate
			}
		}
	}

	var cursor uint64
	for _, object := range parsed {
		for _, section := range object.sections {
			if section == nil {
				continue
			}
			cursor = alignUp(cursor, pageSize)
			alignment := section.section.Addralign
			if alignment > pageSize {
				return nil, fmt.Errorf("linker: section %s requires alignment %d, greater than the supported page alignment %d", section.section.Name, alignment, pageSize)
			}
			section.offset = cursor
			section.reserve = alignUp(maxUint64(section.size, 1), pageSize)
			cursor += section.reserve
			if cursor > maxLinkedImageSize {
				return nil, fmt.Errorf("linker: linked image exceeds the %d-byte size limit", maxLinkedImageSize)
			}

			flags := section.section.Flags
			if flags&elf.SHF_EXECINSTR != 0 && flags&elf.SHF_WRITE != 0 {
				return nil, fmt.Errorf("linker: refusing writable executable section %s", section.section.Name)
			}
			section.protection = memoryRead
			if flags&elf.SHF_EXECINSTR != 0 {
				section.protection |= memoryExecute
			} else if flags&elf.SHF_WRITE != 0 {
				section.protection |= memoryWrite
			}
		}
	}

	gotOffsets := make(map[symbolKey]uint64)
	for objectIndex, object := range parsed {
		for _, relocation := range object.relocs {
			if isGOTRelocation(relocation.kind) {
				key := symbolKey{object: objectIndex, index: relocation.symbolIndex}
				if _, exists := gotOffsets[key]; !exists {
					gotOffsets[key] = uint64(len(gotOffsets)) * 8
				}
			}
		}
	}

	var gotOffset, gotReserve uint64
	if len(gotOffsets) != 0 {
		gotOffset = alignUp(cursor, pageSize)
		gotReserve = alignUp(uint64(len(gotOffsets))*8, pageSize)
		cursor = gotOffset + gotReserve
	}
	totalSize := alignUp(cursor, pageSize)
	if totalSize > maxLinkedImageSize {
		return nil, fmt.Errorf("linker: linked image exceeds the %d-byte size limit", maxLinkedImageSize)
	}
	if totalSize == 0 || totalSize > uint64(math.MaxInt) {
		return nil, errors.New("linker: linked image has an invalid size")
	}

	memory, err := allocateExecutableMemory(int(totalSize))
	if err != nil {
		return nil, err
	}
	fail := func(cause error) (*Image, error) {
		_ = freeExecutableMemory(memory)
		return nil, cause
	}
	base := uintptr(unsafe.Pointer(&memory[0]))

	addressOfSection := func(objectIndex, sectionIndex int) (uintptr, error) {
		if objectIndex < 0 || objectIndex >= len(parsed) {
			return 0, fmt.Errorf("linker: invalid object index %d", objectIndex)
		}
		object := parsed[objectIndex]
		if sectionIndex < 0 || sectionIndex >= len(object.sections) || object.sections[sectionIndex] == nil {
			return 0, fmt.Errorf("linker: symbol references unavailable section %d in %s", sectionIndex, object.name)
		}
		return base + uintptr(object.sections[sectionIndex].offset), nil
	}

	var resolveSymbol func(int, uint32) (uintptr, uint64, error)
	resolveSymbol = func(objectIndex int, symbolIndex uint32) (uintptr, uint64, error) {
		if objectIndex < 0 || objectIndex >= len(parsed) {
			return 0, 0, fmt.Errorf("linker: invalid object index %d", objectIndex)
		}
		object := parsed[objectIndex]
		if uint64(symbolIndex) >= uint64(len(object.symbols)) {
			return 0, 0, fmt.Errorf("linker: symbol index %d is out of range in %s", symbolIndex, object.name)
		}
		symbol := object.symbols[symbolIndex]

		switch symbol.section {
		case uint16(elf.SHN_UNDEF):
			if symbol.name == "" {
				return 0, 0, fmt.Errorf("linker: unnamed undefined symbol in %s", object.name)
			}
			if definition, exists := definitions[symbol.name]; exists {
				address, size, err := resolveSymbol(definition.object, definition.index)
				return address, size, err
			}
			if address, exists := options.Symbols[symbol.name]; exists {
				return address, 0, nil
			}
			if elf.ST_BIND(symbol.info) == elf.STB_WEAK {
				return 0, 0, nil
			}
			return 0, 0, fmt.Errorf("linker: unresolved symbol %q referenced by %s", symbol.name, object.name)
		case uint16(elf.SHN_ABS):
			return uintptr(symbol.value), symbol.size, nil
		case uint16(elf.SHN_COMMON):
			return 0, 0, fmt.Errorf("linker: common symbol %q is not supported", symbol.name)
		}

		sectionIndex := int(symbol.section)
		sectionAddress, err := addressOfSection(objectIndex, sectionIndex)
		if err != nil {
			return 0, 0, err
		}
		section := object.sections[sectionIndex]
		if symbol.value > section.size {
			return 0, 0, fmt.Errorf("linker: symbol %q exceeds section %s", symbol.name, section.section.Name)
		}
		return sectionAddress + uintptr(symbol.value), symbol.size, nil
	}

	for _, object := range parsed {
		for _, section := range object.sections {
			if section == nil || len(section.data) == 0 {
				continue
			}
			start := int(section.offset)
			copy(memory[start:start+len(section.data)], section.data)
		}
	}

	for key, relativeOffset := range gotOffsets {
		address, _, err := resolveSymbol(key.object, key.index)
		if err != nil {
			return fail(err)
		}
		slot := int(gotOffset + relativeOffset)
		binary.LittleEndian.PutUint64(memory[slot:slot+8], uint64(address))
	}

	for objectIndex, object := range parsed {
		for _, relocation := range object.relocs {
			target := object.sections[relocation.targetSection]
			width := relocationWidth(relocation.kind)
			if width == 0 {
				if relocation.kind == rX86_64None {
					continue
				}
				return fail(fmt.Errorf("linker: unsupported x86-64 relocation type %d in %s", relocation.kind, object.name))
			}
			if relocation.offset > target.size || uint64(width) > target.size-relocation.offset {
				return fail(fmt.Errorf("linker: relocation offset is out of bounds in %s:%s", object.name, target.section.Name))
			}

			symbolAddress, _, err := resolveSymbol(objectIndex, relocation.symbolIndex)
			if err != nil {
				return fail(err)
			}
			patchOffset := target.offset + relocation.offset
			place := base + uintptr(patchOffset)
			addend := relocation.addend

			var value int64
			switch relocation.kind {
			case rX86_64_64:
				binary.LittleEndian.PutUint64(memory[int(patchOffset):int(patchOffset)+8], uint64(int64(symbolAddress)+addend))
				continue
			case rX86_64_32:
				value = int64(symbolAddress) + addend
				if value < 0 || uint64(value) > math.MaxUint32 {
					return fail(fmt.Errorf("linker: R_X86_64_32 overflow in %s", object.name))
				}
				binary.LittleEndian.PutUint32(memory[int(patchOffset):int(patchOffset)+4], uint32(value))
				continue
			case rX86_64_32S:
				value = int64(symbolAddress) + addend
				if value < math.MinInt32 || value > math.MaxInt32 {
					return fail(fmt.Errorf("linker: R_X86_64_32S overflow in %s", object.name))
				}
				binary.LittleEndian.PutUint32(memory[int(patchOffset):int(patchOffset)+4], uint32(int32(value)))
				continue
			case rX86_64PC32, rX86_64PLT32:
				value = int64(symbolAddress) + addend - int64(place)
			case rX86_64GOTPCREL, rX86_64GOTPCRELX, rX86_64REXGOTPCRELX:
				key := symbolKey{object: objectIndex, index: relocation.symbolIndex}
				relativeOffset, exists := gotOffsets[key]
				if !exists {
					return fail(fmt.Errorf("linker: missing GOT slot for %s", object.name))
				}
				gotAddress := base + uintptr(gotOffset+relativeOffset)
				value = int64(gotAddress) + addend - int64(place)
			default:
				return fail(fmt.Errorf("linker: unsupported x86-64 relocation type %d in %s", relocation.kind, object.name))
			}
			if value < math.MinInt32 || value > math.MaxInt32 {
				return fail(fmt.Errorf("linker: PC-relative relocation overflow in %s (symbol address is out of range)", object.name))
			}
			binary.LittleEndian.PutUint32(memory[int(patchOffset):int(patchOffset)+4], uint32(int32(value)))
		}
	}

	if gotReserve != 0 {
		if err := protectExecutableMemory(memory[int(gotOffset):int(gotOffset+gotReserve)], memoryRead); err != nil {
			return fail(fmt.Errorf("linker: protect GOT: %w", err))
		}
	}
	for _, object := range parsed {
		for _, section := range object.sections {
			if section == nil {
				continue
			}
			start := int(section.offset)
			end := int(section.offset + section.reserve)
			if err := protectExecutableMemory(memory[start:end], section.protection); err != nil {
				return fail(fmt.Errorf("linker: protect section %s: %w", section.section.Name, err))
			}
		}
	}

	exported := make(map[string]uintptr, len(definitions))
	functions := make(map[string]unsafe.Pointer)
	for name, definition := range definitions {
		address, _, err := resolveSymbol(definition.object, definition.index)
		if err != nil {
			return fail(err)
		}
		exported[name] = address
		symbol := parsed[definition.object].symbols[definition.index]
		if elf.ST_TYPE(symbol.info) == elf.STT_FUNC && symbol.section != uint16(elf.SHN_ABS) {
			section := parsed[definition.object].sections[int(symbol.section)]
			if section != nil {
				functions[name] = unsafe.Add(unsafe.Pointer(&memory[0]), uintptr(section.offset)+uintptr(symbol.value))
			}
		}
	}

	return &Image{memory: memory, symbols: exported, functions: functions}, nil
}

func parseObject(object Object) (*parsedObject, error) {
	name := object.Name
	if name == "" {
		name = "input.o"
	}
	file, err := elf.NewFile(bytes.NewReader(object.Data))
	if err != nil {
		return nil, fmt.Errorf("linker: parse %s: %w", name, err)
	}
	if file.Type != elf.ET_REL {
		return nil, fmt.Errorf("linker: %s is not an ELF relocatable object", name)
	}
	if file.Class != elf.ELFCLASS64 || file.Data != elf.ELFDATA2LSB || file.Machine != elf.EM_X86_64 {
		return nil, fmt.Errorf("%w: %s must be little-endian ELF64 x86-64", ErrUnsupportedTarget, name)
	}

	result := &parsedObject{
		name:     name,
		file:     file,
		sections: make([]*linkedSection, len(file.Sections)),
		symtab:   -1,
	}
	for index, section := range file.Sections {
		if section.Type == elf.SHT_SYMTAB {
			if result.symtab != -1 {
				return nil, fmt.Errorf("linker: %s has multiple symbol tables", name)
			}
			result.symtab = index
		}
		if section.Flags&elf.SHF_ALLOC == 0 || section.Size == 0 {
			continue
		}
		if section.Flags&elf.SHF_TLS != 0 {
			return nil, fmt.Errorf("linker: TLS section %s in %s is not supported", section.Name, name)
		}
		if section.Size > maxObjectDataSize {
			return nil, fmt.Errorf("linker: section %s in %s is too large", section.Name, name)
		}

		var data []byte
		if section.Type != elf.SHT_NOBITS {
			data, err = section.Data()
			if err != nil {
				return nil, fmt.Errorf("linker: read section %s in %s: %w", section.Name, name, err)
			}
			if uint64(len(data)) != section.Size {
				return nil, fmt.Errorf("linker: section %s in %s has inconsistent size", section.Name, name)
			}
		}
		result.sections[index] = &linkedSection{
			index:      index,
			section:    section,
			data:       data,
			size:       section.Size,
			protection: memoryRead,
		}
	}
	if result.symtab == -1 {
		return nil, fmt.Errorf("linker: %s has no static symbol table", name)
	}

	result.symbols, err = parseSymbols(file, result.symtab)
	if err != nil {
		return nil, fmt.Errorf("linker: %s: %w", name, err)
	}
	for _, section := range file.Sections {
		if section.Type != elf.SHT_RELA && section.Type != elf.SHT_REL {
			continue
		}
		targetIndex := int(section.Info)
		if targetIndex < 0 || targetIndex >= len(result.sections) || result.sections[targetIndex] == nil {
			continue
		}
		if int(section.Link) != result.symtab {
			return nil, fmt.Errorf("linker: relocation section %s in %s uses an unsupported symbol table", section.Name, name)
		}
		relocations, err := parseRelocations(section, result.sections[targetIndex])
		if err != nil {
			return nil, fmt.Errorf("linker: parse %s in %s: %w", section.Name, name, err)
		}
		for i := range relocations {
			relocations[i].targetSection = targetIndex
		}
		result.relocs = append(result.relocs, relocations...)
	}
	return result, nil
}

func parseSymbols(file *elf.File, symtabIndex int) ([]objectSymbol, error) {
	symtab := file.Sections[symtabIndex]
	if int(symtab.Link) >= len(file.Sections) {
		return nil, errors.New("symbol table has an invalid string-table link")
	}
	data, err := symtab.Data()
	if err != nil {
		return nil, err
	}
	stringsData, err := file.Sections[symtab.Link].Data()
	if err != nil {
		return nil, err
	}
	entrySize := uint64(24)
	if symtab.Entsize != 0 {
		entrySize = symtab.Entsize
	}
	if entrySize < 24 || uint64(len(data))%entrySize != 0 {
		return nil, errors.New("malformed ELF64 symbol table")
	}

	count := uint64(len(data)) / entrySize
	symbols := make([]objectSymbol, count)
	for i := uint64(0); i < count; i++ {
		offset := i * entrySize
		entry := data[offset : offset+24]
		nameOffset := binary.LittleEndian.Uint32(entry[0:4])
		symbol := objectSymbol{
			info:    entry[4],
			other:   entry[5],
			section: binary.LittleEndian.Uint16(entry[6:8]),
			value:   binary.LittleEndian.Uint64(entry[8:16]),
			size:    binary.LittleEndian.Uint64(entry[16:24]),
		}
		if uint64(nameOffset) >= uint64(len(stringsData)) && nameOffset != 0 {
			return nil, fmt.Errorf("symbol %d has an invalid name offset", i)
		}
		if nameOffset != 0 {
			end := bytes.IndexByte(stringsData[nameOffset:], 0)
			if end < 0 {
				return nil, fmt.Errorf("symbol %d has an unterminated name", i)
			}
			symbol.name = string(stringsData[nameOffset : int(nameOffset)+end])
		}
		symbols[i] = symbol
	}
	return symbols, nil
}

func parseRelocations(section *elf.Section, target *linkedSection) ([]relocation, error) {
	data, err := section.Data()
	if err != nil {
		return nil, err
	}
	entrySize := uint64(24)
	if section.Type == elf.SHT_REL {
		entrySize = 16
	}
	if section.Entsize != 0 {
		entrySize = section.Entsize
	}
	if section.Type == elf.SHT_RELA && entrySize < 24 || section.Type == elf.SHT_REL && entrySize < 16 {
		return nil, errors.New("invalid relocation entry size")
	}
	if uint64(len(data))%entrySize != 0 {
		return nil, errors.New("truncated relocation table")
	}

	result := make([]relocation, 0, uint64(len(data))/entrySize)
	for offset := uint64(0); offset < uint64(len(data)); offset += entrySize {
		entry := data[offset : offset+entrySize]
		rOffset := binary.LittleEndian.Uint64(entry[0:8])
		rInfo := binary.LittleEndian.Uint64(entry[8:16])
		item := relocation{
			offset:      rOffset,
			symbolIndex: uint32(rInfo >> 32),
			kind:        uint32(rInfo),
		}
		if section.Type == elf.SHT_RELA {
			item.addend = int64(binary.LittleEndian.Uint64(entry[16:24]))
		} else {
			width := relocationWidth(item.kind)
			if width == 0 || rOffset > target.size || uint64(width) > target.size-rOffset {
				return nil, fmt.Errorf("cannot read implicit addend for relocation %d", item.kind)
			}
			if rOffset > uint64(len(target.data)) || uint64(width) > uint64(len(target.data))-rOffset {
				return nil, fmt.Errorf("implicit addend for relocation %d targets a section without file data", item.kind)
			}
			addendBytes := target.data[rOffset : rOffset+uint64(width)]
			switch width {
			case 4:
				item.addend = int64(int32(binary.LittleEndian.Uint32(addendBytes)))
			case 8:
				item.addend = int64(binary.LittleEndian.Uint64(addendBytes))
			}
		}
		result = append(result, item)
	}
	return result, nil
}

func relocationWidth(kind uint32) uint64 {
	switch kind {
	case rX86_64None:
		return 0
	case rX86_64_64:
		return 8
	case rX86_64PC32, rX86_64PLT32, rX86_64GOTPCREL,
		rX86_64_32, rX86_64_32S, rX86_64GOTPCRELX, rX86_64REXGOTPCRELX:
		return 4
	default:
		return 0
	}
}

func isGOTRelocation(kind uint32) bool {
	return kind == rX86_64GOTPCREL ||
		kind == rX86_64GOTPCRELX ||
		kind == rX86_64REXGOTPCRELX
}

func alignUp(value, alignment uint64) uint64 {
	if alignment <= 1 {
		return value
	}
	remainder := value % alignment
	if remainder == 0 {
		return value
	}
	return value + alignment - remainder
}

func maxUint64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}
