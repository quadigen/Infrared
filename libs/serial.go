package libs

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
)

// SerialLibrary lists and opens serial ports.
type SerialLibrary struct{}

// SerialPort wraps an opened serial device.
type SerialPort struct {
	port    serial.Port
	mu      sync.Mutex
	readMu  sync.Mutex
	writeMu sync.Mutex
	closed  bool
}

// NewSerialLibrary creates the built-in serial library.
func NewSerialLibrary() *SerialLibrary {
	return &SerialLibrary{}
}

// Ports returns the names of the serial ports visible to the operating system.
func (SerialLibrary) Ports() ([]string, error) {
	return serial.GetPortsList()
}

// Open opens a port using 8 data bits, no parity, one stop bit, and a 100ms read timeout.
func (library SerialLibrary) Open(name string, baudRate int) (*SerialPort, error) {
	return library.OpenWithOptions(name, baudRate, 8, "none", 1, 100)
}

// OpenWithOptions opens a serial port with explicit line settings.
// A negative read timeout disables the timeout. Zero selects 100 milliseconds.
func (SerialLibrary) OpenWithOptions(name string, baudRate, dataBits int, parity string, stopBits float64, readTimeoutMilliseconds int) (*SerialPort, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("serial: port name cannot be empty")
	}
	if baudRate <= 0 {
		return nil, fmt.Errorf("serial: baud rate must be positive")
	}
	if dataBits < 5 || dataBits > 8 {
		return nil, fmt.Errorf("serial: data bits must be between 5 and 8")
	}
	if readTimeoutMilliseconds > int((24*time.Hour)/time.Millisecond) {
		return nil, fmt.Errorf("serial: read timeout cannot exceed 24 hours")
	}

	mode := &serial.Mode{
		BaudRate: baudRate,
		DataBits: dataBits,
		Parity:   serial.NoParity,
		StopBits: serial.OneStopBit,
	}
	switch strings.ToLower(strings.TrimSpace(parity)) {
	case "", "none", "n":
		mode.Parity = serial.NoParity
	case "odd", "o":
		mode.Parity = serial.OddParity
	case "even", "e":
		mode.Parity = serial.EvenParity
	case "mark", "m":
		mode.Parity = serial.MarkParity
	case "space", "s":
		mode.Parity = serial.SpaceParity
	default:
		return nil, fmt.Errorf("serial: unsupported parity %q (use none, odd, even, mark, or space)", parity)
	}

	switch stopBits {
	case 1:
		mode.StopBits = serial.OneStopBit
	case 1.5:
		mode.StopBits = serial.OnePointFiveStopBits
	case 2:
		mode.StopBits = serial.TwoStopBits
	default:
		return nil, fmt.Errorf("serial: stop bits must be 1, 1.5, or 2")
	}

	port, err := serial.Open(name, mode)
	if err != nil {
		return nil, fmt.Errorf("serial: open %q: %w", name, err)
	}
	wrapped := &SerialPort{port: port}
	if err := wrapped.SetReadTimeout(readTimeoutMilliseconds); err != nil {
		_ = wrapped.Close()
		return nil, err
	}
	return wrapped, nil
}

// IsClosed reports whether this serial port has been closed.
func (port *SerialPort) IsClosed() bool {
	port.mu.Lock()
	defer port.mu.Unlock()
	return port.closed
}

func (port *SerialPort) activePort() (serial.Port, error) {
	port.mu.Lock()
	defer port.mu.Unlock()
	if port.closed || port.port == nil {
		return nil, fmt.Errorf("serial: port is closed")
	}
	return port.port, nil
}

// Read reads up to maxBytes from the serial port. It returns an empty string on timeout.
func (port *SerialPort) Read(maxBytes int) (string, error) {
	if maxBytes <= 0 || maxBytes > 1<<20 {
		return "", fmt.Errorf("serial: read size must be between 1 and 1048576 bytes")
	}
	port.readMu.Lock()
	defer port.readMu.Unlock()

	device, err := port.activePort()
	if err != nil {
		return "", err
	}
	buffer := make([]byte, maxBytes)
	count, err := device.Read(buffer)
	if err != nil {
		return "", fmt.Errorf("serial: read: %w", err)
	}
	return string(buffer[:count]), nil
}

