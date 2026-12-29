//go:build unix && !linux && !darwin

package localfs

import "os"

func renameExclusive(*os.Root, string, string) error { return errNotSupported }
