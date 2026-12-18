package libs

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestHidePathFiltersBundledModulesFromAssets(t *testing.T) {
	underlying := fstest.MapFS{
		"message.txt":                        &fstest.MapFile{Data: []byte("hello")},
		"__infrared_modules/main.luau":       &fstest.MapFile{Data: []byte("print('internal')")},
		"__infrared_modules/lib/helper.luau": &fstest.MapFile{Data: []byte("return {}")},
	}
	filtered := HidePath(underlying, "__infrared_modules")

	entries, err := fs.ReadDir(filtered, ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "message.txt" {
		t.Fatalf("visible root entries = %v, want only message.txt", entries)
	}
	if _, err := fs.ReadFile(filtered, "__infrared_modules/main.luau"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("reading hidden module returned %v, want fs.ErrNotExist", err)
	}
	if _, err := fs.ReadFile(filtered, "message.txt"); err != nil {
		t.Fatalf("reading visible asset: %v", err)
	}
}
