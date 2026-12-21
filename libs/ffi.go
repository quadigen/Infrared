package libs

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"infrared/linker"

	"github.com/Leoj030/go-luau/luau"
	"github.com/Leoj030/go-luau/vm"
	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

type FFILibrary struct {
	Name   string
	Path   string
	Loaded bool

	handle            unsafe.Pointer
	ownsHandle        bool
	nativeImage       *linker.Image
	mu                sync.RWMutex
	skipped           []string
	aliases           map[string]string
	structs           map[string]*clangStruct
	packedStructs     map[uint64]packedStruct
	packedStructTypes map[string]reflect.Type
	vm                *vm.VM

	directStubHandle unsafe.Pointer
	directStubDir    string
	directStubs      map[string]unsafe.Pointer
	directContexts   []*luau.CClosureContext
}

type cValueKind uint8

const (
	cVoid cValueKind = iota
	cBool
	cInt8
	cUint8
	cInt16
	cUint16
	cInt32
	cUint32
	cInt64
	cUint64
	cFloat32
	cFloat64
	cPointer
	cCString
	cStruct
	cArray
	cCallback
	cInt128
	cUint128
)

type cType struct {
	name             string
	descriptor       *types.TypeDescriptor
	kind             cValueKind
	signed           bool
	bits             int
	record           *clangStruct
	element          *cType
	arrayLen         int
	pointee          *cType
	callbackArgs     []cType
	callbackReturn   *cType
	callbackVariadic bool
	fields           []cStructField
	vmType           reflect.Type
	vmStructOK       bool
}

var (
	pointerHandleMu           sync.RWMutex
	pointerHandleCounter      atomic.Uint64
	packedStructHandleCounter atomic.Uint64
	pointerHandles            = make(map[uint64]unsafe.Pointer)
)

type nativeFunction struct {
	library     *FFILibrary
	name        string
	address     unsafe.Pointer
	result      cType
	arguments   []cType
	variadic    bool
	cif         types.CallInterface
	prepared    *ffi.PreparedFunction
	fastPlan    *nativeFastPlan
	scratchPool sync.Pool
}

type FFIModule struct {
	vm              *vm.VM
	nativeImage     *linker.Image
	nativeLibraries map[string]string
}

func NewFFIModule(v *vm.VM) *FFIModule {
	return &FFIModule{vm: v}
}

func NewFFIModuleWithImage(v *vm.VM, image *linker.Image) *FFIModule {
	return NewFFIModuleWithNativeLibraries(v, image, nil)
}

func NewFFIModuleWithNativeLibraries(v *vm.VM, image *linker.Image, libraries map[string]string) *FFIModule {
	copy := make(map[string]string, len(libraries))
	for name, path := range libraries {
		copy[name] = path
	}
	return &FFIModule{vm: v, nativeImage: image, nativeLibraries: copy}
}

func FFILib(v *vm.VM) map[string]any {
	return NewFFIModule(v).LuauMembers()
}

// resolveFFILibraryPath prevents iOS applications from loading downloaded or
// extracted native code. Only system libraries and binaries inside the signed
// app's Frameworks directory are eligible on iOS.
func resolveFFILibraryPath(path string) (string, error) {
	if runtime.GOOS != "ios" {
		return path, nil
	}
	if path == "" {
		return "", fmt.Errorf("native library path is empty")
	}
	if strings.HasPrefix(path, "/usr/lib/") || strings.HasPrefix(path, "/System/Library/Frameworks/") {
		return path, nil
	}

	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate iOS app executable: %w", err)
	}
	frameworks := filepath.Join(filepath.Dir(executable), "Frameworks")
	candidate := path
	if strings.HasPrefix(path, "@rpath/") {
		candidate = filepath.Join(frameworks, strings.TrimPrefix(path, "@rpath/"))
	} else if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(frameworks, candidate)
	}

	frameworks, err = filepath.EvalSymlinks(frameworks)
	if err != nil {
		return "", fmt.Errorf("iOS app has no resolvable Frameworks directory: %w", err)
	}
	candidate, err = filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve embedded iOS native library %q: %w", path, err)
	}
	relative, err := filepath.Rel(frameworks, candidate)
	if err != nil || relative == "." || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("iOS only permits native libraries embedded in the signed app Frameworks directory")
	}
	info, err := os.Stat(candidate)
	if err != nil {
		return "", fmt.Errorf("inspect embedded iOS native library: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("iOS native library path must identify a framework binary or dynamic library")
	}
	return candidate, nil
}

