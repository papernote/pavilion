//go:build darwin || freebsd || netbsd

package localfs

import (
	"os"
	"syscall"
)

// BirthTime returns the creation time of an inode in nanoseconds, or 0 when it is unknown.
func BirthTime(root *os.Root, name string) int64 {
	info, err := root.Lstat(name)
	if err != nil {
		return 0
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Birthtimespec.Sec > 0 {
		return st.Birthtimespec.Nano()
	}
	return 0
}
