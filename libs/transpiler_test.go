package libs

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/Leoj030/go-luau/vm"
)

func TestTranspileFFIImport(t *testing.T) {
	source := "ffi import libc from \"libc.so.6\" {\n headers = {\"string.h\"},\n includeDirs = {\"/usr/include\"}\n}\nprint(libc.strlen(\"ok\"))"
	output, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "local libc = require(\"@infrared/ffi\").loadLib(\"libc.so.6\",") {
		t.Fatalf("FFI import was not transpiled:\n%s", output)
	}
	if !strings.Contains(output, "includeDirs") {
		t.Fatalf("options table was not preserved:\n%s", output)
	}
	if _, err := CompileFFI(source); err != nil {
		t.Fatalf("transpiled source did not compile to Luau bytecode: %v", err)
	}
}

func TestTranspileFFIIgnoresStringsAndComments(t *testing.T) {
	source := "local a = \"ffi import fake from 'bad' {}\"\n-- ffi import comment from \"bad\" {}\nlocal b = [[ffi import longString from \"bad\" {}]]"
	output, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	if output != source {
		t.Fatalf("non-code text was changed:\nwant: %s\ngot:  %s", source, output)
	}
}

func TestTranspileFFIRejectsMalformedImport(t *testing.T) {
	_, err := TranspileFFI("ffi import libc from \"libc.so.6\"")
	if err == nil {
		t.Fatal("expected malformed FFI import to fail")
	}
}

func TestTranspileFFIStructs(t *testing.T) {
	source := "struct Vec2\n" +
		"    x: f32\n" +
		"    y: f32 = 0\n" +
		"end\n\n" +
		"ffi import native from \"libnative.so\" {\n" +
		"    headerSource = [[\n" +
		"        Vec2 scale(Vec2 value, float factor);\n" +
		"    ]]\n" +
		"}\n\n" +
		"local input = new Vec2 { x = 4 }\n" +
		"local output = native.scale(input, 2)\n"

	output, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"local Vec2 = {}",
		"function Vec2.new(fields)",
		"Vec2.new({ x = 4 })",
		"generatedStructSource = ",
		"typedef struct Vec2 Vec2;",
		"float x;",
		"float y;",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("transpiled output is missing %q:\n%s", expected, output)
		}
	}
	if _, err := CompileFFI(source); err != nil {
		t.Fatalf("transpiled structs did not compile to Luau bytecode: %v", err)
	}
}

func TestTranspilerStructsIgnoreCommentsAndStrings(t *testing.T) {
	source := "local text = \"struct Fake\"\n-- struct AlsoFake\nlocal value = 1"
	output, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	if output != source {
		t.Fatalf("ordinary Luau changed:\nwant: %s\ngot:  %s", source, output)
	}
}

func TestTranspilerStructRejectsUnsupportedLayouts(t *testing.T) {
	tests := []struct {
		name   string
		source string
	}{
		{
			name:   "unsupported field type",
			source: "struct Bad\n    value: mystery\nend",
		},
		{
			name:   "duplicate field",
			source: "struct Bad\n    value: f32\n    value: i32\nend",
		},
		{
			name:   "missing end",
			source: "struct Bad\n    value: f32",
		},
		{
			name:   "nested by value declared later",
			source: "struct Outer\n    inner: Inner\nend\nstruct Inner\n    value: i32\nend",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := TranspileFFI(test.source); err == nil {
				t.Fatal("expected transpilation to reject invalid struct declaration")
			}
		})
	}
}

func TestGeneratedNestedStructAndArrayLayouts(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is required for generated struct layout tests")
	}

	source := "struct Vec3\n" +
		"    x: f32\n" +
		"    y: f32\n" +
		"    z: f32\n" +
		"end\n\n" +
		"struct Transform\n" +
		"    position: Vec3\n" +
		"    weights: f32[4]\n" +
		"end\n"
	_, _, generated, err := parseTranspilerStructs(source)
	if err != nil {
		t.Fatal(err)
	}

	_, aliases, structs, err := parseHeaderFunctions(map[string]any{
		"generatedStructSource": generated,
		"headerSource":          "Transform identity(void);",
	})
	if err != nil {
		t.Fatalf("parse generated C declarations: %v", err)
	}

	vec3, err := resolveLibraryCType("Vec3", aliases, structs, false)
	if err != nil {
		t.Fatalf("resolve nested struct: %v", err)
	}
	if vec3.descriptor.Size != 12 || vec3.descriptor.Alignment != 4 {
		t.Fatalf("Vec3 layout = size %d align %d, want size 12 align 4", vec3.descriptor.Size, vec3.descriptor.Alignment)
	}

	transform, err := resolveLibraryCType("Transform", aliases, structs, false)
	if err != nil {
		t.Fatalf("resolve struct with nested struct and array: %v", err)
	}
	if transform.descriptor.Size != 28 || transform.descriptor.Alignment != 4 {
		t.Fatalf("Transform layout = size %d align %d, want size 28 align 4", transform.descriptor.Size, transform.descriptor.Alignment)
	}
}

