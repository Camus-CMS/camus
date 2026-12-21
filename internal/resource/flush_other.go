//go:build !unix

package resource

import "os"

// Flush writes a file's content through to the disk, so that it survives a crash (see flush_unix.go).
func Flush(file *os.File) error { return file.Sync() }
