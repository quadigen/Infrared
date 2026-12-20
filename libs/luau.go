package libs

import (
	"errors"
	"fmt"

	"github.com/Leoj030/go-luau/luau"
	"github.com/Leoj030/go-luau/vm"
)

type Luau struct{}

func (Luau) NativeCodeGenSupported() bool {
	return luau.NativeCodeGenSupported()
}

type VM struct {
	vm    *vm.VM
	error string
}

func (v *VM) Run(code string) bool {
	if v.vm == nil {
		v.error = "VM is closed"
		return false
	}

	if err := v.vm.Do(code); err != nil {
		v.error = err.Error()
		return false
	}

	v.error = ""
	return true
}

func (v *VM) Error() string {
	return v.error
}

func (v *VM) NativeCodeGenEnabled() bool {
	return v.vm != nil && v.vm.NativeCodeGenEnabled()
}

func (v *VM) NativeCodeGenStats() map[string]uint64 {
	if v.vm == nil {
		return nil
	}
	stats := v.vm.NativeCodeGenStats()
	return map[string]uint64{
		"compileCalls":               stats.CompileCalls,
		"functionsTotal":             stats.FunctionsTotal,
		"functionsCompiled":          stats.FunctionsCompiled,
		"nativeCodeBytes":            stats.NativeCodeBytes,
		"nativeDataBytes":            stats.NativeDataBytes,
		"compilationTimeNanoseconds": stats.CompilationTimeNanoseconds,
	}
}

func (v *VM) Close() {
	if v.vm != nil {
		v.vm.Close()
		v.vm = nil
	}
}

func (v *VM) SetGlobal(name string, value *vm.Value) error {
	if v.vm == nil {
		return errors.New("VM is closed")
	}

	if value == nil {
		return errors.New("invalid Luau value")
	}

	converted, err := value.Any()
	if err != nil {
		return fmt.Errorf("cannot transfer %s: %w", value.Type(), err)
	}

	return v.vm.Set(name, converted)
}

func (Luau) Compile(code string) ([]byte, error) {
	return luau.Compile(code)
}

func (Luau) New() (*VM, error) {
	govm, err := vm.New(vm.WithNativeCodeGen(true))
	if err != nil {
		return nil, err
	}

	return &VM{vm: govm}, nil
}
