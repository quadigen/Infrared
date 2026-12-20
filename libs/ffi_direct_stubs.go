package libs

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
)

type directStubDefinition struct {
	name       string
	symbol     string
	result     cType
	arguments  []cType
	resultC    string
	argumentCs []string
}

func directStubCType(valueType cType) (string, bool) {
	switch valueType.kind {
	case cBool:
		return "_Bool", true
	case cInt8:
		return "int8_t", true
	case cUint8:
		return "uint8_t", true
	case cInt16:
		return "int16_t", true
	case cUint16:
		return "uint16_t", true
	case cInt32:
		return "int32_t", true
	case cUint32:
		return "uint32_t", true
	case cInt64:
		return "int64_t", true
	case cUint64:
		return "uint64_t", true
	case cFloat32:
		return "float", true
	case cFloat64:
		return "double", true
	case cVoid:
		return "void", true
	default:
		return "", false
	}
}

func directStubArgumentCode(valueType cType, index int) (string, string, bool) {
	name := fmt.Sprintf("arg%d", index)
	raw := fmt.Sprintf("raw%d", index)
	ok := fmt.Sprintf("ok%d", index)
	var code strings.Builder

	switch valueType.kind {
	case cBool:
		fmt.Fprintf(&code, "if (bridge_typeof(L, %d) != BRIDGE_T_BOOLEAN) return bridge_ffierror(L, \"argument %d must be a boolean\", %d);\n", index+1, index+1, len(fmt.Sprintf("argument %d must be a boolean", index+1)))
		fmt.Fprintf(&code, "_Bool %s = bridge_toboolean(L, %d) != 0;\n", name, index+1)
	case cFloat32, cFloat64:
		fmt.Fprintf(&code, "if (bridge_typeof(L, %d) != BRIDGE_T_NUMBER) return bridge_ffierror(L, \"argument %d must be a number\", %d);\n", index+1, index+1, len(fmt.Sprintf("argument %d must be a number", index+1)))
		fmt.Fprintf(&code, "int %s = 0; double %s = bridge_tonumber(L, %d, &%s); if (!%s) return bridge_ffierror(L, \"invalid numeric argument\", 24);\n", ok, raw, index+1, ok, ok)
		cType, _ := directStubCType(valueType)
		fmt.Fprintf(&code, "%s %s = (%s)%s;\n", cType, name, cType, raw)
	case cInt8, cUint8, cInt16, cUint16, cInt32, cUint32, cInt64, cUint64:
		fmt.Fprintf(&code, "if (bridge_typeof(L, %d) != BRIDGE_T_NUMBER) return bridge_ffierror(L, \"argument %d must be a number\", %d);\n", index+1, index+1, len(fmt.Sprintf("argument %d must be a number", index+1)))
		fmt.Fprintf(&code, "int %s = 0; double %s = bridge_tonumber(L, %d, &%s); if (!%s) return bridge_ffierror(L, \"invalid numeric argument\", 24);\n", ok, raw, index+1, ok, ok)

		var lower, upper, integerType string
		switch valueType.kind {
		case cInt8:
			lower, upper, integerType = "-128.0", "127.0", "int8_t"
		case cUint8:
			lower, upper, integerType = "0.0", "255.0", "uint8_t"
		case cInt16:
			lower, upper, integerType = "-32768.0", "32767.0", "int16_t"
		case cUint16:
			lower, upper, integerType = "0.0", "65535.0", "uint16_t"
		case cInt32:
			lower, upper, integerType = "-2147483648.0", "2147483647.0", "int32_t"
		case cUint32:
			lower, upper, integerType = "0.0", "4294967295.0", "uint32_t"
		case cInt64:
			lower, upper, integerType = "-9223372036854775808.0", "9223372036854775808.0", "int64_t"
		case cUint64:
			lower, upper, integerType = "0.0", "18446744073709551616.0", "uint64_t"
		}
		fmt.Fprintf(&code, "if (%s < %s || %s >= %s || %s != (double)(%s)%s) return bridge_ffierror(L, \"integer argument is out of range or fractional\", 47);\n", raw, lower, raw, upper, raw, integerType, raw)
		fmt.Fprintf(&code, "%s %s = (%s)%s;\n", integerType, name, integerType, raw)
	default:
		return "", "", false
	}
	return code.String(), name, true
}

