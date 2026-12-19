package modulefs

import (
	"bytes"
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestOptimizeLuauModulesAddsOptimizationDirective(t *testing.T) {
	source := []byte("local function f() return 42 end\nreturn f()")
	filesystem := OptimizeLuauModules(fstest.MapFS{
		"main.lua": &fstest.MapFile{Data: source},
	})

	got, err := fs.ReadFile(filesystem, "main.lua")
	if err != nil {
		t.Fatalf("read module: %v", err)
	}
	want := append(append([]byte(nil), optimizeDirective...), source...)
	if !bytes.Equal(got, want) {
		t.Fatalf("optimized source = %q, want %q", got, want)
	}
}

func TestOptimizeLuauModulesPreservesExplicitDirective(t *testing.T) {
	source := []byte("--!optimize 0\nreturn 42")
	filesystem := OptimizeLuauModules(fstest.MapFS{
		"main.luau": &fstest.MapFile{Data: source},
	})

	got, err := fs.ReadFile(filesystem, "main.luau")
	if err != nil {
		t.Fatalf("read module: %v", err)
	}
	if !bytes.HasPrefix(got, optimizeDirective) {
		t.Fatalf("default directive missing: %q", got)
	}
	if !bytes.Contains(got[len(optimizeDirective):], []byte("--!optimize 0")) {
		t.Fatalf("explicit directive was not preserved: %q", got)
	}
}

func TestOptimizeLuauModulesPreservesBOM(t *testing.T) {
	source := []byte{0xef, 0xbb, 0xbf, 'r', 'e', 't', 'u', 'r', 'n', ' ', '1'}
	filesystem := OptimizeLuauModules(fstest.MapFS{
		"main.lua": &fstest.MapFile{Data: source},
	})

	got, err := fs.ReadFile(filesystem, "main.lua")
	if err != nil {
		t.Fatalf("read module: %v", err)
	}
	want := append([]byte{0xef, 0xbb, 0xbf}, optimizeDirective...)
	want = append(want, source[3:]...)
	if !bytes.Equal(got, want) {
		t.Fatalf("BOM source = %v, want %v", got, want)
	}
}

func TestOptimizeLuauModulesLeavesNonSourceFilesUntouched(t *testing.T) {
	data := []byte("{\"alias\":\"./src\"}")
	filesystem := OptimizeLuauModules(fstest.MapFS{
		".luaurc":   &fstest.MapFile{Data: data},
		"asset.txt": &fstest.MapFile{Data: []byte("plain text")},
	})

	for name, want := range map[string][]byte{
		".luaurc":   data,
		"asset.txt": []byte("plain text"),
	} {
		got, err := fs.ReadFile(filesystem, name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("%s changed: got %q, want %q", name, got, want)
		}
	}
}
