package nativebuild

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"infrared/project"
)

func TestParseImportWithCMakeArguments(t *testing.T) {
	source := `local cmake_arguments = {
		"-DSDL_SHARED=ON",
		"-DSDL_STATIC=OFF",
	}
local sdl3 = import("github.com/libsdl-org/SDL", cmake_arguments)
`
	imports, err := ParseImports(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(imports) != 1 {
		t.Fatalf("got %d imports, want 1", len(imports))
	}
	item := imports[0]
	if item.Alias != "sdl3" || item.Source != "github.com/libsdl-org/SDL" {
		t.Fatalf("unexpected import: %#v", item)
	}
	if len(item.CMakeArgs) != 2 || item.CMakeArgs[0] != "-DSDL_SHARED=ON" || item.CMakeArgs[1] != "-DSDL_STATIC=OFF" {
		t.Fatalf("CMake args = %#v", item.CMakeArgs)
	}
}

func TestParseImportWithInlineOptions(t *testing.T) {
	source := `local image = import("https://github.com/example/image", {
	cmake_args = {"-DIMAGE_SHARED=ON"},
	headers = {"image.h"},
	include_dirs = {"include"},
	defines = {"IMAGE_USE_FAST=1"},
	library = "image",
})
`
	imports, err := ParseImports(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(imports) != 1 {
		t.Fatalf("got %d imports", len(imports))
	}
	got := imports[0]
	if got.Library != "image" || len(got.Headers) != 1 || got.Headers[0] != "image.h" ||
		len(got.IncludeDirs) != 1 || got.IncludeDirs[0] != "include" ||
		len(got.Defines) != 1 || got.Defines[0] != "IMAGE_USE_FAST=1" ||
		len(got.CMakeArgs) != 1 || got.CMakeArgs[0] != "-DIMAGE_SHARED=ON" {
		t.Fatalf("unexpected import options: %#v", got)
	}
}

func TestParseImportWithHeaderOnlyOptions(t *testing.T) {
	source := `local nk = import("github.com/example/nuklear", {
		header_only = true,
		language = "c",
		headers = {"nuklear.h"},
		include_dirs = {"include"},
		defines = {"NK_IMPLEMENTATION", "NK_INCLUDE_FIXED_TYPES"},
		link_libraries = {"raylib"},
	})
`
	imports, err := ParseImports(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(imports) != 1 {
		t.Fatalf("got %d imports", len(imports))
	}
	got := imports[0]
	if !got.HeaderOnly || got.Language != "c" || len(got.Headers) != 1 || got.Headers[0] != "nuklear.h" ||
		len(got.IncludeDirs) != 1 || got.IncludeDirs[0] != "include" ||
		len(got.Defines) != 2 || got.Defines[0] != "NK_IMPLEMENTATION" ||
		len(got.LinkLibraries) != 1 || got.LinkLibraries[0] != "raylib" {
		t.Fatalf("unexpected header-only import: %#v", got)
	}
}

func TestParseImportsIgnoresCommentsAndStrings(t *testing.T) {
	source := `local text = "import fake from nope"
-- local fake = import("github.com/fake/fake")
local ok = import("github.com/example/ok")
`
	imports, err := ParseImports(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(imports) != 1 || imports[0].Alias != "ok" {
		t.Fatalf("unexpected imports: %#v", imports)
	}
}

func TestParseImportRequiresLocalBinding(t *testing.T) {
	_, err := ParseImports(`import("github.com/example/lib")`)
	if err == nil || !strings.Contains(err.Error(), "local variable") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRewriteImportEmitsExistingFFITranspilerSyntax(t *testing.T) {
	source := `local native = import("github.com/example/native", { include_dirs = {"relative/include"} })
print(native.add(1, 2))
`
	imports, err := ParseImports(source)
	if err != nil {
		t.Fatal(err)
	}
	rewritten, err := RewriteImports(source, map[string]Artifact{
		"native": {
			Alias: "native", Source: imports[0].Source, LibraryPath: "/tmp/native/libnative.so",
			Headers: []string{"native.h"}, IncludeDirs: []string{"/tmp/native/include"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rewritten, `ffi import native from "@native/native"`) ||
		!strings.Contains(rewritten, `headers = {"native.h"}`) ||
		!strings.Contains(rewritten, `includeDirs = {"/tmp/native/include"}`) {
		t.Fatalf("unexpected rewrite:\n%s", rewritten)
	}
}

func TestBuilderCompilesLocalCMakeLibrary(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "native")
	include := filepath.Join(source, "include")
	if err := os.MkdirAll(include, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "CMakeLists.txt"), []byte(`cmake_minimum_required(VERSION 3.16)
project(native C)
add_library(native SHARED native.c)
target_include_directories(native PUBLIC ${CMAKE_CURRENT_SOURCE_DIR}/include)
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "native.c"), []byte(`#include "native.h"
int native_add(int left, int right) { return left + right; }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(include, "native.h"), []byte("int native_add(int left, int right);\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	config := &project.Config{
		Build: project.BuildConfig{CMake: "cmake", Git: "git", BuildType: "Release"},
		Native: project.NativeConfig{Dependencies: map[string]project.NativeDependency{
			"native": {
				Source: source, Library: "native",
				Headers: []string{"native.h"}, IncludeDirs: []string{"include"},
			},
		}},
	}
	config.Normalize()
	imports := []Import{{Alias: "native", Source: source}}
	artifacts, err := NewBuilder(root, config).BuildImports(imports)
	if err != nil {
		t.Fatal(err)
	}
	artifact, ok := artifacts["native"]
	if !ok {
		t.Fatal("native library was not built")
	}
	if _, err := os.Stat(artifact.LibraryPath); err != nil {
		t.Fatalf("built library %q is missing: %v", artifact.LibraryPath, err)
	}
	if len(artifact.Headers) != 1 || artifact.Headers[0] != "native.h" {
		t.Fatalf("headers = %#v", artifact.Headers)
	}
}
