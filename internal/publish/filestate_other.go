//go:build !linux && !darwin

package publish

import "os"

// fileState names the state of a file: unknown here, so a blob is checked whenever it is opened.
func fileState(os.FileInfo) string { return "" }
