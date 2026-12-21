package publish

import (
	"fmt"
	"os"
	"syscall"
)

// fileState names the state of a file: its device, inode, size and the times of its last change of content (mtime)
// and of anything about it (ctime), which nobody can set back. A file changed or replaced has another state.
func fileState(info os.FileInfo) string {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d:%d.%d:%d.%d", stat.Dev, stat.Ino, stat.Size, stat.Mtimespec.Sec,
		stat.Mtimespec.Nsec, stat.Ctimespec.Sec, stat.Ctimespec.Nsec)
}
