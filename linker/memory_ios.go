//go:build ios && arm64

package linker

import (
	"fmt"

	"golang.org/x/sys/unix"
)

const (
	memoryRead    = unix.PROT_READ
	memoryWrite   = unix.PROT_WRITE
	memoryExecute = unix.PROT_EXEC
)

func memoryPageSize() int {
	return unix.Getpagesize()
}

func allocateExecutableMemory(size int) ([]byte, error) {
	return nil, fmt.Errorf("%w: iOS does not permit Infrared's in-memory native object linker", ErrUnsupportedTarget)
}

func protectExecutableMemory(memory []byte, protection int) error {
	return fmt.Errorf("%w: executable memory protection is disabled on iOS", ErrUnsupportedTarget)
}

func freeExecutableMemory(memory []byte) error {
	return nil
}
