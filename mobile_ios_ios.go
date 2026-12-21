//go:build ios && cgo

package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"
)

//export InfraredRunSource
func InfraredRunSource(source *C.char, workingDirectory *C.char) *C.char {
	if source == nil {
		return C.CString("Infrared: source is empty")
	}

	directory := ""
	if workingDirectory != nil {
		directory = C.GoString(workingDirectory)
	}
	if directory == "" {
		directory, _ = os.UserCacheDir()
	}
	if directory == "" {
		return C.CString("Infrared: could not determine an app-writable directory")
	}
	absoluteDirectory, err := filepath.Abs(directory)
	if err != nil {
		return C.CString(fmt.Sprintf("Resolve working directory: %v", err))
	}
	if err := os.MkdirAll(absoluteDirectory, 0o755); err != nil {
		return C.CString(fmt.Sprintf("Create working directory: %v", err))
	}

	file, err := os.CreateTemp(absoluteDirectory, ".infrared-*.luau")
	if err != nil {
		return C.CString(fmt.Sprintf("Create temporary script: %v", err))
	}
	path := file.Name()
	_, writeErr := file.WriteString(C.GoString(source))
	closeErr := file.Close()
	if writeErr != nil {
		_ = os.Remove(path)
		return C.CString(fmt.Sprintf("Write temporary script: %v", writeErr))
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return C.CString(fmt.Sprintf("Close temporary script: %v", closeErr))
	}

	result := runMobileScriptFile(path)
	_ = os.Remove(path)
	return C.CString(result)
}

//export InfraredFreeString
func InfraredFreeString(value *C.char) {
	C.free(unsafe.Pointer(value))
}
