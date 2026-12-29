//go:build !linux && !darwin

package admin

import "errors"

// DiskSpace is not available on this platform.
func DiskSpace(string) (free, total int64, err error) { return 0, 0, errors.ErrUnsupported }
