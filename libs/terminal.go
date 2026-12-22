package libs

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/term"
)

// TerminalSize describes the visible terminal dimensions in character cells.
type TerminalSize struct {
	Width  int
	Height int
}

// Terminal exposes command-line arguments and interactive terminal operations.
type Terminal struct {
	args   []string
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	reader *bufio.Reader

	inputMu  sync.Mutex
	outputMu sync.Mutex
}

// NewTerminal creates a terminal library connected to the current process.
func NewTerminal(args []string) *Terminal {
	return NewTerminalWithIO(args, os.Stdin, os.Stdout, os.Stderr)
}

// NewTerminalWithIO creates a terminal library with custom streams.
func NewTerminalWithIO(args []string, stdin io.Reader, stdout, stderr io.Writer) *Terminal {
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}

	copiedArgs := append([]string(nil), args...)
	return &Terminal{
		args:   copiedArgs,
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
		reader: bufio.NewReader(stdin),
	}
}

// Args returns the arguments passed to the application, excluding its executable path.
func (t *Terminal) Args() []string {
	return append([]string{}, t.args...)
}

// RawArgs is an alias for Args that emphasizes that no parsing is performed.
func (t *Terminal) RawArgs() []string {
	return t.Args()
}

// PositionalArgs returns arguments that are not consumed as command-line flags or flag values.
func (t *Terminal) PositionalArgs() []string {
	_, positional := parseTerminalArgs(t.args)
	return positional
}

// Flags returns parsed flags. A flag without an explicit value is "true".
func (t *Terminal) Flags() map[string]string {
	flags, _ := parseTerminalArgs(t.args)
	return flags
}

// HasFlag reports whether a flag was supplied.
func (t *Terminal) HasFlag(name string) bool {
	_, exists := t.GetFlag(name)
	return exists
}

// GetFlag returns a flag's value and whether the flag was supplied.
func (t *Terminal) GetFlag(name string) (string, bool) {
	name = normalizeFlagName(name)
	if name == "" {
		return "", false
	}
	value, exists := t.Flags()[name]
	return value, exists
}

func parseTerminalArgs(args []string) (map[string]string, []string) {
	flags := make(map[string]string)
	positional := make([]string, 0, len(args))

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if arg == "" || arg == "-" || !strings.HasPrefix(arg, "-") || isNumericArgument(arg) {
			positional = append(positional, arg)
			continue
		}

		nameAndValue := strings.TrimLeft(arg, "-")
		name, value, hasValue := strings.Cut(nameAndValue, "=")
		name = normalizeFlagName(name)
		if name == "" {
			positional = append(positional, arg)
			continue
		}

		if !hasValue {
			value = "true"
			if i+1 < len(args) && args[i+1] != "--" && (!strings.HasPrefix(args[i+1], "-") || isNumericArgument(args[i+1])) {
				value = args[i+1]
				i++
			}
		}
		flags[name] = value
	}

	return flags, positional
}

func normalizeFlagName(name string) string {
	return strings.TrimLeft(strings.TrimSpace(name), "-")
}

func isNumericArgument(value string) bool {
	if len(value) < 2 || value[0] != '-' {
		return false
	}
	_, err := strconv.ParseFloat(value, 64)
	return err == nil
}

// Executable returns the absolute path of the running executable.
func (t *Terminal) Executable() (string, error) {
	return os.Executable()
}

// ExecutableName returns the filename of the running executable.
func (t *Terminal) ExecutableName() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Base(path), nil
}

// Cwd returns the process working directory.
func (t *Terminal) Cwd() (string, error) {
	return os.Getwd()
}

// Chdir changes the process working directory.
func (t *Terminal) Chdir(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("terminal: working directory cannot be empty")
	}
	return os.Chdir(path)
}

// GetEnv returns an environment variable and whether it is set.
func (t *Terminal) GetEnv(name string) (string, bool) {
	value, exists := os.LookupEnv(name)
	return value, exists
}

// SetEnv sets an environment variable for the current process.
func (t *Terminal) SetEnv(name, value string) error {
	if name == "" || strings.ContainsRune(name, '=') || strings.ContainsRune(name, 0) {
		return fmt.Errorf("terminal: invalid environment variable name %q", name)
	}
	return os.Setenv(name, value)
}

// UnsetEnv removes an environment variable from the current process.
func (t *Terminal) UnsetEnv(name string) error {
	if name == "" || strings.ContainsRune(name, '=') || strings.ContainsRune(name, 0) {
		return fmt.Errorf("terminal: invalid environment variable name %q", name)
	}
	return os.Unsetenv(name)
}

// Env returns a snapshot of the current process environment.
func (t *Terminal) Env() map[string]string {
	values := os.Environ()
	environment := make(map[string]string, len(values))
	for _, entry := range values {
		name, value, found := strings.Cut(entry, "=")
		if found {
			environment[name] = value
		}
	}
	return environment
}

// Write writes text to standard output without adding a newline.
func (t *Terminal) Write(value string) error {
	t.outputMu.Lock()
	defer t.outputMu.Unlock()
	_, err := io.WriteString(t.stdout, value)
	return err
}