func buildDirectStubSource(library *FFILibrary, declarations []clangFunction) (string, map[string]string, error) {
	var definitions []directStubDefinition
	for _, declaration := range declarations {
		if declaration.Variadic || len(declaration.ParamTypes) > 8 {
			continue
		}
		resultType, err := resolveLibraryCType(declaration.ReturnType, library.aliases, library.structs, true)
		if err != nil {
			continue
		}
		resultC, ok := directStubCType(resultType)
		if !ok {
			continue
		}
		arguments := make([]cType, len(declaration.ParamTypes))
		argumentCs := make([]string, len(arguments))
		supported := true
		for i, parameter := range declaration.ParamTypes {
			arguments[i], err = resolveLibraryCType(parameter, library.aliases, library.structs, false)
			if err != nil {
				supported = false
				break
			}
			argumentCs[i], ok = directStubCType(arguments[i])
			if !ok {
				supported = false
				break
			}
		}
		if !supported {
			continue
		}
		definitions = append(definitions, directStubDefinition{
			name: declaration.Name, symbol: fmt.Sprintf("infrared_ffi_stub_%d", len(definitions)),
			result: resultType, arguments: arguments, resultC: resultC, argumentCs: argumentCs,
		})
	}
	if len(definitions) == 0 {
		return "", nil, nil
	}

	var source strings.Builder
	source.WriteString(`#include <stdint.h>
#include <stddef.h>
typedef struct lua_State lua_State;
enum { BRIDGE_T_BOOLEAN = 1, BRIDGE_T_NUMBER = 2 };
extern int bridge_gettop(lua_State*);
extern int bridge_typeof(lua_State*, int);
extern double bridge_tonumber(lua_State*, int, int*);
extern int bridge_toboolean(lua_State*, int);
extern int bridge_pushnumber(lua_State*, double);
extern int bridge_pushboolean(lua_State*, int);
extern uintptr_t bridge_getclosurefunction(lua_State*, int);
extern void bridge_releaseclosurefunction(lua_State*, int);
extern int bridge_ffierror(lua_State*, const char*, size_t);

`)

	names := make(map[string]string, len(definitions))
	for i, definition := range definitions {
		functionType := fmt.Sprintf("infrared_fn_%d_t", i)
		args := strings.Join(definition.argumentCs, ", ")
		if args == "" {
			args = "void"
		}
		fmt.Fprintf(&source, "typedef %s (*%s)(%s);\n", definition.resultC, functionType, args)

		fmt.Fprintf(&source, "int %s(lua_State* L) {\n", definition.symbol)
		fmt.Fprintf(&source, "if (bridge_gettop(L) != %d) return bridge_ffierror(L, \"expected %d arguments\", %d);\n", len(definition.arguments), len(definition.arguments), len(fmt.Sprintf("expected %d arguments", len(definition.arguments))))
		argNames := make([]string, len(definition.arguments))
		for argIndex, argumentType := range definition.arguments {
			code, argumentName, supported := directStubArgumentCode(argumentType, argIndex)
			if !supported {
				return "", nil, fmt.Errorf("internal error: unsupported direct stub argument")
			}
			source.WriteString(code)
			argNames[argIndex] = argumentName
		}
		call := fmt.Sprintf("((%s)target)(%s)", functionType, strings.Join(argNames, ", "))
		fmt.Fprintf(&source, "uintptr_t target = bridge_getclosurefunction(L, 1); if (!target) return bridge_ffierror(L, \"native library is closed\", 24);\n")
		if definition.result.kind == cVoid {
			fmt.Fprintf(&source, "%s; bridge_releaseclosurefunction(L, 1); return 0;\n", call)
		} else {
			fmt.Fprintf(&source, "%s result = %s;\n", definition.resultC, call)
			source.WriteString("bridge_releaseclosurefunction(L, 1);\n")
			switch definition.result.kind {
			case cBool:
				source.WriteString("if (bridge_pushboolean(L, result != 0) != 0) return bridge_ffierror(L, \"failed to push native result\", 28);\n")
			default:
				source.WriteString("if (bridge_pushnumber(L, (double)result) != 0) return bridge_ffierror(L, \"failed to push native result\", 28);\n")
			}
			source.WriteString("return 1;\n")
		}
		source.WriteString("}\n\n")
		names[definition.name] = definition.symbol
	}
	return source.String(), names, nil
}

func (library *FFILibrary) compileDirectStubs(declarations []clangFunction) error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return nil
	}
	clangPath := strings.TrimSpace(os.Getenv("INFRARED_CLANG"))
	if clangPath == "" {
		var err error
		clangPath, err = exec.LookPath("clang")
		if err != nil {
			return nil
		}
	}

	source, stubNames, err := buildDirectStubSource(library, declarations)
	if err != nil || len(stubNames) == 0 {
		return err
	}
	directory, err := os.MkdirTemp("", "infrared-ffi-stubs-*")
	if err != nil {
		return err
	}
	sourcePath := filepath.Join(directory, "stubs.c")
	libraryPath := filepath.Join(directory, "libinfrared_ffi_stubs.so")
	if err := os.WriteFile(sourcePath, []byte(source), 0600); err != nil {
		os.RemoveAll(directory)
		return err
	}
	command := exec.Command(clangPath, "-shared", "-fPIC", "-O2", "-o", libraryPath, sourcePath)
	if output, buildErr := command.CombinedOutput(); buildErr != nil {
		os.RemoveAll(directory)
		return fmt.Errorf("compile direct FFI stubs: %w: %s", buildErr, strings.TrimSpace(string(output)))
	}

	handle, err := ffi.LoadLibrary(libraryPath)
	if err != nil {
		os.RemoveAll(directory)
		return fmt.Errorf("load direct FFI stubs: %w", err)
	}
	stubs := make(map[string]unsafe.Pointer, len(stubNames))
	for name, symbolName := range stubNames {
		address, symbolErr := ffi.GetSymbol(handle, symbolName)
		if symbolErr != nil {
			_ = ffi.FreeLibrary(handle)
			os.RemoveAll(directory)
			return fmt.Errorf("resolve direct FFI stub for %s: %w", name, symbolErr)
		}
		stubs[name] = address
	}
	library.directStubHandle = handle
	library.directStubDir = directory
	library.directStubs = stubs
	return nil
}

func (library *FFILibrary) freeDirectStubs() {
	library.mu.Lock()
	handle, directory := library.directStubHandle, library.directStubDir
	library.directStubHandle = nil
	library.directStubDir = ""
	library.directStubs = nil
	library.mu.Unlock()
	if handle != nil {
		_ = ffi.FreeLibrary(handle)
	}
	if directory != "" {
		_ = os.RemoveAll(directory)
	}
}

func (library *FFILibrary) closeDirectContexts() {
	library.mu.Lock()
	contexts := library.directContexts
	library.directContexts = nil
	library.mu.Unlock()

	for _, context := range contexts {
		context.Close()
	}
}
