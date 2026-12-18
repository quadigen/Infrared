package libs

import (
	"os/exec"
	"strings"
	"testing"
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
