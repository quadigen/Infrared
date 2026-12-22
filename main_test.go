package main

import (
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"testing"
	"testing/fstest"

	"infrared/libs"
	"infrared/linker"

	"github.com/Leoj030/go-luau/vm"
)

func TestBundledAssetModule(t *testing.T) {
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	assets := fstest.MapFS{
		"message.txt":       &fstest.MapFile{Data: []byte("hello from embedded assets")},
		"config/app.json":   &fstest.MapFile{Data: []byte(`{"enabled":true}`)},
		"textures/icon.bin": &fstest.MapFile{Data: []byte{0x00, 0x7f, 0xff}},
	}
	if err := InstallRequireWithAssets(runtime, assets); err != nil {
		t.Fatal(err)
	}

	script := `
local embedded = require("@infrared/embed")

assert(embedded.readText("message.txt") == "hello from embedded assets")
assert(embedded.exists("message.txt"))
assert(not embedded.exists("missing.txt"))

local root = embedded.listDir(".")
assert(#root == 3)
assert(root[1] == "config" and root[2] == "message.txt" and root[3] == "textures")

local config = embedded.readText("config/app.json")
assert(config == '{"enabled":true}')

local raw = embedded.readFile("textures/icon.bin")
assert(type(raw) == "string" and #raw == 3)
assert(string.byte(raw, 1) == 0)
assert(string.byte(raw, 2) == 127)
assert(string.byte(raw, 3) == 255)
`
	if err := runtime.Do(script); err != nil {
		t.Fatal(err)
	}
}

func TestNativeRequireCoexistsWithRegisteredGoModules(t *testing.T) {
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	modules := fstest.MapFS{
		".luaurc": &fstest.MapFile{Data: []byte(`{"aliases":{"lib":"./lib"}}`)},
		"main.luau": &fstest.MapFile{Data: []byte(`
local helper = require("@lib/helper")
local cached = require("./lib/helper")
local embedded = require("@infrared/embed")

assert(helper == cached)
assert(embedded == require("@INFRARED/EMBED"))
assert(helper.add(19, 23) == 42)
assert(embedded.readText("message.txt") == "native require + Go modules")
`)},
		"lib/helper.luau": &fstest.MapFile{Data: []byte(`
return {
	add = function(a, b)
		return a + b
	end,
}
`)},
		"message.txt": &fstest.MapFile{Data: []byte("native require + Go modules")},
	}
	if err := InstallRequireWithFileSystem(runtime, modules, modules); err != nil {
		t.Fatal(err)
	}

	bytecode, err := libs.CompileFFI(string(modules["main.luau"].Data))
	if err != nil {
		t.Fatal(err)
	}
	state := runtime.State()
	if err := state.Load(bytecode, "@main.luau"); err != nil {
		t.Fatal(err)
	}
	if _, err := state.Call(); err != nil {
		t.Fatal(err)
	}
}

func TestBundledNativeObjectCanBeLoadedFromLuau(t *testing.T) {
	if goruntime.GOOS != "linux" || goruntime.GOARCH != "amd64" {
		t.Skip("the in-process native object linker currently supports ELF x86-64 only")
	}

	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}

	dir := t.TempDir()
	source := filepath.Join(dir, "native.c")
	objectPath := filepath.Join(dir, "native.o")
	if err := os.WriteFile(source, []byte("long infrared_add(long a, long b) { return a + b; }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(clang, "-O2", "-fPIC", "-fno-stack-protector", "-c", source, "-o", objectPath)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("clang failed: %v\n%s", err, output)
	}

	objectData, err := os.ReadFile(objectPath)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := linker.Encode([]linker.Object{{Name: "native.o", Data: objectData}})
	if err != nil {
		t.Fatal(err)
	}
	image, err := linker.LinkArchive(archive, linker.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()

	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	if err := InstallRequireWithNativeImage(runtime, nil, nil, image); err != nil {
		t.Fatal(err)
	}
	script := "local ffi = require(\"@infrared/ffi\")\n" +
		"local native = ffi.loadLinked(\"native\", { headerSource = \"enum NativeStatus { NATIVE_READY = 41, NATIVE_DONE }; long infrared_add(long a, long b);\" })\n" +
		"assert(native.infrared_add(19, 23) == 42)\n" +
		"assert(native.NATIVE_READY == 41 and native.NATIVE_DONE == 42)\n" +
		"assert(native.Constants.NATIVE_READY == 41)"
	if err := runtime.Do(script); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultExecutablePath(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "game.luau")
	output, err := defaultExecutablePath(script)
	if err != nil {
		t.Fatal(err)
	}

	name := "game"
	if goruntime.GOOS == "windows" {
		name += ".exe"
	}
	want := filepath.Join(root, "dist", name)
	if output != want {
		t.Fatalf("default executable path = %q, want %q", output, want)
	}
}

func TestTerminalBuiltInReceivesApplicationArguments(t *testing.T) {
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	args := []string{"--name", "Infrared", "--fullscreen=true", "level-one"}
	if err := InstallRequireWithNativeArtifactsAndArgs(runtime, fstest.MapFS{}, nil, nil, nil, nil, args); err != nil {
		t.Fatal(err)
	}

	if err := runtime.Do(`
local terminal = require("@infrared/terminal")
local name, hasName = terminal.getFlag("name")

assert(hasName and name == "Infrared")
assert(terminal.hasFlag("fullscreen"))
assert(terminal.flags().fullscreen == "true")
assert(terminal.positionalArgs()[1] == "level-one")

local crypto = require("@infrared/crypto")
assert(crypto.sha256("abc") == "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")

local process = require("@infrared/process")
assert(type(process.start) == "function")
assert(type(process.startWithOptions) == "function")

local serial = require("@infrared/serial")
assert(type(serial.ports) == "function")
assert(type(serial.openWithOptions) == "function")
`); err != nil {
		t.Fatal(err)
	}
}
