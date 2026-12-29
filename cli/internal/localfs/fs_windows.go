package localfs

import (
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Inode returns 0 when the platform offers no stable file identity.
func Inode(fs.FileInfo) uint64 { return 0 }

// SyncDir does nothing, because Windows cannot flush directories.
func SyncDir(*os.Root, string) error { return nil }

func fullPath(root *os.Root, name string) (*uint16, error) {
	return windows.UTF16PtrFromString(filepath.Join(root.Name(), filepath.FromSlash(name)))
}

func removeDir(root *os.Root, dir string) error {
	p, err := fullPath(root, dir)
	if err != nil {
		return err
	}
	return windows.RemoveDirectory(p)
}

// renameExclusive relies on MoveFileEx failing when the destination exists.
func renameExclusive(root *os.Root, from, to string) error {
	source, err := fullPath(root, from)
	if err != nil {
		return err
	}
	target, err := fullPath(root, to)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(source, target, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}
