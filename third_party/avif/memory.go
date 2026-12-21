// Changed for Camus: this file is new (see third_party/README.md of Camus).

package avif

import (
	"context"

	"github.com/tetratelabs/wazero/experimental"
)

// withMemory has the module instantiated with ctx keep its linear memory where memoryAllocator puts it: outside the
// heap of Go where the system lets it (see memory_mapped.go). Without an allocator wazero keeps the memory in a slice
// of Go, which it appends to at each growth: an encoding of a photo 1920 pixels wide grew it to some hundred megabytes
// in many steps, each a new slice and a copy, and two encodings at a time took more than half a gigabyte of the heap,
// which went back to the system only after the garbage collector found it. The module's memory goes back to the
// system when it is closed: what is read from it must be copied before.
func withMemory(ctx context.Context) context.Context {
	if memoryAllocator == nil {
		return ctx
	}
	return experimental.WithMemoryAllocator(ctx, memoryAllocator)
}
