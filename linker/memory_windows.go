//go:build windows && (amd64 || arm64)

package linker

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	memoryRead    = 1
	memoryWrite   = 2
	memoryExecute = 4
)

func memoryPageSize() int {
	return windows.Getpagesize()
}

//go:nocheckptr
func allocateExecutableMemory(size int) ([]byte, error) {
	if size <= 0 {
		return nil, fmt.Errorf("linker: invalid allocation size %d", size)
	}

	address, err := windows.VirtualAlloc(
		0,
		uintptr(size),
		windows.MEM_COMMIT|windows.MEM_RESERVE,
		windows.PAGE_READWRITE,
	)
	if err != nil {
		return nil, fmt.Errorf("linker: VirtualAlloc: %w", err)
	}
	if address == 0 {
		return nil, fmt.Errorf("linker: VirtualAlloc returned a null address")
	}

	return unsafe.Slice((*byte)(unsafe.Pointer(address)), size), nil
}

func protectExecutableMemory(memory []byte, protection int) error {
	if len(memory) == 0 {
		return nil
	}

	var nativeProtection uint32
	switch protection {
	case memoryRead:
		nativeProtection = windows.PAGE_READONLY
	case memoryRead | memoryWrite:
		nativeProtection = windows.PAGE_READWRITE
	case memoryRead | memoryExecute:
		nativeProtection = windows.PAGE_EXECUTE_READ
	case memoryExecute:
		nativeProtection = windows.PAGE_EXECUTE
	default:
		return fmt.Errorf("linker: unsupported or writable-executable Windows page protection %#x", protection)
	}

	address := uintptr(unsafe.Pointer(&memory[0]))
	var oldProtection uint32
	if err := windows.VirtualProtect(address, uintptr(len(memory)), nativeProtection, &oldProtection); err != nil {
		return fmt.Errorf("linker: VirtualProtect: %w", err)
	}
	return nil
}

func freeExecutableMemory(memory []byte) error {
	if len(memory) == 0 {
		return nil
	}
	address := uintptr(unsafe.Pointer(&memory[0]))
	if err := windows.VirtualFree(address, 0, windows.MEM_RELEASE); err != nil {
		return fmt.Errorf("linker: VirtualFree: %w", err)
	}
	return nil
}
