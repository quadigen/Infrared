//go:build linux && amd64

package libs

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Leoj030/go-luau/vm"
)

func TestFFIABIIntegration(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is required for the FFI integration test")
	}

	dir := t.TempDir()
	header := `#pragma once
#include <stdint.h>
#include <stddef.h>

typedef struct Point {
    int32_t x;
    double y;
} Point;

typedef struct TaggedPoint {
    Point point;
    char name[12];
} TaggedPoint;

enum KeyboardKey {
    KEY_NULL = 0,
    KEY_LEFT = 263,
    KEY_RIGHT = 262,
    KEY_NEXT
};

enum CameraProjection {
    CAMERA_PERSPECTIVE = 0,
    CAMERA_ORTHOGRAPHIC
};

typedef int (*BinaryCallback)(int, int);
typedef int (*CompareCallback)(const void *, const void *);

Point make_point(int32_t x, double y);
Point add_points(Point a, Point b);
Point *shared_point(void);
TaggedPoint echo_tagged(TaggedPoint p);
int call_binary(int a, int b, BinaryCallback callback);
int *create_values(void);
void sort_values(int *values, size_t count, CompareCallback callback);
void free_values(int *values);
int echo_enum(int value);
__int128 add128(__int128 a, __int128 b);
`

	cSource := `#include "fixture.h"
#include <stdlib.h>

static Point shared = {1, 2.5};

Point make_point(int32_t x, double y) {
    Point value = {x, y};
    return value;
}

Point add_points(Point a, Point b) {
    Point value = {a.x + b.x, a.y + b.y};
    return value;
}

Point *shared_point(void) {
    return &shared;
}

TaggedPoint echo_tagged(TaggedPoint value) {
    return value;
}

int call_binary(int a, int b, BinaryCallback callback) {
    return callback(a, b);
}

int *create_values(void) {
    int *values = (int *)malloc(sizeof(int) * 4);
    if (!values) return NULL;
    values[0] = 9;
    values[1] = 2;
    values[2] = 7;
    values[3] = 1;
    return values;
}

void sort_values(int *values, size_t count, CompareCallback callback) {
    qsort(values, count, sizeof(int), callback);
}

void free_values(int *values) {
    free(values);
}

int echo_enum(int value) {
    return value;
}

__int128 add128(__int128 a, __int128 b) {
    return a + b;
}
`

	headerPath := filepath.Join(dir, "fixture.h")
	sourcePath := filepath.Join(dir, "fixture.c")
	libraryPath := filepath.Join(dir, "libfixture.so")

	if err := os.WriteFile(headerPath, []byte(header), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sourcePath, []byte(cSource), 0644); err != nil {
		t.Fatal(err)
	}

	build := exec.Command(clang, "-shared", "-fPIC", "-o", libraryPath, sourcePath, "-I", dir)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build C fixture: %v\n%s", err, output)
	}

	v, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()

	if err := v.Set("require", func(name string) any {
		if name == "@infrared/ffi" {
			return FFILib(v)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	script := fmt.Sprintf(`
local ffi = require("@infrared/ffi")
local native = ffi.loadLib(%q, {
    headers = {"fixture.h"},
    includeDirs = {%q},
})

assert(native.structs.Point.size == 16)
assert(native.KEY_NULL == 0)
assert(native.KEY_LEFT == 263)
assert(native.KEY_RIGHT == 262)
assert(native.KEY_NEXT == 263)
assert(native.CAMERA_PERSPECTIVE == 0)
assert(native.CAMERA_ORTHOGRAPHIC == 1)
assert(native.Constants.KEY_LEFT == native.KEY_LEFT)
assert(native.EnumCount >= 6)
assert(native.echo_enum(native.KEY_LEFT) == 263)

local point = native.make_point(10, 2.5)
assert(point.x == 10 and math.abs(point.y - 2.5) < 0.0001)

local sum = native.add_points(
    {x = 3, y = 1.25},
    {x = 7, y = 2.75}
)
assert(sum.x == 10 and math.abs(sum.y - 4.0) < 0.0001)

-- Packed structs snapshot their values once and can be reused safely.
local packedSource = {x = 12, y = 3.75}
local packedPoint = native.packStruct("Point", packedSource)
packedSource.x = 99
local packedOther = native.packStruct("Point", {x = 1, y = 0.25})
local packedSum = native.add_points(packedPoint, packedOther)
assert(packedSum.x == 13 and math.abs(packedSum.y - 4.0) < 0.0001)

-- Packed handles belong to the library that created them.
local otherLibrary = ffi.loadLib(%q, {
    headers = {"fixture.h"},
    includeDirs = {%q},
})
local otherPacked = otherLibrary.packStruct("Point", {x = 100, y = 100})
local crossLibraryOK = pcall(function()
    native.add_points(packedPoint, otherPacked)
end)
assert(not crossLibraryOK)
assert(otherLibrary.releaseStruct(otherPacked))
otherLibrary.close()

assert(native.releaseStruct(packedPoint))
assert(not native.releaseStruct(packedPoint))
assert(native.releaseStruct(packedOther))

-- Reused FFI scratch must zero omitted struct fields between calls.
local partial = native.add_points({x = 5}, {x = 1, y = 1})
assert(partial.x == 6 and partial.y == 1)

local tagged = native.echo_tagged({
    point = {x = 8, y = 9.5},
    name = "test point",
})
assert(tagged.point.x == 8)
assert(tagged.point.y == 9.5)
assert(tagged.name == "test point")

local shared = native.shared_point()
local before = native.readStruct(shared, "Point")
assert(before.x == 1 and before.y == 2.5)
native.writeStruct(shared, "Point", {x = 50, y = 12.25})
local after = native.readStruct(shared, "Point")
assert(after.x == 50 and after.y == 12.25)

assert(native.call_binary(15, 27, function(a, b)
    return a + b
end) == 42)

local values = native.create_values()
native.sort_values(values, 4, function(left, right)
    return ffi.readInt32(left) - ffi.readInt32(right)
end)
assert(ffi.readInt32(values, 0) == 1)
assert(ffi.readInt32(values, 4) == 2)
assert(ffi.readInt32(values, 8) == 7)
assert(ffi.readInt32(values, 12) == 9)
native.free_values(values)
assert(ffi.releasePointer(values))

assert(native.add128(
    "170141183460469231731687303715884105726",
    "1"
) == "170141183460469231731687303715884105727")

local closedScalar = native.echo_enum
native.close()
local afterCloseOK, afterCloseError = pcall(function()
    closedScalar(1)
end)
assert(not afterCloseOK, "native call unexpectedly succeeded after close")
assert(string.find(tostring(afterCloseError), "closed"), tostring(afterCloseError))
`, libraryPath, dir, libraryPath, dir)

	if err := v.Do(script); err != nil {
		t.Fatalf("execute FFI integration script: %v (runtime=%s/%s)", err, runtime.GOOS, runtime.GOARCH)
	}
}

func TestFFITranspilerStructByValue(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is required for the FFI transpiler integration test")
	}

	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "fixture.c")
	libraryPath := filepath.Join(dir, "libfixture.so")
	cSource := "typedef struct Vec2 { float x; float y; } Vec2;\n" +
		"Vec2 scale_vec2(Vec2 value, float factor) {\n" +
		"    Vec2 result = { value.x * factor, value.y * factor };\n" +
		"    return result;\n" +
		"}\n"
	if err := os.WriteFile(sourcePath, []byte(cSource), 0644); err != nil {
		t.Fatal(err)
	}
	build := exec.Command(clang, "-shared", "-fPIC", "-o", libraryPath, sourcePath)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build C fixture: %v\n%s", err, output)
	}

	v, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()

	if err := v.Set("require", func(name string) any {
		if name == "@infrared/ffi" {
			return FFILib(v)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	source := fmt.Sprintf(
		"struct Vec2\n"+
			"    x: f32\n"+
			"    y: f32 = 2.5\n"+
			"end\n\n"+
			"ffi import native from %q {\n"+
			"    headerSource = [[\n"+
			"        Vec2 scale_vec2(Vec2 value, float factor);\n"+
			"    ]]\n"+
			"}\n\n"+
			"local input = new Vec2 { x = 3 }\n"+
			"assert(input.y == 2.5)\n"+
			"local output = native.scale_vec2(input, 2)\n"+
			"assert(output.x == 6)\n"+
			"assert(output.y == 5)\n"+
			"native.close()\n",
		libraryPath,
	)

	transpiled, err := TranspileFFI(source)
	if err != nil {
		t.Fatalf("transpile FFI struct source: %v", err)
	}
	if err := v.Do(transpiled); err != nil {
		t.Fatalf("execute transpiled FFI struct source: %v\n%s", err, transpiled)
	}
}
