//go:build android && cgo

package main

/*
#include <stdlib.h>

const char* infrared_get_utf(void* env, void* value);
void infrared_release_utf(void* env, void* value, const char* chars);
void* infrared_new_string(void* env, const char* value);
*/
import "C"

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/Leoj030/go-luau/vm"
)

var androidRunMu sync.Mutex

//export Java_com_quadigen_infrared_MainActivity_nativeRun
func Java_com_quadigen_infrared_MainActivity_nativeRun(env unsafe.Pointer, _ unsafe.Pointer, scriptPath unsafe.Pointer) (result unsafe.Pointer) {
	chars := C.infrared_get_utf(env, scriptPath)
	if chars == nil {
		return androidJString(env, "Infrared: script path is empty")
	}
	path := C.GoString(chars)
	C.infrared_release_utf(env, scriptPath, chars)
	return androidJString(env, runAndroidScriptFile(path))
}

func androidJString(env unsafe.Pointer, value string) unsafe.Pointer {
	encoded := C.CString(value)
	defer C.free(unsafe.Pointer(encoded))
	return C.infrared_new_string(env, encoded)
}

func runAndroidScriptFile(scriptPath string) (message string) {
	androidRunMu.Lock()
	defer androidRunMu.Unlock()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	defer func() {
		if recovered := recover(); recovered != nil {
			message = fmt.Sprintf("Infrared panic: %v", recovered)
		}
	}()

	absolute, err := filepath.Abs(scriptPath)
	if err != nil {
		return fmt.Sprintf("Resolve script path: %v", err)
	}
	source, err := os.ReadFile(absolute)
	if err != nil {
		return fmt.Sprintf("Read script: %v", err)
	}

	workingDirectory := filepath.Dir(absolute)
	previousDirectory, err := os.Getwd()
	if err != nil {
		return fmt.Sprintf("Get working directory: %v", err)
	}
	if err := os.Chdir(workingDirectory); err != nil {
		return fmt.Sprintf("Change working directory: %v", err)
	}
	defer func() {
		if err := os.Chdir(previousDirectory); err != nil && message == "" {
			message = fmt.Sprintf("Restore working directory: %v", err)
		}
	}()

	runtimeVM, err := vm.New(vm.WithNativeCodeGen(true))
	if err != nil {
		return fmt.Sprintf("Create Luau VM: %v", err)
	}
	defer runtimeVM.Close()

	modules := os.DirFS(workingDirectory)
	if err := InstallRequireWithFileSystem(runtimeVM, modules, modules); err != nil {
		return fmt.Sprintf("Install Infrared libraries: %v", err)
	}
	runtimeVM.Sandbox()

	bytecode, err := compileRuntimeScript(string(source))
	if err != nil {
		return fmt.Sprintf("Compile Luau: %v", err)
	}
	if err := runSandboxedBytecode(runtimeVM.State(), bytecode, "@"+filepath.Base(absolute)); err != nil {
		return fmt.Sprintf("Run Luau: %v", err)
	}
	return "Execution completed successfully."
}
