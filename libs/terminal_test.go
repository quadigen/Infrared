package libs

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"infrared/processor"

	"github.com/Leoj030/go-luau/vm"
)

func TestTerminalEmptyArgumentsAreEmptyTables(t *testing.T) {
	terminal := NewTerminal(nil)
	if args := terminal.Args(); args == nil || len(args) != 0 {
		t.Fatalf("args = %#v, want a non-nil empty slice", args)
	}
	if args := terminal.RawArgs(); args == nil || len(args) != 0 {
		t.Fatalf("raw args = %#v, want a non-nil empty slice", args)
	}
	if args := terminal.PositionalArgs(); args == nil || len(args) != 0 {
		t.Fatalf("positional args = %#v, want a non-nil empty slice", args)
	}
}

func TestTerminalParsesArgumentsAndFlags(t *testing.T) {
	terminal := NewTerminalWithIO(
		[]string{"main.luau", "--title", "Hello World", "--verbose", "--scale=1.5", "-5", "--", "--literal"},
		strings.NewReader(""),
		&bytes.Buffer{},
		&bytes.Buffer{},
	)

	if got, want := terminal.Args(), []string{"main.luau", "--title", "Hello World", "--verbose", "--scale=1.5", "-5", "--", "--literal"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
	if got, want := terminal.PositionalArgs(), []string{"main.luau", "-5", "--literal"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("positional args = %#v, want %#v", got, want)
	}

	if value, exists := terminal.GetFlag("--title"); !exists || value != "Hello World" {
		t.Fatalf("title flag = (%q, %v), want (%q, true)", value, exists, "Hello World")
	}
	if !terminal.HasFlag("verbose") {
		t.Fatal("verbose flag should be present")
	}
	if value, exists := terminal.GetFlag("scale"); !exists || value != "1.5" {
		t.Fatalf("scale flag = (%q, %v), want (%q, true)", value, exists, "1.5")
	}
	if value, exists := terminal.GetFlag("missing"); exists || value != "" {
		t.Fatalf("missing flag = (%q, %v), want empty and false", value, exists)
	}

	flags := terminal.Flags()
	if flags["verbose"] != "true" {
		t.Fatalf("boolean flag = %q, want true", flags["verbose"])
	}
}

func TestTerminalEnvironmentAndWorkingDirectory(t *testing.T) {
	terminal := NewTerminal(nil)

	const variable = "INFRARED_TERMINAL_TEST_VALUE"
	previous, existed := os.LookupEnv(variable)
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv(variable, previous)
		} else {
			_ = os.Unsetenv(variable)
		}
	})

	if err := terminal.SetEnv(variable, "infrared"); err != nil {
		t.Fatal(err)
	}
	if value, exists := terminal.GetEnv(variable); !exists || value != "infrared" {
		t.Fatalf("environment value = (%q, %v)", value, exists)
	}
	if terminal.Env()[variable] != "infrared" {
		t.Fatal("environment snapshot is missing the test variable")
	}
	if err := terminal.UnsetEnv(variable); err != nil {
		t.Fatal(err)
	}
	if _, exists := terminal.GetEnv(variable); exists {
		t.Fatal("environment variable should have been removed")
	}

	original, err := terminal.Cwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(original)
	})

	directory := t.TempDir()
	if err := terminal.Chdir(directory); err != nil {
		t.Fatal(err)
	}
	current, err := terminal.Cwd()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(current) != filepath.Clean(directory) {
		t.Fatalf("working directory = %q, want %q", current, directory)
	}
	if err := terminal.Chdir(""); err == nil {
		t.Fatal("expected empty working directory to be rejected")
	}
}

func TestTerminalReadsAndWritesStreams(t *testing.T) {
	var output bytes.Buffer
	var errorsOutput bytes.Buffer
	terminal := NewTerminalWithIO(
		nil,
		strings.NewReader("first line\nsecond line\r\n"),
		&output,
		&errorsOutput,
	)

	first, err := terminal.ReadLine(">>> ")
	if err != nil {
		t.Fatal(err)
	}
	second, err := terminal.ReadLine("")
	if err != nil {
		t.Fatal(err)
	}
	if first != "first line" || second != "second line" {
		t.Fatalf("read lines = (%q, %q)", first, second)
	}

	if err := terminal.Write("out"); err != nil {
		t.Fatal(err)
	}
	if err := terminal.WriteLine("put"); err != nil {
		t.Fatal(err)
	}
	if err := terminal.WriteErrorLine("error"); err != nil {
		t.Fatal(err)
	}
	if got := output.String(); got != ">>> output\n" {
		t.Fatalf("stdout = %q", got)
	}
	if got := errorsOutput.String(); got != "error\n" {
		t.Fatalf("stderr = %q", got)
	}
	if terminal.IsTerminal() || terminal.IsInputTerminal() || terminal.SupportsColor() {
		t.Fatal("in-memory streams must not be detected as a terminal")
	}
	if _, err := terminal.ReadPassword(""); err == nil {
		t.Fatal("expected password input to fail for a non-terminal")
	}
	if _, err := terminal.GetSize(); err == nil {
		t.Fatal("expected terminal size to fail for a non-terminal stream")
	}
	if got := terminal.Color("plain", "red"); got != "plain" {
		t.Fatalf("color on a non-terminal = %q, want plain", got)
	}
}

func TestTerminalModuleCanBeRequiredFromLuau(t *testing.T) {
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	terminal := NewTerminalWithIO(
		[]string{"main.luau", "--name", "Infrared", "--headless=true", "assets", "--", "--literal"},
		strings.NewReader(""),
		&bytes.Buffer{},
		&bytes.Buffer{},
	)
	registry := processor.NewRegistry()
	if err := registry.Register("@infrared/terminal", terminal); err != nil {
		t.Fatal(err)
	}
	if err := registry.InstallWithRequire(runtime, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}

	if err := runtime.Do(`
local terminal = require("@infrared/terminal")

assert(terminal.args()[1] == "main.luau")
assert(terminal.rawArgs()[2] == "--name")
assert(terminal.positionalArgs()[1] == "main.luau")
assert(terminal.positionalArgs()[2] == "assets")
assert(terminal.positionalArgs()[3] == "--literal")
assert(terminal.hasFlag("headless"))

local name, found = terminal.getFlag("name")
assert(found and name == "Infrared")
assert(terminal.flags().headless == "true")
assert(type(terminal.executable()) == "string")
assert(type(terminal.executableName()) == "string")
assert(type(terminal.cwd()) == "string")
assert(not terminal.isTerminal())
`); err != nil {
		t.Fatal(err)
	}
}