func TestTranspilerEnums(t *testing.T) {
	source := "enum Color\n" +
		"    Red\n" +
		"    Green = 4\n" +
		"    Blue\n" +
		"end\n\n" +
		"struct ColorBox\n" +
		"    selected: Color\n" +
		"    history: Color[2]\n" +
		"end\n\n" +
		"ffi import palette from \"libpalette.so\" {\n" +
		"    headerSource = [[ Color advance_color(Color value); ]]\n" +
		"}\n" +
		"local value = Color.Blue\n" +
		"local box = new ColorBox { selected = value, history = {Color.Red, value} }\n"

	output, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"local Color = {",
		"Red = 0",
		"Green = 4",
		"Blue = 5",
		"typedef enum Color Color;",
		"Color_Green = 4",
		"Color selected;",
		"Color history[2];",
		"ColorBox.new({ selected = value",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("transpiled output is missing %q:\n%s", expected, output)
		}
	}
	if _, err := CompileFFI(source); err != nil {
		t.Fatalf("transpiled enums did not compile to Luau bytecode: %v", err)
	}

	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is required to validate generated enum declarations")
	}
	enums, knownEnums, err := parseTranspilerEnums(source)
	if err != nil {
		t.Fatal(err)
	}
	structs, _, _, err := parseTranspilerStructsWithEnums(source, knownEnums)
	if err != nil {
		t.Fatal(err)
	}
	generated := emitTranspilerCDeclarations(structs, enums)
	_, aliases, records, err := parseHeaderFunctions(map[string]any{
		"generatedStructSource": generated,
		"headerSource":          "Color advance_color(Color value);",
	})
	if err != nil {
		t.Fatalf("Clang rejected generated enum declarations: %v\n%s", err, generated)
	}
	color, err := resolveLibraryCType("Color", aliases, records, false)
	if err != nil {
		t.Fatalf("resolve enum ABI type: %v", err)
	}
	if color.kind != cInt32 {
		t.Fatalf("enum ABI kind = %v, want cInt32", color.kind)
	}
	box, err := resolveLibraryCType("ColorBox", aliases, records, false)
	if err != nil {
		t.Fatalf("resolve struct containing enums: %v", err)
	}
	if box.descriptor.Size != 12 || box.descriptor.Alignment != 4 {
		t.Fatalf("ColorBox layout = size %d align %d, want size 12 align 4",
			box.descriptor.Size, box.descriptor.Alignment)
	}
}

func TestTranspilerEnumRejectsInvalidDeclarations(t *testing.T) {
	tests := []struct {
		name   string
		source string
	}{
		{name: "duplicate value", source: "enum State\n    Ready\n    Ready = 2\nend"},
		{name: "missing end", source: "enum State\n    Ready"},
		{name: "empty enum", source: "enum State\nend"},
		{name: "unknown member", source: "enum State\n    Ready = Missing | 1\nend"},
		{name: "division by zero", source: "enum State\n    Ready = 1 / 0\nend"},
		{name: "invalid shift", source: "enum State\n    Ready = 1 << 64\nend"},
		{name: "integer overflow", source: "enum State\n    Ready = 2147483648\nend"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := TranspileFFI(test.source); err == nil {
				t.Fatal("expected invalid enum declaration to fail")
			}
		})
	}
}

func TestTranspilerDoesNotTreatLocalKeywordNamesAsDeclarations(t *testing.T) {
	source := "local enum = 1\nlocal struct = 2\nprint(enum + struct)"
	output, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	if output != source {
		t.Fatalf("ordinary Luau changed:\nwant: %s\ngot:  %s", source, output)
	}
}

