//go:build linux && amd64

package bundle

import (
	"bytes"
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelfContainedLinuxLauncher(t *testing.T) {
	compiler, err := exec.LookPath("cc")
	if err != nil {
		compiler, err = exec.LookPath("clang")
	}
	if err != nil {
		t.Skip("cc or clang is required for the launcher test")
	}

	directory := t.TempDir()
	libraryPath := filepath.Join(directory, "libinfrared-test.so")
	librarySource := "void infrared_test_symbol(void) {}\n"
	build := exec.Command(compiler, "-shared", "-fPIC", "-Wl,-soname,libinfrared-test.so.7", "-x", "c", "-o", libraryPath, "-")
	build.Stdin = strings.NewReader(librarySource)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fixture shared library: %v\n%s", err, output)
	}

	runtimePath, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(directory, "self-contained-app")
	if err := PackSelfContainedLinux(outputPath, runtimePath, libraryPath); err != nil {
		t.Fatalf("pack self-contained app: %v", err)
	}

	executable, err := elf.Open(outputPath)
	if err != nil {
		t.Fatalf("open launcher ELF: %v", err)
	}
	needed, err := executable.DynString(elf.DT_NEEDED)
	_ = executable.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range needed {
		if strings.Contains(name, "SkiaSharp") || strings.Contains(name, "infrared-test") {
			t.Fatalf("launcher unexpectedly has native runtime dependency %q", name)
		}
	}

	cache := filepath.Join(directory, "cache")
	runChild := func() {
		t.Helper()
		command := exec.Command(outputPath, "-test.run=TestSelfContainedLinuxLauncherChild")
		command.Env = append(os.Environ(),
			"XDG_CACHE_HOME="+cache,
			"INFRARED_SELFCONTAINED_TEST_CHILD=1",
		)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("execute self-contained launcher: %v\n%s", err, output)
		}
	}
	runChild()
	runChild()

	matches, err := filepath.Glob(filepath.Join(cache, "infrared", "native", "*", "libinfrared-test.so.7"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("extracted native library matches = %v, error = %v", matches, err)
	}
	actual, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	expected, err := os.ReadFile(libraryPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, expected) {
		t.Fatal("extracted shared library differs from the bundled library")
	}
}

func TestSelfContainedLinuxLauncherChild(t *testing.T) {
	if os.Getenv("INFRARED_SELFCONTAINED_TEST_CHILD") != "1" {
		return
	}
}