func (module *FFIModule) LuauMembers() map[string]any {
	v := module.vm
	return map[string]any{
		"loadLib": func(path string, optionList ...map[string]any) (map[string]any, error) {
			if runtime.GOOS == "ios" {
				return nil, fmt.Errorf("runtime FFI is unavailable on iOS: header parsing requires Clang and native imports must be prepared outside the app")
			}
			logicalPath := path
			if strings.HasPrefix(path, "@native/") {
				alias := strings.TrimPrefix(path, "@native/")
				resolved, ok := module.nativeLibraries[alias]
				if !ok {
					return nil, fmt.Errorf("native library %q has not been built for this application", alias)
				}
				path = resolved
			}

			options := map[string]any{}
			if len(optionList) > 0 && optionList[0] != nil {
				options = optionList[0]
			}

			declarations, aliases, structs, enumConstants, err := parseHeaderWithEnums(options)
			if err != nil {
				return nil, err
			}

			path, err = resolveFFILibraryPath(path)
			if err != nil {
				return nil, err
			}
			handle, err := ffi.LoadLibrary(path)
			if err != nil {
				return nil, fmt.Errorf("load native library %q: %w", path, err)
			}

			library := &FFILibrary{
				Name:       logicalPath,
				Path:       path,
				Loaded:     true,
				handle:     handle,
				ownsHandle: true,
				aliases:    aliases,
				structs:    structs,
				vm:         v,
			}
			if runtime.GOOS != "ios" && os.Getenv("INFRARED_DISABLE_DIRECT_STUBS") != "1" {
				if err := library.compileDirectStubs(declarations); err != nil {
					library.skipped = append(library.skipped, "direct-call stubs: "+err.Error())
				}
			}
			if library.directStubHandle != nil {
				v.AddCloseHook(library.closeDirectContexts)
				v.AddCloseHook(library.freeDirectStubs)
			}

			functions := make(map[string]any)
			rawCStringReturns := make(map[string]bool)
			for _, name := range stringList(options["rawCStringReturns"]) {
				rawCStringReturns[name] = true
			}
			for _, declaration := range declarations {
				symbol, symbolErr := ffi.GetSymbol(handle, declaration.Name)
				if symbolErr != nil {
					continue
				}

				function, bindErr := bindNativeFunction(library, symbol, declaration, rawCStringReturns[declaration.Name])
				if bindErr != nil {
					library.skipped = append(library.skipped, declaration.Name+": "+bindErr.Error())
					continue
				}
				functions[declaration.Name] = function
			}

			if len(functions) == 0 {
				_ = ffi.FreeLibrary(handle)
				return nil, fmt.Errorf("no supported exported functions were found in %q; check the headers and library version", path)
			}

			object := map[string]any{
				"Name":          library.Name,
				"Path":          library.Path,
				"Loaded":        true,
				"FunctionCount": len(functions),
				"Functions":     functions,
				"EnumCount":     len(enumConstants),
				"Constants":     enumConstants,
				"Skipped":       append([]string(nil), library.skipped...),
			}
			reserved := map[string]bool{
				"Name": true, "Path": true, "Loaded": true, "FunctionCount": true,
				"Functions": true, "EnumCount": true, "Constants": true, "Skipped": true,
				"close": true, "isLoaded": true, "structs": true, "readStruct": true, "writeStruct": true, "packStruct": true, "releaseStruct": true,
			}
			for name, function := range functions {
				if !reserved[name] {
					object[name] = function
				}
			}
			for name, value := range enumConstants {
				if !reserved[name] {
					if _, exists := functions[name]; !exists {
						object[name] = value
					}
				}
			}
			object["close"] = func() error {
				return library.close()
			}
			object["isLoaded"] = func() bool {
				library.mu.RLock()
				defer library.mu.RUnlock()
				return library.Loaded
			}
			object["structs"] = library.structMetadata()
			object["readStruct"] = func(pointer *vm.Value, name string) (map[string]any, error) {
				return library.readStruct(pointer, name)
			}
			object["writeStruct"] = func(pointer *vm.Value, name string, values map[string]any) error {
				return library.writeStruct(pointer, name, values)
			}
			object["packStruct"] = func(name string, value *vm.Value) (map[string]any, error) {
				return library.packStruct(name, value)
			}
			object["releaseStruct"] = func(value *vm.Value) (bool, error) {
				return library.releasePackedStruct(value)
			}

			return object, nil
		},
		"loadLinked": func(name string, optionList ...map[string]any) (map[string]any, error) {
			if module.nativeImage == nil {
				return nil, fmt.Errorf("this runtime has no linked native-object image")
			}
			options := map[string]any{}
			if len(optionList) > 0 && optionList[0] != nil {
				options = optionList[0]
			}
			return module.loadLinked(name, options)
		},

		"int8":    taggedValueConstructor("int8"),
		"uint8":   taggedValueConstructor("uint8"),
		"int16":   taggedValueConstructor("int16"),
		"uint16":  taggedValueConstructor("uint16"),
		"int32":   taggedValueConstructor("int32"),
		"uint32":  taggedValueConstructor("uint32"),
		"int64":   taggedValueConstructor("int64"),
		"uint64":  taggedValueConstructor("uint64"),
		"float":   taggedValueConstructor("float"),
		"double":  taggedValueConstructor("double"),
		"pointer": taggedValueConstructor("pointer"),
		"toString": func(value any) (string, error) {
			pointer, _, err := toPointer(value)
			if err != nil {
				return "", err
			}
			return readCString(pointer)
		},
		"releasePointer": func(value *vm.Value) bool {
			return releasePointerVMValue(value)
		},
		"readInt8":   func(pointer *vm.Value, offset ...uint64) (int64, error) { return readSigned(pointer, 1, offset) },
		"readInt16":  func(pointer *vm.Value, offset ...uint64) (int64, error) { return readSigned(pointer, 2, offset) },
		"readInt32":  func(pointer *vm.Value, offset ...uint64) (int64, error) { return readSigned(pointer, 4, offset) },
		"readInt64":  func(pointer *vm.Value, offset ...uint64) (int64, error) { return readSigned(pointer, 8, offset) },
		"readUint8":  func(pointer *vm.Value, offset ...uint64) (uint64, error) { return readUnsigned(pointer, 1, offset) },
		"readUint16": func(pointer *vm.Value, offset ...uint64) (uint64, error) { return readUnsigned(pointer, 2, offset) },
		"readUint32": func(pointer *vm.Value, offset ...uint64) (uint64, error) { return readUnsigned(pointer, 4, offset) },
		"readUint64": func(pointer *vm.Value, offset ...uint64) (uint64, error) { return readUnsigned(pointer, 8, offset) },
		"writeInt8": func(pointer *vm.Value, value int64, offset ...uint64) error {
			return writeSigned(pointer, value, 1, offset)
		},
		"writeInt16": func(pointer *vm.Value, value int64, offset ...uint64) error {
			return writeSigned(pointer, value, 2, offset)
		},
		"writeInt32": func(pointer *vm.Value, value int64, offset ...uint64) error {
			return writeSigned(pointer, value, 4, offset)
		},
		"writeInt64": func(pointer *vm.Value, value int64, offset ...uint64) error {
			return writeSigned(pointer, value, 8, offset)
		},
		"writeUint8": func(pointer *vm.Value, value uint64, offset ...uint64) error {
			return writeUnsigned(pointer, value, 1, offset)
		},
		"writeUint16": func(pointer *vm.Value, value uint64, offset ...uint64) error {
			return writeUnsigned(pointer, value, 2, offset)
		},
		"writeUint32": func(pointer *vm.Value, value uint64, offset ...uint64) error {
			return writeUnsigned(pointer, value, 4, offset)
		},
		"writeUint64": func(pointer *vm.Value, value uint64, offset ...uint64) error {
			return writeUnsigned(pointer, value, 8, offset)
		},
	}
}

