package libs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"sync"
)

const maxCapturedProcessOutput = 1 << 20

// ProcessLibrary starts and manages child processes.
type ProcessLibrary struct{}

// Process represents a child process started by Infrared.
type Process struct {
	command *exec.Cmd
	stdin   io.WriteCloser
	stdout  *processOutput
	stderr  *processOutput
	done    chan struct{}

	stdinMu  sync.Mutex
	mu       sync.RWMutex
	exitCode int
	waitErr  error
}

// processOutput keeps only the newest output so a child cannot grow memory without bound.
type processOutput struct {
	mu   sync.Mutex
	data []byte
}

func (output *processOutput) Write(data []byte) (int, error) {
	output.mu.Lock()
	defer output.mu.Unlock()

	if len(data) >= maxCapturedProcessOutput {
		output.data = append(output.data[:0], data[len(data)-maxCapturedProcessOutput:]...)
		return len(data), nil
	}
	overflow := len(output.data) + len(data) - maxCapturedProcessOutput
	if overflow > 0 {
		copy(output.data, output.data[overflow:])
		output.data = output.data[:len(output.data)-overflow]
	}
	output.data = append(output.data, data...)
	return len(data), nil
}

func (output *processOutput) readAndClear() string {
	output.mu.Lock()
	defer output.mu.Unlock()
	value := string(output.data)
	output.data = output.data[:0]
	return value
}

// NewProcessLibrary creates the process library.
func NewProcessLibrary() *ProcessLibrary {
	return &ProcessLibrary{}
}

// Start starts a program directly without invoking a shell.
func (ProcessLibrary) Start(command string, args ...string) (*Process, error) {
	return startProcess(command, args, "", nil)
}

// StartWithOptions starts a program with a working directory and environment overrides.
func (ProcessLibrary) StartWithOptions(command string, args []string, workingDirectory string, environment map[string]string) (*Process, error) {
	return startProcess(command, args, workingDirectory, environment)
}

func startProcess(command string, args []string, workingDirectory string, environment map[string]string) (*Process, error) {
	if strings.TrimSpace(command) == "" {
		return nil, fmt.Errorf("process: command cannot be empty")
	}

	cmd := exec.Command(command, args...)
	if workingDirectory != "" {
		cmd.Dir = workingDirectory
	}
	if environment != nil {
		for name := range environment {
			if name == "" || strings.ContainsAny(name, "=\x00") {
				return nil, fmt.Errorf("process: invalid environment variable name %q", name)
			}
		}
		cmd.Env = mergeProcessEnvironment(os.Environ(), environment)
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("process: create stdin pipe: %w", err)
	}

	process := &Process{
		command:  cmd,
		stdin:    stdin,
		stdout:   &processOutput{},
		stderr:   &processOutput{},
		done:     make(chan struct{}),
		exitCode: -1,
	}
	cmd.Stdout = process.stdout
	cmd.Stderr = process.stderr

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("process: start %q: %w", command, err)
	}

	go process.waitInBackground()
	return process, nil
}

func mergeProcessEnvironment(base []string, overrides map[string]string) []string {
	environment := make(map[string]string, len(base)+len(overrides))
	for _, entry := range base {
		name, value, found := strings.Cut(entry, "=")
		if found {
			environment[name] = value
		}
	}
	for name, value := range overrides {
		if name == "" || strings.ContainsAny(name, "=\x00") {
			continue
		}
		if runtime.GOOS == "windows" {
			for existing := range environment {
				if strings.EqualFold(existing, name) {
					delete(environment, existing)
				}
			}
		}
		environment[name] = value
	}

	names := make([]string, 0, len(environment))
	for name := range environment {
		names = append(names, name)
	}
	sort.Strings(names)

	result := make([]string, 0, len(names))
	for _, name := range names {
		result = append(result, name+"="+environment[name])
	}
	return result
}

func (process *Process) waitInBackground() {
	err := process.command.Wait()
	exitCode := 0
	var exitError *exec.ExitError
	if err != nil {
		if errors.As(err, &exitError) {
			exitCode = exitError.ExitCode()
			err = nil
		} else {
			exitCode = -1
		}
	}

	process.mu.Lock()
	process.exitCode = exitCode
	process.waitErr = err
	process.mu.Unlock()
	close(process.done)
}

// PID returns the operating-system process identifier.
func (process *Process) PID() int {
	if process.command == nil || process.command.Process == nil {
		return 0
	}
	return process.command.Process.Pid
}

// Running reports whether the process has not exited yet.
func (process *Process) Running() bool {
	select {
	case <-process.done:
		return false
	default:
		return true
	}
}

// ExitCode returns the exit code and whether the process has finished.
func (process *Process) ExitCode() (int, bool) {
	if process.Running() {
		return -1, false
	}
	process.mu.RLock()
	defer process.mu.RUnlock()
	return process.exitCode, true
}

// Wait blocks until the process exits and returns its exit code.
// A non-zero child exit is returned as a code, not as a Go error.
func (process *Process) Wait() (int, error) {
	<-process.done
	process.mu.RLock()
	defer process.mu.RUnlock()
	return process.exitCode, process.waitErr
}

// Kill terminates the child process if it is still running.
func (process *Process) Kill() error {
	if !process.Running() {
		return nil
	}
	if process.command == nil || process.command.Process == nil {
		return fmt.Errorf("process: process was not started")
	}
	if err := process.command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("process: kill: %w", err)
	}
	return nil
}

// WriteStdin writes data to the child's standard input.
func (process *Process) WriteStdin(data string) (int, error) {
	process.stdinMu.Lock()
	defer process.stdinMu.Unlock()
	if !process.Running() {
		return 0, fmt.Errorf("process: cannot write to a process that has exited")
	}
	if process.stdin == nil {
		return 0, fmt.Errorf("process: stdin is closed")
	}
	count, err := io.WriteString(process.stdin, data)
	if err != nil {
		return count, fmt.Errorf("process: write stdin: %w", err)
	}
	return count, nil
}

// CloseStdin closes the pipe connected to the child's standard input.
func (process *Process) CloseStdin() error {
	process.stdinMu.Lock()
	defer process.stdinMu.Unlock()
	if process.stdin == nil {
		return nil
	}
	err := process.stdin.Close()
	process.stdin = nil
	if err != nil && !errors.Is(err, os.ErrClosed) {
		return fmt.Errorf("process: close stdin: %w", err)
	}
	return nil
}

// ReadStdout returns and clears stdout bytes captured since the previous call.
func (process *Process) ReadStdout() string {
	return process.stdout.readAndClear()
}

// ReadStderr returns and clears stderr bytes captured since the previous call.
func (process *Process) ReadStderr() string {
	return process.stderr.readAndClear()
}

// Close closes stdin and terminates a still-running process.
func (process *Process) Close() error {
	_ = process.CloseStdin()
	if err := process.Kill(); err != nil {
		return err
	}
	_, err := process.Wait()
	return err
}

var _ io.Writer = (*processOutput)(nil)
