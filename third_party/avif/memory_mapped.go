// Changed for Camus: this file is new (see third_party/README.md of Camus).

//go:build linux || darwin

package avif

import (
	"syscall"

	"github.com/tetratelabs/wazero/experimental"
)

// memoryAllocator gives a module a linear memory of its own pages, mapped from the system: the address space of its
// largest size is reserved at once, and as it grows, the pages it needs are made usable. It grows without a copy, it is
// no work for the garbage collector, and closing the module gives it back to the system at once.
var memoryAllocator experimental.MemoryAllocator = experimental.MemoryAllocatorFunc(allocateMapped)

// allocateMapped reserves max bytes of address space; where the system refuses, the memory is a slice of Go, as
// without an allocator.
func allocateMapped(capacity, maxBytes uint64) experimental.LinearMemory {
	if maxBytes == 0 || maxBytes > 1<<40 {
		return &sliceMemory{buf: make([]byte, 0, capacity)}
	}
	reserved, err := syscall.Mmap(-1, 0, int(maxBytes), syscall.PROT_NONE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		return &sliceMemory{buf: make([]byte, 0, capacity)}
	}
	return &mappedMemory{reserved: reserved}
}

// mappedMemory is a linear memory in pages mapped from the system (see memoryAllocator).
type mappedMemory struct {
	reserved []byte // the address space of the largest size, of which the first usable bytes can be read and written
	usable   int
}

// Reallocate makes the first size bytes usable and returns them; nil where the system refuses (the module's memory.grow
// fails, as wazero documents).
func (m *mappedMemory) Reallocate(size uint64) []byte {
	if m.reserved == nil || size > uint64(len(m.reserved)) {
		return nil
	}
	if want := int(size); want > m.usable {
		// sizes are whole pages of WebAssembly (64 KiB), and so whole pages of the system
		if err := syscall.Mprotect(m.reserved[m.usable:want], syscall.PROT_READ|syscall.PROT_WRITE); err != nil {
			return nil
		}
		m.usable = want
	}
	return m.reserved[:size]
}

// Free gives the pages back to the system.
func (m *mappedMemory) Free() {
	if m.reserved != nil {
		_ = syscall.Munmap(m.reserved)
		m.reserved, m.usable = nil, 0
	}
}

// sliceMemory is a linear memory in a slice of Go, for a system that maps no memory for it.
type sliceMemory struct{ buf []byte }

func (m *sliceMemory) Reallocate(size uint64) []byte {
	if grow := int(size) - len(m.buf); grow > 0 {
		m.buf = append(m.buf, make([]byte, grow)...)
	}
	return m.buf[:size]
}

func (m *sliceMemory) Free() { m.buf = nil }