func (module *FFIModule) loadLinked(name string, options map[string]any) (map[string]any, error) {
	if runtime.GOOS == "ios" {
		return nil, fmt.Errorf("linked native objects are unavailable on iOS: the in-memory native linker is disabled")
	}
	if name == "" {
		return nil, fmt.Errorf("linked library name is required")
	}

	declarations, aliases, structs, enumConstants, err := parseHeaderWithEnums(options)
	if err != nil {
		return nil, err
	}

	library := &FFILibrary{
		Name:        name,
		Path:        "bundle://native",
		Loaded:      true,
		nativeImage: module.nativeImage,
		aliases:     aliases,
		structs:     structs,
		vm:          module.vm,
	}
	if runtime.GOOS != "ios" && os.Getenv("INFRARED_DISABLE_DIRECT_STUBS") != "1" {
		if err := library.compileDirectStubs(declarations); err != nil {
			library.skipped = append(library.skipped, "direct-call stubs: "+err.Error())
		}
	}
	if library.directStubHandle != nil {
		module.vm.AddCloseHook(library.closeDirectContexts)
		module.vm.AddCloseHook(library.freeDirectStubs)
	}

	rawCStringReturns := make(map[string]bool)
	for _, functionName := range stringList(options["rawCStringReturns"]) {
		rawCStringReturns[functionName] = true
	}

	functions := make(map[string]any)
	for _, declaration := range declarations {
		address, found := module.nativeImage.LookupFunction(declaration.Name)
		if !found {
			library.skipped = append(library.skipped, declaration.Name+": symbol is not present in the linked image")
			continue
		}
		function, bindErr := bindNativeFunction(
			library,
			address,
			declaration,
			rawCStringReturns[declaration.Name],
		)
		if bindErr != nil {
			library.skipped = append(library.skipped, declaration.Name+": "+bindErr.Error())
			continue
		}
		functions[declaration.Name] = function
	}

	if len(functions) == 0 {
		return nil, fmt.Errorf("no declared functions were found in linked native image %q; check exported symbols and headers", name)
	}

	object := map[string]any{
		"Name":          library.Name,
		"Path":          library.Path,
		"Loaded":        true,
		"Native":        true,
		"FunctionCount": len(functions),
		"Functions":     functions,
		"EnumCount":     len(enumConstants),
		"Constants":     enumConstants,
		"Skipped":       append([]string(nil), library.skipped...),
	}
	reserved := map[string]bool{
		"Name": true, "Path": true, "Loaded": true, "Native": true,
		"FunctionCount": true, "Functions": true, "EnumCount": true,
		"Constants": true, "Skipped": true, "close": true,
		"isLoaded": true, "structs": true, "readStruct": true, "writeStruct": true, "packStruct": true, "releaseStruct": true,
	}
	for functionName, function := range functions {
		if !reserved[functionName] {
			object[functionName] = function
		}
	}
	for constantName, value := range enumConstants {
		if !reserved[constantName] {
			if _, exists := functions[constantName]; !exists {
				object[constantName] = value
			}
		}
	}
	object["close"] = func() error {
		return library.close()
	}
	object["isLoaded"] = func() bool {
		library.mu.RLock()
		defer library.mu.RUnlock()
		return library.Loaded
	}
	object["structs"] = library.structMetadata()
	object["readStruct"] = func(pointer *vm.Value, structName string) (map[string]any, error) {
		return library.readStruct(pointer, structName)
	}
	object["writeStruct"] = func(pointer *vm.Value, structName string, values map[string]any) error {
		return library.writeStruct(pointer, structName, values)
	}
	object["packStruct"] = func(structName string, value *vm.Value) (map[string]any, error) {
		return library.packStruct(structName, value)
	}
	object["releaseStruct"] = func(value *vm.Value) (bool, error) {
		return library.releasePackedStruct(value)
	}
	return object, nil
}

func (library *FFILibrary) close() error {
	library.mu.Lock()
	defer library.mu.Unlock()

	if !library.Loaded {
		return nil
	}
	for _, context := range library.directContexts {
		context.Close()
	}
	library.directContexts = nil
	if library.ownsHandle && library.handle != nil {
		if err := ffi.FreeLibrary(library.handle); err != nil {
			return err
		}
	}

	clear(library.packedStructs)
	library.packedStructs = nil
	clear(library.packedStructTypes)
	library.packedStructTypes = nil
	library.Loaded = false
	library.handle = nil
	return nil
}

type nativeCallbackBinding struct {
	pointer unsafe.Pointer
	lastErr error
	mu      sync.Mutex
}

var (
	nativeCallbackMu sync.Mutex
	nativeCallbacks  = make(map[string]*nativeCallbackBinding)
)

