package libs

import (
	"bytes"
	"errors"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Leoj030/go-luau/vm"
	"go.bug.st/serial"
	"infrared/processor"
)

type fakeSerialDevice struct {
	readData  *bytes.Buffer
	written   bytes.Buffer
	closed    bool
	readLimit time.Duration
	dtr       bool
	rts       bool
}

func (device *fakeSerialDevice) SetMode(*serial.Mode) error { return nil }
func (device *fakeSerialDevice) Read(data []byte) (int, error) {
	if device.closed {
		return 0, errors.New("closed")
	}
	return device.readData.Read(data)
}
func (device *fakeSerialDevice) Write(data []byte) (int, error) {
	if device.closed {
		return 0, errors.New("closed")
	}
	return device.written.Write(data)
}
func (device *fakeSerialDevice) Drain() error { return nil }
func (device *fakeSerialDevice) ResetInputBuffer() error {
	device.readData.Reset()
	return nil
}
func (device *fakeSerialDevice) ResetOutputBuffer() error {
	device.written.Reset()
	return nil
}
func (device *fakeSerialDevice) SetDTR(value bool) error { device.dtr = value; return nil }
func (device *fakeSerialDevice) SetRTS(value bool) error { device.rts = value; return nil }
func (device *fakeSerialDevice) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return &serial.ModemStatusBits{CTS: true, DSR: true, RI: false, DCD: true}, nil
}
func (device *fakeSerialDevice) SetReadTimeout(value time.Duration) error {
	device.readLimit = value
	return nil
}
func (device *fakeSerialDevice) Close() error              { device.closed = true; return nil }
func (device *fakeSerialDevice) Break(time.Duration) error { return nil }

var _ serial.Port = (*fakeSerialDevice)(nil)

func TestSerialPortReadsWritesAndCloses(t *testing.T) {
	device := &fakeSerialDevice{readData: bytes.NewBufferString("device-data")}
	port := &SerialPort{port: device}

	read, err := port.Read(32)
	if err != nil {
		t.Fatal(err)
	}
	if read != "device-data" {
		t.Fatalf("read = %q", read)
	}
	written, err := port.Write("hello device")
	if err != nil {
		t.Fatal(err)
	}
	if written != len("hello device") || device.written.String() != "hello device" {
		t.Fatalf("write = %d, output = %q", written, device.written.String())
	}
	if err := port.SetReadTimeout(500); err != nil {
		t.Fatal(err)
	}
	if device.readLimit != 500*time.Millisecond {
		t.Fatalf("read timeout = %s", device.readLimit)
	}
	if err := port.SetReadTimeout(-1); err != nil {
		t.Fatal(err)
	}
	if device.readLimit != serial.NoTimeout {
		t.Fatalf("disabled timeout = %s", device.readLimit)
	}
	if err := port.SetDTR(true); err != nil || !device.dtr {
		t.Fatalf("SetDTR failed: %v", err)
	}
	if err := port.SetRTS(true); err != nil || !device.rts {
		t.Fatalf("SetRTS failed: %v", err)
	}
	status, err := port.ModemStatus()
	if err != nil {
		t.Fatal(err)
	}
	if !status["cts"] || !status["dsr"] || status["ri"] || !status["dcd"] {
		t.Fatalf("modem status = %#v", status)
	}
	if err := port.Drain(); err != nil {
		t.Fatal(err)
	}
	if err := port.ResetInputBuffer(); err != nil {
		t.Fatal(err)
	}
	if err := port.ResetOutputBuffer(); err != nil {
		t.Fatal(err)
	}
	if err := port.Break(10); err != nil {
		t.Fatal(err)
	}
	if err := port.Close(); err != nil {
		t.Fatal(err)
	}
	if !port.IsClosed() {
		t.Fatal("port should be closed")
	}
	if _, err := port.Read(10); err == nil {
		t.Fatal("read after close should fail")
	}
	if err := port.Close(); err != nil {
		t.Fatalf("closing twice should be harmless: %v", err)
	}
}

func TestSerialValidation(t *testing.T) {
	library := NewSerialLibrary()
	if _, err := library.OpenWithOptions("", 9600, 8, "none", 1, 100); err == nil {
		t.Fatal("empty port name should fail")
	}
	if _, err := library.OpenWithOptions("port", 0, 8, "none", 1, 100); err == nil {
		t.Fatal("zero baud rate should fail")
	}
	if _, err := library.OpenWithOptions("port", 9600, 4, "none", 1, 100); err == nil {
		t.Fatal("invalid data bits should fail")
	}
	if _, err := library.OpenWithOptions("port", 9600, 8, "invalid", 1, 100); err == nil {
		t.Fatal("invalid parity should fail")
	}
	if _, err := library.OpenWithOptions("port", 9600, 8, "none", 3, 100); err == nil {
		t.Fatal("invalid stop bits should fail")
	}
	maxTimeout := int((24 * time.Hour) / time.Millisecond)
	if _, err := library.OpenWithOptions("port", 9600, 8, "none", 1, maxTimeout+1); err == nil {
		t.Fatal("oversized read timeout should fail")
	}
}

func TestSerialCanBeUsedFromLuau(t *testing.T) {
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	registry := processor.NewRegistry()
	if err := processor.RegisterUserdata[*SerialPort](registry, runtime, "SerialPort"); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("@infrared/serial", NewSerialLibrary()); err != nil {
		t.Fatal(err)
	}
	if err := registry.InstallWithRequire(runtime, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}

	if err := runtime.Do(`
local serial = require("@infrared/serial")
local ports = serial.ports()
assert(type(ports) == "table")
local ok = pcall(function()
    serial.openWithOptions("", 9600, 8, "none", 1, 100)
end)
assert(not ok)
`); err != nil {
		t.Fatal(err)
	}
}
