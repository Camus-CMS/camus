// Changed for Camus: this file is new (see third_party/README.md of Camus).

//go:build !linux && !darwin

package avif

import "github.com/tetratelabs/wazero/experimental"

// memoryAllocator is none on a system other than Linux and macOS: wazero keeps the memory of a module in a slice of Go.
var memoryAllocator experimental.MemoryAllocator
