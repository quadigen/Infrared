package linker

import "testing"

func TestVirtualMemoryBackend(t *testing.T) {
	pageSize := memoryPageSize()
	if pageSize <= 0 {
		t.Fatalf("memoryPageSize() = %d", pageSize)
	}

	memory, err := allocateExecutableMemory(pageSize)
	if err != nil {
		t.Fatalf("allocateExecutableMemory: %v", err)
	}
	if len(memory) != pageSize {
		t.Fatalf("allocation length = %d, want %d", len(memory), pageSize)
	}

	memory[0] = 0x5a
	if err := protectExecutableMemory(memory, memoryRead); err != nil {
		_ = freeExecutableMemory(memory)
		t.Fatalf("protect read-only: %v", err)
	}
	if err := protectExecutableMemory(memory, memoryRead|memoryWrite); err != nil {
		_ = freeExecutableMemory(memory)
		t.Fatalf("restore read-write: %v", err)
	}
	if memory[0] != 0x5a {
		_ = freeExecutableMemory(memory)
		t.Fatalf("memory contents changed: got %#x", memory[0])
	}
	if err := freeExecutableMemory(memory); err != nil {
		t.Fatalf("freeExecutableMemory: %v", err)
	}
}