// WriteLine writes text to standard output followed by a newline.
func (t *Terminal) WriteLine(value string) error {
	t.outputMu.Lock()
	defer t.outputMu.Unlock()
	_, err := fmt.Fprintln(t.stdout, value)
	return err
}

// WriteError writes text to standard error without adding a newline.
func (t *Terminal) WriteError(value string) error {
	t.outputMu.Lock()
	defer t.outputMu.Unlock()
	_, err := io.WriteString(t.stderr, value)
	return err
}

// WriteErrorLine writes text to standard error followed by a newline.
func (t *Terminal) WriteErrorLine(value string) error {
	t.outputMu.Lock()
	defer t.outputMu.Unlock()
	_, err := fmt.Fprintln(t.stderr, value)
	return err
}

// ReadLine writes a prompt and reads one line from standard input.
func (t *Terminal) ReadLine(prompt string) (string, error) {
	if prompt != "" {
		if err := t.Write(prompt); err != nil {
			return "", err
		}
	}

	t.inputMu.Lock()
	defer t.inputMu.Unlock()

	line, err := t.reader.ReadString('\n')
	if err != nil && !(err == io.EOF && len(line) > 0) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// ReadPassword writes a prompt and reads input without echoing it to the terminal.
func (t *Terminal) ReadPassword(prompt string) (string, error) {
	if !t.IsInputTerminal() {
		return "", fmt.Errorf("terminal: password input requires an interactive stdin terminal")
	}
	if prompt != "" {
		if err := t.Write(prompt); err != nil {
			return "", err
		}
	}

	file, ok := t.stdin.(*os.File)
	if !ok {
		return "", fmt.Errorf("terminal: password input requires a file-backed stdin terminal")
	}
	password, err := term.ReadPassword(int(file.Fd()))
	if err != nil {
		return "", err
	}
	if err := t.WriteLine(""); err != nil {
		return "", err
	}
	return string(password), nil
}

// IsTerminal reports whether standard output is connected to a terminal.
func (t *Terminal) IsTerminal() bool {
	file, ok := t.stdout.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

// IsInputTerminal reports whether standard input is connected to a terminal.
func (t *Terminal) IsInputTerminal() bool {
	file, ok := t.stdin.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

// SupportsColor reports whether ANSI colors should be emitted.
func (t *Terminal) SupportsColor() bool {
	if !t.IsTerminal() || os.Getenv("NO_COLOR") != "" {
		return false
	}
	return !strings.EqualFold(os.Getenv("TERM"), "dumb")
}

// GetSize returns the visible width and height of the output terminal.
func (t *Terminal) GetSize() (TerminalSize, error) {
	file, ok := t.stdout.(*os.File)
	if !ok || !term.IsTerminal(int(file.Fd())) {
		return TerminalSize{}, fmt.Errorf("terminal: standard output is not an interactive terminal")
	}
	width, height, err := term.GetSize(int(file.Fd()))
	if err != nil {
		return TerminalSize{}, fmt.Errorf("terminal: get terminal size: %w", err)
	}
	return TerminalSize{Width: width, Height: height}, nil
}

// Clear clears the visible terminal and moves the cursor to the top-left corner.
func (t *Terminal) Clear() error {
	if !t.IsTerminal() {
		return fmt.Errorf("terminal: clear requires an interactive output terminal")
	}
	return t.Write("\x1b[2J\x1b[H")
}

// SetTitle changes the terminal window title when supported.
func (t *Terminal) SetTitle(title string) error {
	if !t.IsTerminal() {
		return fmt.Errorf("terminal: setting the title requires an interactive output terminal")
	}
	title = strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return -1
		}
		return character
	}, title)
	return t.Write("\x1b]0;" + title + "\a")
}

// MoveCursor moves the cursor to a one-based row and column.
func (t *Terminal) MoveCursor(row, column int) error {
	if !t.IsTerminal() {
		return fmt.Errorf("terminal: moving the cursor requires an interactive output terminal")
	}
	if row < 1 || column < 1 {
		return fmt.Errorf("terminal: cursor row and column must be positive")
	}
	return t.Write(fmt.Sprintf("\x1b[%d;%dH", row, column))
}

// HideCursor hides the terminal cursor.
func (t *Terminal) HideCursor() error {
	if !t.IsTerminal() {
		return fmt.Errorf("terminal: hiding the cursor requires an interactive output terminal")
	}
	return t.Write("\x1b[?25l")
}

// ShowCursor makes the terminal cursor visible.
func (t *Terminal) ShowCursor() error {
	if !t.IsTerminal() {
		return fmt.Errorf("terminal: showing the cursor requires an interactive output terminal")
	}
	return t.Write("\x1b[?25h")
}

// Color wraps text in a named ANSI foreground color when color output is enabled.
func (t *Terminal) Color(value, color string) string {
	codes := map[string]string{
		"black": "30", "red": "31", "green": "32", "yellow": "33",
		"blue": "34", "magenta": "35", "cyan": "36", "white": "37",
		"gray": "90", "brightRed": "91", "brightGreen": "92",
		"brightYellow": "93", "brightBlue": "94", "brightMagenta": "95",
		"brightCyan": "96", "brightWhite": "97",
	}
	code, exists := codes[color]
	if !exists || !t.SupportsColor() {
		return value
	}
	return "\x1b[" + code + "m" + value + "\x1b[0m"
}