func bindNativeFunction(library *FFILibrary, address unsafe.Pointer, declaration clangFunction, rawCStringReturn bool) (any, error) {
	if stub := library.directStubs[declaration.Name]; stub != nil {
		context, err := luau.NewCClosureContext(address)
		if err != nil {
			return nil, fmt.Errorf("create native closure context: %w", err)
		}
		library.directContexts = append(library.directContexts, context)
		return luau.CClosure{Function: stub, Context: context}, nil
	}

	result, err := resolveLibraryCType(declaration.ReturnType, library.aliases, library.structs, true)
	if err != nil {
		return nil, fmt.Errorf("return type %q: %w", declaration.ReturnType, err)
	}
	if rawCStringReturn && result.kind == cCString {
		result.kind = cPointer
	}

	arguments := make([]cType, len(declaration.ParamTypes))
	descriptors := make([]*types.TypeDescriptor, len(declaration.ParamTypes))
	for i, parameter := range declaration.ParamTypes {
		arguments[i], err = resolveLibraryCType(parameter, library.aliases, library.structs, false)
		if err != nil {
			return nil, fmt.Errorf("parameter %d type %q: %w", i+1, parameter, err)
		}
		if arguments[i].kind == cVoid {
			return nil, fmt.Errorf("parameter %d has void type", i+1)
		}
		descriptors[i] = arguments[i].descriptor
	}

	function := &nativeFunction{
		library:   library,
		name:      declaration.Name,
		address:   address,
		result:    result,
		arguments: arguments,
		variadic:  declaration.Variadic,
	}

	if declaration.Variadic {
		err = ffi.PrepareVariadicCallInterface(&function.cif, types.DefaultCall, len(arguments), result.descriptor, descriptors)
	} else {
		err = ffi.PrepareCallInterface(&function.cif, types.DefaultCall, result.descriptor, descriptors)
	}
	if err != nil {
		return nil, fmt.Errorf("prepare call interface: %w", err)
	}
	if !declaration.Variadic {
		function.prepared, err = ffi.PrepareFunction(&function.cif, function.address)
		if err != nil {
			return nil, fmt.Errorf("prepare optimized native call: %w", err)
		}
	}
	function.fastPlan = buildNativeFastPlan(function)

	if function.canCallFromStack() {
		return luau.Func(function.callStack), nil
	}
	return func(args ...*vm.Value) (any, error) {
		return function.call(args)
	}, nil
}

func (function *nativeFunction) call(values []*vm.Value) (any, error) {
	if function.fastPlan != nil {
		return function.callFixed(values)
	}
	return function.callGeneric(values)
}

