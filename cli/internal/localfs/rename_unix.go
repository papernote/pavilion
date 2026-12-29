//go:build linux || darwin

package localfs

import (
	"os"
	"path"
)

func renameExclusive(root *os.Root, from, to string) error {
	fromDir, err := root.Open(path.Dir(from))
	if err != nil {
		return err
	}
	defer fromDir.Close()
	toDir, err := root.Open(path.Dir(to))
	if err != nil {
		return err
	}
	defer toDir.Close()
	err = renameAt(int(fromDir.Fd()), path.Base(from), int(toDir.Fd()), path.Base(to))
	if unsupported(err) {
		return errNotSupported
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}
