package nativebuild

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"infrared/project"
)

func TestBuilderCompilesHeaderOnlyImplementation(t *testing.T) {
	if _, err := exec.LookPath("cmake"); err != nil {
		t.Skip("cmake is required for the header-only build test")
	}

	root := t.TempDir()
	source := filepath.Join(root, "single-header")
	include := filepath.Join(source, "include")
	if err := os.MkdirAll(include, 0o755); err != nil {
		t.Fatal(err)
	}
	header := `#pragma once
#ifdef INFRARED_VALUE_IMPLEMENTATION
int infrared_header_value(int value) { return value * 2; }
#else
int infrared_header_value(int value);
#endif
`
	if err := os.WriteFile(filepath.Join(include, "value.h"), []byte(header), 0o644); err != nil {
		t.Fatal(err)
	}

	config := &project.Config{
		Build: project.BuildConfig{CMake: "cmake", BuildType: "Release"},
		Native: project.NativeConfig{Dependencies: map[string]project.NativeDependency{
			"single": {
				Source: source, HeaderOnly: true, Headers: []string{"value.h"},
				IncludeDirs: []string{"include"}, Defines: []string{"INFRARED_VALUE_IMPLEMENTATION"},
			},
		}},
	}
	config.Normalize()

	artifacts, err := NewBuilder(root, config).BuildImports([]Import{{
		Alias: "single", Source: source, HeaderOnly: true, Headers: []string{"value.h"},
		Defines: []string{"INFRARED_VALUE_IMPLEMENTATION"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	artifact := artifacts["single"]
	if _, err := os.Stat(artifact.LibraryPath); err != nil {
		t.Fatalf("generated shared library %q is missing: %v", artifact.LibraryPath, err)
	}
	if !artifact.HeaderOnly || len(artifact.Headers) != 1 || artifact.Headers[0] != "value.h" {
		t.Fatalf("unexpected header-only artifact: %#v", artifact)
	}

	if nm, err := exec.LookPath("nm"); err == nil {
		args := []string{"-g", artifact.LibraryPath}
		switch runtime.GOOS {
		case "linux":
			args = []string{"-D", artifact.LibraryPath}
		case "darwin":
			args = []string{"-gU", artifact.LibraryPath}
		}
		output, err := exec.Command(nm, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("inspect generated library symbols: %v\n%s", err, output)
		}
		if !strings.Contains(string(output), "infrared_header_value") {
			t.Fatalf("generated library does not export infrared_header_value:\n%s", output)
		}
	}
}

func TestHeaderOnlyImportLinksAnotherNativeImport(t *testing.T) {
	if _, err := exec.LookPath("cmake"); err != nil {
		t.Skip("cmake is required for the header-only link test")
	}

	root := t.TempDir()
	dependencySource := filepath.Join(root, "dependency")
	dependencyInclude := filepath.Join(dependencySource, "include")
	if err := os.MkdirAll(dependencyInclude, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dependencySource, "CMakeLists.txt"), []byte(`cmake_minimum_required(VERSION 3.16)
project(dependency C)
add_library(dependency SHARED dependency.c)
set_target_properties(dependency PROPERTIES VERSION 1.0 SOVERSION 1)
target_include_directories(dependency PUBLIC ${CMAKE_CURRENT_SOURCE_DIR}/include)
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dependencyInclude, "dependency.h"), []byte("int dependency_value(void);\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dependencySource, "dependency.c"), []byte("#include \"dependency.h\"\nint dependency_value(void) { return 40; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	bridgeSource := filepath.Join(root, "bridge")
	bridgeInclude := filepath.Join(bridgeSource, "include")
	if err := os.MkdirAll(bridgeInclude, 0o755); err != nil {
		t.Fatal(err)
	}
	bridgeHeader := `#pragma once
#include "dependency.h"
#ifdef INFRARED_BRIDGE_IMPLEMENTATION
int bridge_value(void) { return dependency_value() + 2; }
#else
int bridge_value(void);
#endif
`
	if err := os.WriteFile(filepath.Join(bridgeInclude, "bridge.h"), []byte(bridgeHeader), 0o644); err != nil {
		t.Fatal(err)
	}

	config := &project.Config{
		Build: project.BuildConfig{CMake: "cmake", BuildType: "Release"},
		Native: project.NativeConfig{Dependencies: map[string]project.NativeDependency{
			"dependency": {
				Source: dependencySource, Library: "dependency",
				Headers: []string{"dependency.h"}, IncludeDirs: []string{"include"},
			},
			"bridge": {
				Source: bridgeSource, HeaderOnly: true,
				Headers: []string{"bridge.h"}, IncludeDirs: []string{"include"},
				Defines: []string{"INFRARED_BRIDGE_IMPLEMENTATION"}, LinkLibraries: []string{"dependency"},
			},
		}},
	}
	config.Normalize()

	artifacts, err := NewBuilder(root, config).BuildImports([]Import{
		{Alias: "dependency", Source: dependencySource},
		{
			Alias: "bridge", Source: bridgeSource, HeaderOnly: true,
			Headers: []string{"bridge.h"}, Defines: []string{"INFRARED_BRIDGE_IMPLEMENTATION"},
			LinkLibraries: []string{"dependency"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	bridge := artifacts["bridge"]
	if _, err := os.Stat(bridge.LibraryPath); err != nil {
		t.Fatalf("generated bridge library %q is missing: %v", bridge.LibraryPath, err)
	}
	if len(bridge.IncludeDirs) == 0 || bridge.IncludeDirs[0] != bridgeInclude {
		t.Fatalf("bridge did not inherit the dependency headers: %#v", bridge.IncludeDirs)
	}

	if runtime.GOOS == "linux" {
		dependency := artifacts["dependency"]
		if len(dependency.RuntimeLibraries) != 1 || filepath.Base(dependency.RuntimeLibraries[0]) != "libdependency.so.1" {
			t.Fatalf("dependency SONAME was not staged: %#v", dependency.RuntimeLibraries)
		}
		if ldd, err := exec.LookPath("ldd"); err == nil {
			output, err := exec.Command(ldd, bridge.LibraryPath).CombinedOutput()
			if err != nil {
				t.Fatalf("inspect linked bridge library: %v\n%s", err, output)
			}
			stagedSONAME := filepath.Join(filepath.Dir(dependency.LibraryPath), "libdependency.so.1")
			dependencyLine := strings.SplitN(string(output), "libdependency.so.1 => ", 2)
			resolvedPath := ""
			if len(dependencyLine) == 2 {
				resolvedPath = strings.Fields(strings.SplitN(dependencyLine[1], " (", 2)[0])[0]
			}
			if strings.Contains(string(output), "not found") || filepath.Clean(resolvedPath) != filepath.Clean(stagedSONAME) {
				t.Fatalf("bridge did not resolve dependency from its staged SONAME path %q (resolved %q):\n%s", stagedSONAME, resolvedPath, output)
			}
		}
	}
}
