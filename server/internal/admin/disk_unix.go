//go:build linux || darwin

package admin

import "syscall"

// DiskSpace returns the free and total bytes of the filesystem that holds path.
func DiskSpace(path string) (free, total int64, err error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return 0, 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), int64(s.Blocks) * int64(s.Bsize), nil
}
