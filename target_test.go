package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestParseBuildTarget(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    buildTarget
		wantErr bool
	}{
		{name: "host alias", input: "host", want: hostBuildTarget()},
		{name: "linux arm64", input: "linux/arm64", want: buildTarget{OS: "linux", Arch: "arm64"}},
		{name: "hyphen separator", input: "windows-amd64", want: buildTarget{OS: "windows", Arch: "amd64"}},
		{name: "Windows ARM64", input: "windows/arm64", want: buildTarget{OS: "windows", Arch: "arm64"}},
		{name: "macOS alias", input: "macos/arm64", want: buildTarget{OS: "darwin", Arch: "arm64"}},
		{name: "macOS x86_64", input: "darwin/amd64", want: buildTarget{OS: "darwin", Arch: "amd64"}},
		{name: "android", input: "android/arm64", want: buildTarget{OS: "android", Arch: "arm64"}},
		{name: "FreeBSD amd64", input: "freebsd/amd64", want: buildTarget{OS: "freebsd", Arch: "amd64"}},
		{name: "FreeBSD ARM64", input: "freebsd-arm64", want: buildTarget{OS: "freebsd", Arch: "arm64"}},
		{name: "unsupported architecture", input: "linux/386", wantErr: true},
		{name: "malformed", input: "windows", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseBuildTarget(test.input)
			if test.wantErr {
				if err == nil {
					t.Fatal("expected target parsing to fail")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("parseBuildTarget(%q) = %#v, want %#v", test.input, got, test.want)
			}
		})
	}
}

func TestBuildTargetExecutableName(t *testing.T) {
	tests := []struct {
		target buildTarget
		input  string
		want   string
	}{
		{target: buildTarget{OS: "linux", Arch: "amd64"}, input: "game", want: "game"},
		{target: buildTarget{OS: "freebsd", Arch: "amd64"}, input: "game", want: "game"},
		{target: buildTarget{OS: "windows", Arch: "amd64"}, input: "game", want: "game.exe"},
		{target: buildTarget{OS: "windows", Arch: "amd64"}, input: "game.exe", want: "game.exe"},
	}
	for _, test := range tests {
		if got := test.target.ExecutableName(test.input); got != test.want {
			t.Fatalf("ExecutableName(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestFindTargetSkiaLibraryUsesRuntimeSidecar(t *testing.T) {
	directory := t.TempDir()
	runtimePath := filepath.Join(directory, "infrared.exe")
	if err := os.WriteFile(runtimePath, []byte("runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	libraryPath := filepath.Join(directory, "libSkiaSharp.dll")
	if err := os.WriteFile(libraryPath, []byte("native library"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INFRARED_SKIASHARP_LIB", "")
	got, err := findTargetSkiaLibrary("", runtimePath, buildTarget{OS: "windows", Arch: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	if got != libraryPath {
		t.Fatalf("sidecar library = %q, want %q", got, libraryPath)
	}
}

func TestFindTargetSkiaLibraryUnavailableOnFreeBSD(t *testing.T) {
	directory := t.TempDir()
	libraryPath := filepath.Join(directory, "libSkiaSharp.so")
	if err := os.WriteFile(libraryPath, []byte("not a real library"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INFRARED_SKIASHARP_LIB", libraryPath)

	got, err := findTargetSkiaLibrary("", "", buildTarget{OS: "freebsd", Arch: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Fatalf("FreeBSD SkiaSharp path = %q, want no bundled library", got)
	}
}

func TestValidateTargetRuntime(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := validateTargetRuntime(executable, hostBuildTarget()); err != nil {
		t.Fatalf("host runtime validation failed: %v", err)
	}

	otherTarget := buildTarget{OS: "windows", Arch: "amd64"}
	if runtime.GOOS == "windows" {
		otherTarget = buildTarget{OS: "linux", Arch: "amd64"}
	}
	if err := validateTargetRuntime(executable, otherTarget); err == nil {
		t.Fatalf("expected %s executable to be rejected as %s", runtime.GOOS, otherTarget)
	}
}

func TestDefaultExecutablePathForTarget(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "game.luau")
	target := buildTarget{OS: "windows", Arch: "amd64"}
	if target.IsHost() {
		target = buildTarget{OS: "linux", Arch: "amd64"}
	}
	got, err := defaultExecutablePathForTarget(script, target)
	if err != nil {
		t.Fatal(err)
	}
	name := "game"
	if target.OS == "windows" {
		name += ".exe"
	}
	want := filepath.Join(root, "dist", target.OS+"-"+target.Arch, name)
	if got != want {
		t.Fatalf("default path = %q, want %q", got, want)
	}

	hostPath, err := defaultExecutablePathForTarget(script, hostBuildTarget())
	if err != nil {
		t.Fatal(err)
	}
	hostName := "game"
	if runtime.GOOS == "windows" {
		hostName += ".exe"
	}
	wantHost := filepath.Join(root, "dist", hostName)
	if hostPath != wantHost {
		t.Fatalf("host default path = %q, want %q", hostPath, wantHost)
	}
}