// Write sends bytes to the serial port and returns the number of bytes written.
func (port *SerialPort) Write(data string) (int, error) {
	port.writeMu.Lock()
	defer port.writeMu.Unlock()

	device, err := port.activePort()
	if err != nil {
		return 0, err
	}
	count, err := device.Write([]byte(data))
	if err != nil {
		return count, fmt.Errorf("serial: write: %w", err)
	}
	return count, nil
}

// SetReadTimeout changes the blocking read timeout in milliseconds.
// A negative value disables the timeout; zero selects 100 milliseconds.
func (port *SerialPort) SetReadTimeout(milliseconds int) error {
	if milliseconds > int((24*time.Hour)/time.Millisecond) {
		return fmt.Errorf("serial: read timeout cannot exceed 24 hours")
	}
	device, err := port.activePort()
	if err != nil {
		return err
	}
	timeout := 100 * time.Millisecond
	if milliseconds < 0 {
		timeout = serial.NoTimeout
	} else if milliseconds > 0 {
		timeout = time.Duration(milliseconds) * time.Millisecond
	}
	if err := device.SetReadTimeout(timeout); err != nil {
		return fmt.Errorf("serial: set read timeout: %w", err)
	}
	return nil
}

// Drain waits until pending output has been transmitted.
func (port *SerialPort) Drain() error {
	device, err := port.activePort()
	if err != nil {
		return err
	}
	if err := device.Drain(); err != nil {
		return fmt.Errorf("serial: drain: %w", err)
	}
	return nil
}

// ResetInputBuffer discards unread data from the device.
func (port *SerialPort) ResetInputBuffer() error {
	device, err := port.activePort()
	if err != nil {
		return err
	}
	if err := device.ResetInputBuffer(); err != nil {
		return fmt.Errorf("serial: reset input buffer: %w", err)
	}
	return nil
}

// ResetOutputBuffer discards pending output data.
func (port *SerialPort) ResetOutputBuffer() error {
	device, err := port.activePort()
	if err != nil {
		return err
	}
	if err := device.ResetOutputBuffer(); err != nil {
		return fmt.Errorf("serial: reset output buffer: %w", err)
	}
	return nil
}

// SetDTR changes the Data Terminal Ready modem output bit.
func (port *SerialPort) SetDTR(enabled bool) error {
	device, err := port.activePort()
	if err != nil {
		return err
	}
	if err := device.SetDTR(enabled); err != nil {
		return fmt.Errorf("serial: set DTR: %w", err)
	}
	return nil
}

// SetRTS changes the Request To Send modem output bit.
func (port *SerialPort) SetRTS(enabled bool) error {
	device, err := port.activePort()
	if err != nil {
		return err
	}
	if err := device.SetRTS(enabled); err != nil {
		return fmt.Errorf("serial: set RTS: %w", err)
	}
	return nil
}

// ModemStatus returns the current modem input status bits.
func (port *SerialPort) ModemStatus() (map[string]bool, error) {
	device, err := port.activePort()
	if err != nil {
		return nil, err
	}
	status, err := device.GetModemStatusBits()
	if err != nil {
		return nil, fmt.Errorf("serial: get modem status: %w", err)
	}
	return map[string]bool{
		"cts": status.CTS,
		"dsr": status.DSR,
		"ri":  status.RI,
		"dcd": status.DCD,
	}, nil
}

// Break sends a serial break signal for the requested duration in milliseconds.
func (port *SerialPort) Break(milliseconds int) error {
	if milliseconds < 0 || milliseconds > 60000 {
		return fmt.Errorf("serial: break duration must be between 0 and 60000 milliseconds")
	}
	device, err := port.activePort()
	if err != nil {
		return err
	}
	if err := device.Break(time.Duration(milliseconds) * time.Millisecond); err != nil {
		return fmt.Errorf("serial: send break: %w", err)
	}
	return nil
}

// Close closes the serial device.
func (port *SerialPort) Close() error {
	port.mu.Lock()
	defer port.mu.Unlock()
	if port.closed || port.port == nil {
		return nil
	}
	port.closed = true
	if err := port.port.Close(); err != nil {
		return fmt.Errorf("serial: close: %w", err)
	}
	return nil
}
