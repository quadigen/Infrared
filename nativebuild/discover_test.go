package nativebuild

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"infrared/project"
)

func TestDiscoverImportsAcrossProjectModules(t *testing.T) {
	root := t.TempDir()
	for name, source := range map[string]string{
		"src/main.luau":              `local sdl = import("github.com/libsdl-org/SDL")`,
		"src/native.luau":            `local zlib = import("https://github.com/madler/zlib", {"-DZLIB_BUILD_TESTS=OFF"})`,
		"packages/luau/ignored.luau": `local packageNative = import("github.com/example/native")`,
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	imports, err := DiscoverImports(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(imports) != 3 {
		t.Fatalf("got %d imports: %#v", len(imports), imports)
	}
	byName := make(map[string]Import, len(imports))
	for _, item := range imports {
		byName[item.Alias] = item
	}
	if len(byName["zlib"].CMakeArgs) != 1 || byName["sdl"].Source == "" || byName["packageNative"].Source == "" {
		t.Fatalf("unexpected imports: %#v", imports)
	}
}

func TestFindSharedLibraryRecognizesMinGWWindowsName(t *testing.T) {
	root := t.TempDir()
	library := filepath.Join(root, "libsample.dll")
	if err := os.WriteFile(library, []byte("test"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := findSharedLibrary(root, "sample")
	if err != nil {
		t.Fatal(err)
	}
	if got != library {
		t.Fatalf("findSharedLibrary() = %q, want %q", got, library)
	}
}

func TestRewriteFileSystemRewritesNativeImports(t *testing.T) {
	source := fstest.MapFS{
		"module.luau": &fstest.MapFile{Data: []byte(`local native = import("github.com/example/native")`)},
	}
	artifacts := map[string]Artifact{
		"native": {
			Alias: "native", Source: "github.com/example/native", LibraryPath: "/tmp/libnative.so",
			Headers: []string{"native.h"},
		},
	}
	data, err := fs.ReadFile(RewriteFileSystem(source, artifacts), "module.luau")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `ffi import native from "@native/native"`) {
		t.Fatalf("native import was not rewritten: %s", data)
	}
}

func TestBuildImportsAutomaticallyBuildsUnconfiguredLocalCMakeProject(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "native")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "CMakeLists.txt"), []byte(`cmake_minimum_required(VERSION 3.16)
project(automatic C)
add_library(automatic SHARED automatic.c)
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "automatic.c"), []byte("#include \"automatic.h\"\nint automatic_value(void) { return 42; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "automatic.h"), []byte("int automatic_value(void);\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := &project.Config{}
	config.Normalize()
	artifacts, err := NewBuilder(root, config).BuildImports([]Import{{Alias: "automatic", Source: source}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(artifacts["automatic"].LibraryPath); err != nil {
		t.Fatalf("automatic CMake output missing: %v", err)
	}
}
