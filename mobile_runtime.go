//go:build (android || ios) && cgo

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/Leoj030/go-luau/vm"
)

var mobileRunMu sync.Mutex

func runMobileScriptFile(scriptPath string) (message string) {
	mobileRunMu.Lock()
	defer mobileRunMu.Unlock()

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

	runtimeVM, err := vm.New(vm.WithNativeCodeGen(mobileNativeCodeGenEnabled()))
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
