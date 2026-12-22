package libs

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Leoj030/go-luau/vm"
	"infrared/processor"
)

func TestProcessChildHelper(t *testing.T) {
	if os.Getenv("INFRARED_PROCESS_HELPER") != "1" {
		return
	}
	input, _ := io.ReadAll(os.Stdin)
	_, _ = fmt.Fprintf(os.Stdout, "child-stdout:%s", input)
	_, _ = fmt.Fprint(os.Stderr, "child-stderr")
	os.Exit(7)
}

func TestProcessCapturesIOAndExitCode(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	process, err := NewProcessLibrary().StartWithOptions(
		executable,
		[]string{"-test.run=^TestProcessChildHelper$"},
		"",
		map[string]string{"INFRARED_PROCESS_HELPER": "1"},
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := process.WriteStdin("hello from Luau"); err != nil {
		t.Fatal(err)
	}
	if err := process.CloseStdin(); err != nil {
		t.Fatal(err)
	}
	exitCode, err := process.Wait()
	if err != nil {
		t.Fatal(err)
	}
	if exitCode != 7 {
		t.Fatalf("exit code = %d, want 7", exitCode)
	}
	if process.Running() {
		t.Fatal("process should no longer be running")
	}
	if code, finished := process.ExitCode(); !finished || code != 7 {
		t.Fatalf("ExitCode() = (%d, %v)", code, finished)
	}
	if got, want := process.ReadStdout(), "child-stdout:hello from Luau"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if got, want := process.ReadStderr(), "child-stderr"; got != want {
		t.Fatalf("stderr = %q, want %q", got, want)
	}
	if process.ReadStdout() != "" || process.ReadStderr() != "" {
		t.Fatal("read output should drain the captured buffer")
	}
	if _, err := process.WriteStdin("too late"); err == nil {
		t.Fatal("writing to a finished process should fail")
	}
}

func TestProcessOutputIsBounded(t *testing.T) {
	output := &processOutput{}
	input := strings.Repeat("x", maxCapturedProcessOutput+10)
	if count, err := output.Write([]byte(input)); err != nil || count != len(input) {
		t.Fatalf("Write() = (%d, %v)", count, err)
	}
	result := output.readAndClear()
	if len(result) != maxCapturedProcessOutput {
		t.Fatalf("captured output length = %d, want %d", len(result), maxCapturedProcessOutput)
	}
	if result != input[len(input)-maxCapturedProcessOutput:] {
		t.Fatal("bounded buffer did not retain the newest output")
	}
}

func TestProcessCanBeControlledFromLuau(t *testing.T) {
	t.Setenv("INFRARED_PROCESS_HELPER", "0")

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	registry := processor.NewRegistry()
	if err := processor.RegisterUserdata[*Process](registry, runtime, "Process"); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("@infrared/process", NewProcessLibrary()); err != nil {
		t.Fatal(err)
	}
	if err := registry.InstallWithRequire(runtime, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}

	script := fmt.Sprintf(`
local processLib = require("@infrared/process")
local child = processLib.startWithOptions(%s, {"-test.run=^TestProcessChildHelper$"}, "", {
    INFRARED_PROCESS_HELPER = "1",
})

assert(child:pid() > 0)
child:writeStdin("luau")
child:closeStdin()
local exitCode = child:wait()

assert(exitCode == 7)
assert(not child:running())
assert(child:readStdout() == "child-stdout:luau")
assert(child:readStderr() == "child-stderr")

-- The simple start() form forwards variadic arguments without a shell.
local basic = processLib.start(%s, "-test.run=^TestProcessChildHelper$")
assert(basic:wait() == 0)
`, strconv.Quote(executable), strconv.Quote(executable))
	if err := runtime.Do(script); err != nil {
		t.Fatal(err)
	}
}

func TestProcessRejectsEmptyCommand(t *testing.T) {
	if _, err := NewProcessLibrary().Start(" "); err == nil {
		t.Fatal("expected an empty command to be rejected")
	}
	if _, err := NewProcessLibrary().StartWithOptions("", nil, "", nil); err == nil {
		t.Fatal("expected an empty command to be rejected")
	}
}

func TestProcessEnvironmentMerge(t *testing.T) {
	got := mergeProcessEnvironment(
		[]string{"PATH=old", "KEEP=yes"},
		map[string]string{"PATH": "new", "ADD": "value"},
	)
	values := make(map[string]string)
	for _, item := range got {
		name, value, found := strings.Cut(item, "=")
		if found {
			values[name] = value
		}
	}
	if values["PATH"] != "new" || values["KEEP"] != "yes" || values["ADD"] != "value" {
		t.Fatalf("merged environment = %#v", values)
	}
}
