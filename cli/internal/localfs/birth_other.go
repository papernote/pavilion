//go:build !(linux || darwin || freebsd || netbsd)

package localfs

import "os"

// BirthTime returns the creation time of an inode in nanoseconds, or 0 when it is unknown.
func BirthTime(*os.Root, string) int64 { return 0 }
