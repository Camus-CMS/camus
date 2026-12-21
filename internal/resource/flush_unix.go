//go:build unix

package resource

import (
	"os"
	"syscall"
)

// Flush writes a file's content (or, for a directory, its names) through to the disk, so that it survives a crash. It
// calls fsync(2) itself rather than File.Sync, which on macOS asks for F_FULLFSYNC: many times slower (publishing
// writes a file per changed page) and more than fsync does on Linux, where Camus runs in production.
func Flush(file *os.File) error { return syscall.Fsync(int(file.Fd())) }