func TestTranspilerEnumExpressions(t *testing.T) {
	source := "enum Permission\n" +
		"    None\n" +
		"    Read = 1 << 0\n" +
		"    Write = 1 << 1\n" +
		"    Execute = 1 << 2\n" +
		"    ReadWrite = Read | Write\n" +
		"    All = (Read | Write | Execute)\n" +
		"    InvertedRead = ~Read\n" +
		"    HighMask = ~0x80000000\n" +
		"end\n"
	output, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"Read = 1",
		"Write = 2",
		"Execute = 4",
		"ReadWrite = 3",
		"All = 7",
		"InvertedRead = -2",
		"HighMask = 2147483647",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("enum expression result %q missing:\n%s", expected, output)
		}
	}
	if _, err := CompileFFI(source); err != nil {
		t.Fatalf("enum expressions did not compile to Luau bytecode: %v", err)
	}
}

func TestTranspilerEnumsIgnoreCommentsAndStrings(t *testing.T) {
	source := "local text = [[\nenum Fake\n    Value\nend\n]]\n" +
		"-- enum AlsoFake\n--     Value\n-- end\n" +
		"local number = 42\n"
	output, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	if output != source {
		t.Fatalf("non-code enum text was changed:\nwant: %s\ngot:  %s", source, output)
	}
}

func TestTranspilerRejectsStructEnumNameCollision(t *testing.T) {
	source := "enum Shared\n    Ready\nend\n" +
		"struct Shared\n    value: i32\nend\n"
	if _, err := TranspileFFI(source); err == nil {
		t.Fatal("expected struct and enum declarations with the same name to fail")
	}
}

func TestTranspilerNullCoalescingAndInterpolation(t *testing.T) {
	source := `
local missing = nil
local present = "kept"
local fallback = missing ?? "default"
local keepPresent = present ?? "backup"
local keepFalse = false ?? true
local nested = (nil ?? "inner") .. "!"
local called = (function() return "call" end)() ?? "other"
local label = $"Hello, {fallback}! {1 + 2} / {keepPresent}"
local onlyExpression = $"{keepFalse}"
local escaped = $"{{braces}}: {{{fallback}}}"
local withMissing = $"value: {missing ?? "none"}"
local coalescesBeforeOr = (nil ?? false) or true
assert(fallback == "default")
assert(keepPresent == "kept")
assert(keepFalse == false)
assert(nested == "inner!")
assert(called == "call")
assert(label == "Hello, default! 3 / kept")
assert(onlyExpression == "false")
assert(escaped == "{braces}: {default}")
assert(withMissing == "value: none")
assert(coalescesBeforeOr == true)
`
	transpiled, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	if err := runtime.Do(transpiled); err != nil {
		t.Fatalf("execute transpiled source: %v\n%s", err, transpiled)
	}
}

func TestTranspilerQOLIgnoresStringsAndComments(t *testing.T) {
	source := `local text = "?? $" .. "still literal"
-- value ?? fallback
local plain = "normal { braces }"
`
	transpiled, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	if transpiled != source {
		t.Fatalf("ordinary Luau changed:\nwant: %s\ngot:  %s", source, transpiled)
	}
}

func TestTranspilerInterpolationSupportsStructShorthand(t *testing.T) {
	source := `struct Point
    x: i32
    y: i32
end
local point = new Point {x = 3, y = 4}
local message = $"point={point.x}"
`
	transpiled, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(transpiled, "tostring(point.x)") {
		t.Fatalf("expression inside interpolation was not transpiled:\n%s", transpiled)
	}
	if _, err := CompileFFI(source); err != nil {
		t.Fatalf("interpolated struct source did not compile: %v", err)
	}
}

func TestTranspilerRejectsMalformedNullCoalescing(t *testing.T) {
	for _, source := range []string{
		"local value = nil ??",
		"local value = ?? nil",
		"local value = nil ??=",
	} {
		if _, err := TranspileFFI(source); err == nil {
			t.Fatalf("expected malformed null-coalescing source to fail: %q", source)
		}
	}
}

func TestTranspilerNullCoalescingPrecedenceAndLaziness(t *testing.T) {
	source := `
local comparison = "a" ?? "b" == "a"
local leftComparison = ("a" == "a") ?? false
local calls = 0
local function fallback()
    calls += 1
    return "fallback"
end
local present = "value" ?? fallback()
assert(comparison == true)
assert(leftComparison == true)
assert(present == "value")
assert(calls == 0)
local missing = nil ?? fallback()
assert(missing == "fallback")
assert(calls == 1)
`
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	transpiled, err := TranspileFFI(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.Do(transpiled); err != nil {
		t.Fatalf("execute precedence/laziness source: %v\n%s", err, transpiled)
	}
}
