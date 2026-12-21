//go:build !(linux && !android && (amd64 || arm64)) && !(windows && (amd64 || arm64)) && !(darwin && !ios && (amd64 || arm64)) && !(ios && arm64) && !(freebsd && (amd64 || arm64)) && !(android && arm64)

package linker

import (
	"fmt"
	"runtime"
)

const (
	memoryRead    = 1
	memoryWrite   = 2
	memoryExecute = 4
)

func memoryPageSize() int {
	return 4096
}

func allocateExecutableMemory(size int) ([]byte, error) {
	return nil, fmt.Errorf("%w: in-memory linking is not implemented for %s/%s", ErrUnsupportedTarget, runtime.GOOS, runtime.GOARCH)
}

func protectExecutableMemory(memory []byte, protection int) error {
	return fmt.Errorf("%w: memory protection changes are unavailable", ErrUnsupportedTarget)
}

func freeExecutableMemory(memory []byte) error {
	return nil
}
