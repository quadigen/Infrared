package bundle

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestPackAndOpenExecutable(t *testing.T) {
	dir := t.TempDir()
	host := filepath.Join(dir, "infrared-host")
	output := filepath.Join(dir, "game")

	if err := os.WriteFile(host, []byte("native host executable"), 0755); err != nil {
		t.Fatal(err)
	}

	input := Input{
		NativeCode: []byte{0x90, 0x90, 0xc3},
		Runtime:    []byte{0x01, 0x02, 0x03, 0x04},
		Assets: []Asset{
			{Name: "config/settings.json", Data: []byte(`{"quality":"high"}`)},
			{Name: "text/greeting.txt", Data: []byte("Hello from the bundle")},
		},
	}
	if err := PackExecutable(host, output, input); err != nil {
		t.Fatal(err)
	}

	executable, err := Open(output)
	if err != nil {
		t.Fatal(err)
	}
	defer executable.Close()

	if executable.HostSize != int64(len("native host executable")) {
		t.Fatalf("host size = %d", executable.HostSize)
	}
	if !bytes.Equal(executable.NativeCode, input.NativeCode) {
		t.Fatalf("native section = %v, want %v", executable.NativeCode, input.NativeCode)
	}
	if !bytes.Equal(executable.Runtime, input.Runtime) {
		t.Fatalf("runtime section = %v, want %v", executable.Runtime, input.Runtime)
	}

	greeting, err := fs.ReadFile(executable.Assets, "text/greeting.txt")
	if err != nil {
		t.Fatal(err)
	}
	if string(greeting) != "Hello from the bundle" {
		t.Fatalf("embedded greeting = %q", greeting)
	}

	settings, err := fs.ReadFile(executable.Assets, "config/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(settings) != `{"quality":"high"}` {
		t.Fatalf("embedded settings = %q", settings)
	}
}

func TestOpenRejectsCorruptPayload(t *testing.T) {
	dir := t.TempDir()
	host := filepath.Join(dir, "host")
	output := filepath.Join(dir, "app")
	if err := os.WriteFile(host, []byte("host"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := PackExecutable(host, output, Input{Runtime: []byte("bytecode")}); err != nil {
		t.Fatal(err)
	}

	file, err := os.OpenFile(output, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt([]byte{0xff}, int64(len("host"))); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()

	if _, err := Open(output); !errors.Is(err, ErrBadBundle) {
		t.Fatalf("Open error = %v, want ErrBadBundle", err)
	}
}

func TestPackRejectsInvalidAndDuplicateAssetNames(t *testing.T) {
	for _, assets := range [][]Asset{
		{{Name: "../secret", Data: []byte("x")}},
		{{Name: "same.txt"}, {Name: "same.txt"}},
		{{Name: "/absolute.txt"}},
	} {
		if _, err := encodeAssets(assets); err == nil {
			t.Fatalf("encodeAssets(%v) unexpectedly succeeded", assets)
		}
	}
}

func TestOpenRejectsNonBundle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(path, []byte("not an executable bundle"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); !errors.Is(err, ErrNotBundled) {
		t.Fatalf("Open error = %v, want ErrNotBundled", err)
	}
}

func TestCollectLuauModules(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"main.luau":         "print('main')",
		"lib/math.lua":      "return { add = function(a, b) return a + b end }",
		"lib/.luaurc":       `{"aliases":{"@shared":"../shared"}}`,
		"shared/init.luau":  "return {}",
		"assets/readme.txt": "not a Luau module",
	}
	for name, contents := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}

	modules, err := CollectLuauModules(root)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]string, len(modules))
	for _, module := range modules {
		got[module.Name] = string(module.Data)
	}
	for _, name := range []string{"main.luau", "lib/math.lua", "lib/.luaurc", "shared/init.luau"} {
		if _, ok := got[name]; !ok {
			t.Errorf("module %q was not collected", name)
		}
	}
	if _, ok := got["assets/readme.txt"]; ok {
		t.Fatal("non-Luau asset was collected as a module")
	}
}
