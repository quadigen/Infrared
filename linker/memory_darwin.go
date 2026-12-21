//go:build darwin && !ios && (amd64 || arm64)

package linker

import "golang.org/x/sys/unix"

const (
	memoryRead    = unix.PROT_READ
	memoryWrite   = unix.PROT_WRITE
	memoryExecute = unix.PROT_EXEC
)

func memoryPageSize() int {
	return unix.Getpagesize()
}

func allocateExecutableMemory(size int) ([]byte, error) {
	return unix.Mmap(-1, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE|unix.MAP_ANON)
}

func protectExecutableMemory(memory []byte, protection int) error {
	return unix.Mprotect(memory, protection)
}

func freeExecutableMemory(memory []byte) error {
	return unix.Munmap(memory)
}
