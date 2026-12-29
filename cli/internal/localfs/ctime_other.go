//go:build !(linux || openbsd || dragonfly || darwin || freebsd || netbsd)

package localfs

import "io/fs"

// ChangeTime returns the inode change time in nanoseconds, or 0 when it is unknown.
func ChangeTime(fs.FileInfo) int64 { return 0 }
