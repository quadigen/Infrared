//go:build linux && amd64

package linker

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ebitengine/purego"
)

func TestArchiveRoundTrip(t *testing.T) {
	input := []Object{
		{Name: "math.o", Data: []byte{1, 2, 3}},
		{Name: "entry.o", Data: []byte{4, 5, 6}},
	}
	encoded, err := Encode(input)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != len(input) {
		t.Fatalf("decoded %d objects, want %d", len(decoded), len(input))
	}
	for i := range input {
		if decoded[i].Name != input[i].Name || string(decoded[i].Data) != string(input[i].Data) {
			t.Fatalf("decoded object %d = %#v, want %#v", i, decoded[i], input[i])
		}
	}

	encoded[len(encoded)-1] ^= 0xff
	if _, err := Decode(encoded); err == nil {
		t.Fatal("Decode accepted archive with a corrupt checksum")
	}
}

func TestLinkAndExecuteELFObjects(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}

	dir := t.TempDir()
	helperSource := filepath.Join(dir, "helper.c")
	entrySource := filepath.Join(dir, "entry.c")
	helperObject := filepath.Join(dir, "helper.o")
	entryObject := filepath.Join(dir, "entry.o")

	if err := os.WriteFile(helperSource, []byte("long infrared_bias = 3;\nlong infrared_helper(long value) { return value * 2; }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entrySource, []byte("extern long infrared_helper(long value);\nextern long infrared_bias;\nlong infrared_entry(long value) { return infrared_helper(value) + infrared_bias; }\n"), 0644); err != nil {
		t.Fatal(err)
	}

	compile := func(source, output string) {
		t.Helper()
		command := exec.Command(
			clang,
			"-O2",
			"-fPIC",
			"-fno-stack-protector",
			"-fno-asynchronous-unwind-tables",
			"-fno-unwind-tables",
			"-c", source,
			"-o", output,
		)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("clang failed: %v\n%s", err, output)
		}
	}
	compile(helperSource, helperObject)
	compile(entrySource, entryObject)

	helperBytes, err := os.ReadFile(helperObject)
	if err != nil {
		t.Fatal(err)
	}
	entryBytes, err := os.ReadFile(entryObject)
	if err != nil {
		t.Fatal(err)
	}

	image, err := Link([]Object{
		{Name: "helper.o", Data: helperBytes},
		{Name: "entry.o", Data: entryBytes},
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()

	entry, ok := image.Lookup("infrared_entry")
	if !ok {
		t.Fatalf("linked symbol list = %v; infrared_entry missing", image.Symbols())
	}
	if _, ok := image.Lookup("infrared_helper"); !ok {
		t.Fatal("infrared_helper was not exported")
	}

	result, _, _ := purego.SyscallN(entry, 20)
	if int64(result) != 43 {
		t.Fatalf("infrared_entry(20) = %d, want 43", int64(result))
	}
}