func (function *nativeFunction) callGeneric(values []*vm.Value) (any, error) {
	library := function.library
	library.mu.RLock()
	defer library.mu.RUnlock()

	if !library.Loaded {
		return nil, fmt.Errorf("library %q has already been closed", library.Path)
	}

	fixedCount := len(function.arguments)
	if len(values) < fixedCount {
		return nil, fmt.Errorf("%s expects at least %d arguments, got %d", function.name, fixedCount, len(values))
	}
	if !function.variadic && len(values) != fixedCount {
		return nil, fmt.Errorf("%s expects %d arguments, got %d", function.name, fixedCount, len(values))
	}

	argTypes := make([]cType, 0, len(values))
	argValues := make([]any, 0, len(values))
	callbacks := make([]*nativeCallbackBinding, 0)

	for i, argumentType := range function.arguments {
		value := values[i]
		if argumentType.kind == cCallback && value != nil && value.Type() == "function" {
			binding, err := function.makeLuaCallback(value, argumentType)
			if err != nil {
				return nil, fmt.Errorf("%s argument %d: %w", function.name, i+1, err)
			}
			callbacks = append(callbacks, binding)
			argTypes = append(argTypes, argumentType)
			argValues = append(argValues, binding)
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
		argTypes = append(argTypes, argumentType)
		argValues = append(argValues, decoded)
	}

	for i := fixedCount; i < len(values); i++ {
		decoded, err := luaValueToGo(values[i])
		if err != nil {
			return nil, fmt.Errorf("%s variadic argument %d: %w", function.name, i+1, err)
		}
		variableType, value, err := inferVariadicType(decoded)
		if err != nil {
			return nil, fmt.Errorf("%s variadic argument %d: %w", function.name, i+1, err)
		}
		argTypes = append(argTypes, variableType)
		argValues = append(argValues, value)
	}

	descriptors := make([]*types.TypeDescriptor, len(argTypes))
	argPointers := make([]unsafe.Pointer, len(argTypes))
	keepers := make([]any, 0, len(argTypes)*2)

	for i, argumentType := range argTypes {
		descriptors[i] = argumentType.descriptor
		if argumentType.kind == cCallback {
			if argValues[i] == nil {
				var slot unsafe.Pointer
				argPointers[i] = unsafe.Pointer(&slot)
				keepers = append(keepers, &slot)
				continue
			}
			binding, ok := argValues[i].(*nativeCallbackBinding)
			if !ok {
				return nil, fmt.Errorf("%s argument %d: expected a Luau callback", function.name, i+1)
			}
			slot := new(unsafe.Pointer)
			*slot = binding.pointer
			argPointers[i] = unsafe.Pointer(slot)
			keepers = append(keepers, slot, binding)
			continue
		}

		pointer, keep, err := makeNativeArgument(argumentType, argValues[i], library.aliases, library.structs)
		if err != nil {
			return nil, fmt.Errorf("%s argument %d: %w", function.name, i+1, err)
		}
		argPointers[i] = pointer
		keepers = append(keepers, keep...)
	}

	cif := &function.cif
	if function.variadic && len(values) > fixedCount {
		cif = &types.CallInterface{}
		if err := ffi.PrepareVariadicCallInterface(cif, types.DefaultCall, fixedCount, function.result.descriptor, descriptors); err != nil {
			return nil, fmt.Errorf("%s: prepare variadic call: %w", function.name, err)
		}
	}

	resultPointer, readResult, err := makeNativeReturn(function.result, library)
	if err != nil {
		return nil, err
	}

	var callErr error
	if !function.variadic && function.prepared != nil {
		callErr = function.prepared.Call(resultPointer, argPointers)
	} else {
		_, callErr = ffi.CallFunction(cif, function.address, resultPointer, argPointers)
	}
	runtime.KeepAlive(keepers)
	if callErr != nil {
		return nil, fmt.Errorf("%s: native call failed: %w", function.name, callErr)
	}

	for _, callback := range callbacks {
		callback.mu.Lock()
		callbackErr := callback.lastErr
		callback.lastErr = nil
		callback.mu.Unlock()
		if callbackErr != nil {
			return nil, fmt.Errorf("%s callback failed: %w", function.name, callbackErr)
		}
	}

	return readResult()
}

func luaValueToGo(value *vm.Value) (any, error) {
	if value == nil || value.IsNil() {
		return nil, nil
	}
	if value.Type() == "function" {
		return value, nil
	}
	return value.Any()
}

func callbackSignatureKey(value *vm.Value, signature cType) string {
	return fmt.Sprintf("%v:%s", value.Ref(), callbackSignatureString(signature))
}

func callbackSignatureString(signature cType) string {
	parts := make([]string, 0, len(signature.callbackArgs)+1)
	if signature.callbackReturn != nil {
		parts = append(parts, signature.callbackReturn.name)
	}
	for _, argument := range signature.callbackArgs {
		parts = append(parts, argument.name)
	}
	return strings.Join(parts, "|")
}

func (function *nativeFunction) makeLuaCallback(value *vm.Value, signature cType) (*nativeCallbackBinding, error) {
	if function.library.vm == nil {
		return nil, fmt.Errorf("Lua callbacks require a VM-bound FFI library")
	}
	if signature.callbackVariadic {
		return nil, fmt.Errorf("variadic C callbacks are not supported")
	}
	if signature.callbackReturn != nil && (signature.callbackReturn.kind == cStruct || signature.callbackReturn.kind == cArray) {
		return nil, fmt.Errorf("callbacks returning aggregates are not supported")
	}

	key := callbackSignatureKey(value, signature)
	nativeCallbackMu.Lock()
	if existing := nativeCallbacks[key]; existing != nil {
		nativeCallbackMu.Unlock()
		return existing, nil
	}
	nativeCallbackMu.Unlock()

	retained, err := value.Retain()
	if err != nil {
		return nil, err
	}

	goArgTypes := make([]reflect.Type, len(signature.callbackArgs))
	for i, argument := range signature.callbackArgs {
		goArgTypes[i], err = callbackGoType(argument)
		if err != nil {
			retained.Release()
			return nil, fmt.Errorf("callback argument %d: %w", i+1, err)
		}
	}

	var goReturnTypes []reflect.Type
	if signature.callbackReturn != nil && signature.callbackReturn.kind != cVoid {
		returnType, typeErr := callbackGoType(*signature.callbackReturn)
		if typeErr != nil {
			retained.Release()
			return nil, fmt.Errorf("callback return: %w", typeErr)
		}
		goReturnTypes = []reflect.Type{returnType}
	}

	goFuncType := reflect.FuncOf(goArgTypes, goReturnTypes, false)
	binding := &nativeCallbackBinding{}
	goFunc := reflect.MakeFunc(goFuncType, func(goArgs []reflect.Value) (results []reflect.Value) {
		defer func() {
			if recovered := recover(); recovered != nil {
				binding.mu.Lock()
				binding.lastErr = fmt.Errorf("panic in Luau callback: %v", recovered)
				binding.mu.Unlock()
				results = callbackZeroResults(goReturnTypes)
			}
		}()

		luaArgs := make([]any, len(goArgs))
		for i, argument := range signature.callbackArgs {
			value, convertErr := callbackArgumentToLua(argument, goArgs[i])
			if convertErr != nil {
				binding.mu.Lock()
				binding.lastErr = convertErr
				binding.mu.Unlock()
				return callbackZeroResults(goReturnTypes)
			}
			luaArgs[i] = value
		}

		callbackResults, callErr := retained.Call(luaArgs...)
		if callErr != nil {
			binding.mu.Lock()
			binding.lastErr = callErr
			binding.mu.Unlock()
			return callbackZeroResults(goReturnTypes)
		}
		defer func() {
			for _, result := range callbackResults {
				result.Release()
			}
		}()

		if len(goReturnTypes) == 0 {
			return nil
		}
		if len(callbackResults) == 0 {
			return callbackZeroResults(goReturnTypes)
		}
		raw, valueErr := callbackResults[0].Any()
		if valueErr != nil {
			binding.mu.Lock()
			binding.lastErr = valueErr
			binding.mu.Unlock()
			return callbackZeroResults(goReturnTypes)
		}
		result, convertErr := callbackResultFromLua(*signature.callbackReturn, raw, goReturnTypes[0])
		if convertErr != nil {
			binding.mu.Lock()
			binding.lastErr = convertErr
			binding.mu.Unlock()
			return callbackZeroResults(goReturnTypes)
		}
		return []reflect.Value{result}
	})

	var callbackPointer uintptr
	var callbackPanic any
	func() {
		defer func() { callbackPanic = recover() }()
		callbackPointer = ffi.NewCallback(goFunc.Interface())
	}()
	if callbackPanic != nil {
		retained.Release()
		return nil, fmt.Errorf("register native callback: %v", callbackPanic)
	}
	binding.pointer = *(*unsafe.Pointer)(unsafe.Pointer(&callbackPointer))

	nativeCallbackMu.Lock()
	if existing := nativeCallbacks[key]; existing != nil {
		nativeCallbackMu.Unlock()
		retained.Release()
		return existing, nil
	}
	nativeCallbacks[key] = binding
	nativeCallbackMu.Unlock()
	return binding, nil
}

func callbackGoType(valueType cType) (reflect.Type, error) {
	switch valueType.kind {
	case cBool:
		return reflect.TypeOf(false), nil
	case cInt8:
		return reflect.TypeOf(int8(0)), nil
	case cUint8:
		return reflect.TypeOf(uint8(0)), nil
	case cInt16:
		return reflect.TypeOf(int16(0)), nil
	case cUint16:
		return reflect.TypeOf(uint16(0)), nil
	case cInt32:
		return reflect.TypeOf(int32(0)), nil
	case cUint32:
		return reflect.TypeOf(uint32(0)), nil
	case cInt64:
		return reflect.TypeOf(int64(0)), nil
	case cUint64:
		return reflect.TypeOf(uint64(0)), nil
	case cFloat32:
		return reflect.TypeOf(float32(0)), nil
	case cFloat64:
		return reflect.TypeOf(float64(0)), nil
	case cPointer, cCString:
		return reflect.TypeOf(unsafe.Pointer(nil)), nil
	default:
		return nil, fmt.Errorf("unsupported callback ABI type %q", valueType.name)
	}
}

func callbackArgumentToLua(valueType cType, value reflect.Value) (any, error) {
	switch valueType.kind {
	case cPointer:
		pointer := unsafe.Pointer(value.Pointer())
		if pointer == nil {
			return nil, nil
		}
		return exposePointerHandle(pointer), nil
	case cCString:
		pointer := unsafe.Pointer(value.Pointer())
		if pointer == nil {
			return nil, nil
		}
		return readCString(pointer)
	default:
		return value.Interface(), nil
	}
}

func callbackResultFromLua(valueType cType, value any, target reflect.Type) (reflect.Value, error) {
	switch valueType.kind {
	case cBool:
		boolean, ok := value.(bool)
		if !ok {
			return reflect.Value{}, fmt.Errorf("callback must return a boolean")
		}
		return reflect.ValueOf(boolean), nil
	case cInt8, cInt16, cInt32, cInt64:
		number, err := toSigned(value, valueType.bits)
		if err != nil {
			return reflect.Value{}, err
		}
		result := reflect.New(target).Elem()
		result.SetInt(number)
		return result, nil
	case cUint8, cUint16, cUint32, cUint64:
		number, err := toUnsigned(value, valueType.bits)
		if err != nil {
			return reflect.Value{}, err
		}
		result := reflect.New(target).Elem()
		result.SetUint(number)
		return result, nil
	case cFloat32, cFloat64:
		number, err := toFloat(value)
		if err != nil {
			return reflect.Value{}, err
		}
		result := reflect.New(target).Elem()
		result.SetFloat(number)
		return result, nil
	case cPointer, cCString:
		pointer, _, err := toPointer(value)
		if err != nil {
			return reflect.Value{}, err
		}
		return reflect.ValueOf(pointer), nil
	default:
		return reflect.Value{}, fmt.Errorf("unsupported callback return type %q", valueType.name)
	}
}

func callbackZeroResults(typesList []reflect.Type) []reflect.Value {
	if len(typesList) == 0 {
		return nil
	}
	return []reflect.Value{reflect.Zero(typesList[0])}
}

func resolveCType(name string, aliases map[string]string, allowVoid bool) (cType, error) {
	original := strings.TrimSpace(name)
	name = cleanCTypeName(original)

	for depth := 0; depth < 16; depth++ {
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

	if strings.Contains(name, "*") || strings.HasSuffix(name, "]") {
		base := strings.TrimSpace(strings.SplitN(name, "*", 2)[0])
		base = cleanCTypeName(base)
		charPointer := base == "char"
		kind := cPointer
		if charPointer {
			kind = cCString
		}
		return cType{
			name:       original,
			descriptor: types.PointerTypeDescriptor,
			kind:       kind,
			bits:       strconv.IntSize,
		}, nil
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

	normalized := strings.Join(strings.Fields(name), " ")
	switch normalized {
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

func cleanCTypeName(name string) string {
	fields := strings.Fields(name)
	filtered := fields[:0]
	for _, field := range fields {
		switch field {
		case "const", "volatile", "restrict", "__restrict", "__restrict__",
			"_Atomic", "__nullable", "_Nonnull", "_Nullable", "__ptr64":
			continue
		}
		filtered = append(filtered, field)
	}
	return strings.Join(filtered, " ")
}

func platformLongType(original string, signed bool) cType {
	if strconv.IntSize == 64 && runtime.GOOS != "windows" {
		if signed {
			return cType{name: original, descriptor: types.SInt64TypeDescriptor, kind: cInt64, signed: true, bits: 64}
		}
		return cType{name: original, descriptor: types.UInt64TypeDescriptor, kind: cUint64, bits: 64}
	}
	if signed {
		return cType{name: original, descriptor: types.SInt32TypeDescriptor, kind: cInt32, signed: true, bits: 32}
	}
	return cType{name: original, descriptor: types.UInt32TypeDescriptor, kind: cUint32, bits: 32}
}

func makeNativeArgument(valueType cType, value any, aliases map[string]string, structs map[string]*clangStruct) (unsafe.Pointer, []any, error) {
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
		slot := new(uint8)
		if boolean {
			*slot = 1
		}
		return unsafe.Pointer(slot), []any{slot}, nil
	case cInt8:
		number, err := toSigned(value, 8)
		if err != nil {
			return nil, nil, err
		}
		slot := new(int8)
		*slot = int8(number)
		return unsafe.Pointer(slot), []any{slot}, nil
	case cUint8:
		number, err := toUnsigned(value, 8)
		if err != nil {
			return nil, nil, err
		}
		slot := new(uint8)
		*slot = uint8(number)
		return unsafe.Pointer(slot), []any{slot}, nil
	case cInt16:
		number, err := toSigned(value, 16)
		if err != nil {
			return nil, nil, err
		}
		slot := new(int16)
		*slot = int16(number)
		return unsafe.Pointer(slot), []any{slot}, nil
	case cUint16:
		number, err := toUnsigned(value, 16)
		if err != nil {
			return nil, nil, err
		}
		slot := new(uint16)
		*slot = uint16(number)
		return unsafe.Pointer(slot), []any{slot}, nil
	case cInt32:
		number, err := toSigned(value, 32)
		if err != nil {
			return nil, nil, err
		}
		slot := new(int32)
		*slot = int32(number)
		return unsafe.Pointer(slot), []any{slot}, nil
	case cUint32:
		number, err := toUnsigned(value, 32)
		if err != nil {
			return nil, nil, err
		}
		slot := new(uint32)
		*slot = uint32(number)
		return unsafe.Pointer(slot), []any{slot}, nil
	case cInt64:
		number, err := toSigned(value, 64)
		if err != nil {
			return nil, nil, err
		}
		slot := new(int64)
		*slot = number
		return unsafe.Pointer(slot), []any{slot}, nil
	case cUint64:
		number, err := toUnsigned(value, 64)
		if err != nil {
			return nil, nil, err
		}
		slot := new(uint64)
		*slot = number
		return unsafe.Pointer(slot), []any{slot}, nil
	case cFloat32:
		number, err := toFloat(value)
		if err != nil {
			return nil, nil, err
		}
		slot := new(float32)
		*slot = float32(number)
		return unsafe.Pointer(slot), []any{slot}, nil
	case cFloat64:
		number, err := toFloat(value)
		if err != nil {
			return nil, nil, err
		}
		slot := new(float64)
		*slot = number
		return unsafe.Pointer(slot), []any{slot}, nil
	case cCString:
		if pointer, keepers, err := toPointerHandleOnly(value); err == nil {
			slot := new(unsafe.Pointer)
			*slot = pointer
			return unsafe.Pointer(slot), append(keepers, slot), nil
		}
		var data []byte
		switch text := value.(type) {
		case string:
			if strings.IndexByte(text, 0) >= 0 {
				return nil, nil, fmt.Errorf("C strings cannot contain NUL bytes")
			}
			data = append([]byte(text), 0)
		case []byte:
			data = append(append([]byte(nil), text...), 0)
		default:
			return nil, nil, fmt.Errorf("expected a string or FFI pointer for C char*")
		}
		slot := new(unsafe.Pointer)
		*slot = unsafe.Pointer(&data[0])
		return unsafe.Pointer(slot), []any{slot, data}, nil
	case cPointer:
		pointer, keepers, err := toPointer(value)
		if err != nil {
			return nil, nil, err
		}
		slot := new(unsafe.Pointer)
		*slot = pointer
		return unsafe.Pointer(slot), append(keepers, slot), nil
	case cStruct:
		data, keepers, err := marshalCStruct(valueType.record, value, aliases, structs)
		if err != nil {
			return nil, nil, err
		}
		if len(data) == 0 {
			return nil, nil, fmt.Errorf("cannot pass an empty struct by value")
		}
		return unsafe.Pointer(&data[0]), append(keepers, data), nil
	case cArray:
		data, keepers, err := marshalCArray(valueType, value, aliases, structs)
		if err != nil {
			return nil, nil, err
		}
		if len(data) == 0 {
			return nil, nil, fmt.Errorf("cannot pass an empty array by value")
		}
		return unsafe.Pointer(&data[0]), append(keepers, data), nil
	case cInt128, cUint128:
		data, err := encode128(value, valueType.kind == cInt128)
		if err != nil {
			return nil, nil, err
		}
		return unsafe.Pointer(&data[0]), []any{data}, nil
	default:
		return nil, nil, fmt.Errorf("unsupported argument type %q", valueType.name)
	}
}

func makeNativeReturn(valueType cType, library *FFILibrary) (unsafe.Pointer, func() (any, error), error) {
	switch valueType.kind {
	case cVoid:
		return nil, func() (any, error) { return nil, nil }, nil
	case cBool:
		result := new(uint8)
		return unsafe.Pointer(result), func() (any, error) { return *result != 0, nil }, nil
	case cInt8:
		result := new(int8)
		return unsafe.Pointer(result), func() (any, error) { return int64(*result), nil }, nil
	case cUint8:
		result := new(uint8)
		return unsafe.Pointer(result), func() (any, error) { return uint64(*result), nil }, nil
	case cInt16:
		result := new(int16)
		return unsafe.Pointer(result), func() (any, error) { return int64(*result), nil }, nil
	case cUint16:
		result := new(uint16)
		return unsafe.Pointer(result), func() (any, error) { return uint64(*result), nil }, nil
	case cInt32:
		result := new(int32)
		return unsafe.Pointer(result), func() (any, error) { return int64(*result), nil }, nil
	case cUint32:
		result := new(uint32)
		return unsafe.Pointer(result), func() (any, error) { return uint64(*result), nil }, nil
	case cInt64:
		result := new(int64)
		return unsafe.Pointer(result), func() (any, error) { return *result, nil }, nil
	case cUint64:
		result := new(uint64)
		return unsafe.Pointer(result), func() (any, error) { return *result, nil }, nil
	case cFloat32:
		result := new(float32)
		return unsafe.Pointer(result), func() (any, error) { return float64(*result), nil }, nil
	case cFloat64:
		result := new(float64)
		return unsafe.Pointer(result), func() (any, error) { return *result, nil }, nil
	case cCString:
		result := new(unsafe.Pointer)
		return unsafe.Pointer(result), func() (any, error) {
			if *result == nil {
				return nil, nil
			}
			return readCString(*result)
		}, nil
	case cPointer:
		result := new(unsafe.Pointer)
		return unsafe.Pointer(result), func() (any, error) {
			if *result == nil {
				return nil, nil
			}
			return exposePointerHandle(*result), nil
		}, nil
	case cStruct:
		if valueType.descriptor.Size == 0 {
			return nil, nil, fmt.Errorf("invalid zero-sized struct result")
		}
		data := make([]byte, valueType.descriptor.Size)
		return unsafe.Pointer(&data[0]), func() (any, error) {
			return unmarshalCStruct(valueType.record, data, library.aliases, library.structs)
		}, nil
	case cArray:
		if valueType.descriptor.Size == 0 {
			return nil, nil, fmt.Errorf("invalid zero-sized array result")
		}
		data := make([]byte, valueType.descriptor.Size)
		return unsafe.Pointer(&data[0]), func() (any, error) {
			return unmarshalCArray(valueType, data, library.aliases, library.structs)
		}, nil
	case cInt128, cUint128:
		data := make([]byte, 16)
		return unsafe.Pointer(&data[0]), func() (any, error) { return decode128(data, valueType.kind == cInt128), nil }, nil
	default:
		return nil, nil, fmt.Errorf("unsupported return type %q", valueType.name)
	}
}

func readCString(pointer unsafe.Pointer) (string, error) {
	const maxCStringBytes = 16 << 20
	if pointer == nil {
		return "", nil
	}
	bytes := unsafe.Slice((*byte)(pointer), maxCStringBytes)
	for i, value := range bytes {
		if value == 0 {
			return string(bytes[:i]), nil
		}
	}
	return "", fmt.Errorf("native string exceeded the %d-byte safety limit or was not NUL-terminated", maxCStringBytes)
}

const pointerHandleKey = "__infrared_ffi_pointer"

func exposePointerHandle(pointer unsafe.Pointer) map[string]any {
	id := pointerHandleCounter.Add(1)
	pointerHandleMu.Lock()
	pointerHandles[id] = pointer
	pointerHandleMu.Unlock()

	return map[string]any{
		pointerHandleKey: id,
	}
}

func lookupPointerHandle(value any) (unsafe.Pointer, bool, error) {
	descriptor, ok := value.(map[string]any)
	if !ok {
		return nil, false, nil
	}
	rawID, exists := descriptor[pointerHandleKey]
	if !exists {
		return nil, false, nil
	}
	id, err := toUnsigned(rawID, 64)
	if err != nil || id == 0 {
		return nil, true, fmt.Errorf("invalid FFI pointer handle")
	}
	pointerHandleMu.RLock()
	pointer, exists := pointerHandles[id]
	pointerHandleMu.RUnlock()
	if !exists {
		return nil, true, fmt.Errorf("FFI pointer handle has been released")
	}
	return pointer, true, nil
}

func releasePointerID(id uint64) bool {
	pointerHandleMu.Lock()
	defer pointerHandleMu.Unlock()
	if _, exists := pointerHandles[id]; !exists {
		return false
	}
	delete(pointerHandles, id)
	return true
}

func releasePointerValue(value any) bool {
	_, found, err := lookupPointerHandle(value)
	if !found || err != nil {
		return false
	}
	descriptor := value.(map[string]any)
	id, err := toUnsigned(descriptor[pointerHandleKey], 64)
	if err != nil {
		return false
	}
	return releasePointerID(id)
}

func toPointerHandleOnly(value any) (unsafe.Pointer, []any, error) {
	pointer, found, err := lookupPointerHandle(value)
	if !found {
		return nil, nil, fmt.Errorf("not an FFI pointer handle")
	}
	return pointer, nil, err
}

func toPointer(value any) (unsafe.Pointer, []any, error) {
	if unwrapped, tag, err := unwrapTaggedValue(value); err != nil {
		return nil, nil, err
	} else if tag != nil {
		value = unwrapped
	}

	if pointer, found, err := lookupPointerHandle(value); found || err != nil {
		return pointer, nil, err
	}

	if value == nil {
		return nil, nil, nil
	}

	switch pointer := value.(type) {
	case []byte:
		buffer := append([]byte(nil), pointer...)
		if len(buffer) == 0 {
			buffer = []byte{0}
		}
		return unsafe.Pointer(&buffer[0]), []any{buffer}, nil
	default:
		return nil, nil, fmt.Errorf("expected nil, an opaque FFI pointer handle, or a byte buffer; got %T", value)
	}
}

func toFloat(value any) (float64, error) {
	switch number := value.(type) {
	case float64:
		return number, nil
	case float32:
		return float64(number), nil
	case int:
		return float64(number), nil
	case int32:
		return float64(number), nil
	case int64:
		return float64(number), nil
	case uint32:
		return float64(number), nil
	case uint64:
		return float64(number), nil
	default:
		return 0, fmt.Errorf("expected a number, got %T", value)
	}
}

func toSigned(value any, bits int) (int64, error) {
	number, err := toFloat(value)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(number) || math.IsInf(number, 0) || math.Trunc(number) != number {
		return 0, fmt.Errorf("expected a whole number")
	}
	limit := math.Ldexp(1, bits-1)
	if number < -limit || number >= limit {
		return 0, fmt.Errorf("number %v is outside the range of int%d", number, bits)
	}
	return int64(number), nil
}

func toUnsigned(value any, bits int) (uint64, error) {
	number, err := toFloat(value)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(number) || math.IsInf(number, 0) || math.Trunc(number) != number || number < 0 {
		return 0, fmt.Errorf("expected a non-negative whole number")
	}
	limit := math.Ldexp(1, bits)
	if number >= limit {
		return 0, fmt.Errorf("number %v is outside the range of uint%d", number, bits)
	}
	return uint64(number), nil
}

func taggedValueConstructor(kind string) func(any) map[string]any {
	return func(value any) map[string]any {
		return map[string]any{
			"__infrared_ffi_type": kind,
			"value":               value,
		}
	}
}

func unwrapTaggedValue(value any) (any, *string, error) {
	descriptor, ok := value.(map[string]any)
	if !ok {
		return value, nil, nil
	}
	kind, ok := descriptor["__infrared_ffi_type"].(string)
	if !ok {
		return value, nil, nil
	}
	inner, exists := descriptor["value"]
	if !exists {
		return nil, nil, fmt.Errorf("typed FFI value is missing its value field")
	}
	return inner, &kind, nil
}

func inferVariadicType(value any) (cType, any, error) {
	unwrapped, tag, err := unwrapTaggedValue(value)
	if err != nil {
		return cType{}, nil, err
	}

	if tag != nil {
		typ, err := variadicTypeByName(*tag)
		return typ, unwrapped, err
	}

	switch typed := unwrapped.(type) {
	case string:
		typ, _ := resolveCType("char *", nil, false)
		return typ, typed, nil
	case bool:
		typ, _ := resolveCType("int", nil, false)
		if typed {
			return typ, int64(1), nil
		}
		return typ, int64(0), nil
	case float64, float32, int, int32, int64, uint32, uint64:
		typ, _ := resolveCType("double", nil, false)
		return typ, unwrapped, nil
	case nil:
		typ, _ := resolveCType("void *", nil, false)
		return typ, nil, nil
	default:
		return cType{}, nil, fmt.Errorf("cannot infer a C vararg type from %T; use an ffi type constructor", unwrapped)
	}
}

func variadicTypeByName(name string) (cType, error) {
	switch name {
	case "int8", "uint8", "int16", "uint16", "int32":
		// C default argument promotions promote these values to int.
		return resolveCType("int", nil, false)
	case "uint32":
		return resolveCType("unsigned int", nil, false)
	case "int64":
		return resolveCType("long long", nil, false)
	case "uint64":
		return resolveCType("unsigned long long", nil, false)
	case "float":
		// float is promoted to double in a variadic call.
		return resolveCType("double", nil, false)
	case "double":
		return resolveCType("double", nil, false)
	case "pointer":
		return resolveCType("void *", nil, false)
	default:
		return cType{}, fmt.Errorf("unknown FFI type constructor %q", name)
	}
}
