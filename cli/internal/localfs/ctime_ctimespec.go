//go:build darwin || freebsd || netbsd

package localfs

import (
	"io/fs"
	"syscall"
)

// ChangeTime returns the inode change time in nanoseconds, or 0 when it is unknown.
func ChangeTime(info fs.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return st.Ctimespec.Nano()
	}
	return 0
}
