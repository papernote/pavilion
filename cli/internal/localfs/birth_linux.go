package localfs

import (
	"os"

	"golang.org/x/sys/unix"
)

// BirthTime returns the creation time of an inode in nanoseconds, or 0 when it is unknown.
func BirthTime(root *os.Root, name string) int64 {
	f, err := root.Open(name)
	if err != nil {
		return 0
	}
	defer f.Close()
	var st unix.Statx_t
	if err := unix.Statx(int(f.Fd()), "", unix.AT_EMPTY_PATH, unix.STATX_BTIME, &st); err != nil || st.Mask&unix.STATX_BTIME == 0 {
		return 0
	}
	return st.Btime.Sec*1e9 + int64(st.Btime.Nsec)
}
