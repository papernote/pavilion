package localfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	"pavilion/cli/internal/crypto"
)

// ErrExists means that the destination is taken and was left alone.
var ErrExists = errors.New("already exists")

// ErrReplaced means that the destination is no longer the file that was to be overwritten.
var ErrReplaced = errors.New("changed in the meantime and was kept")

var errNotSupported = errors.New("not supported by this filesystem")

// MakeDirs creates a slash-separated path below root and refuses to pass through symbolic links.
func MakeDirs(root *os.Root, dir string) error {
	if dir == "." || dir == "" {
		return nil
	}
	if err := MakeDirs(root, path.Dir(dir)); err != nil {
		return err
	}
	if err := root.Mkdir(dir, 0o777); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := root.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s exists and is not a folder", dir)
	}
	return nil
}

// Temp is a complete and durable file next to its destination, waiting to be published.
type Temp struct {
	root *os.Root
	name string
	Info fs.FileInfo
}

// TempOptions describe the finished file; without a Mode the usual permissions for new files apply.
type TempOptions struct {
	Modified time.Time
	Mode     *fs.FileMode
	// Owner lets its holder recognize files that it left behind.
	Owner crypto.ID
}

// IsTempOf reports whether name is a temporary file that was written with this owner.
func IsTempOf(owner crypto.ID, name string) bool {
	id, ok := strings.CutPrefix(name, tempPrefix(owner))
	id, tmp := strings.CutSuffix(id, ".tmp")
	_, err := crypto.ParseID(id)
	return ok && tmp && err == nil && owner != crypto.ID{}
}

func tempPrefix(owner crypto.ID) string { return ReservedPrefix + owner.String() + "-" }

// WriteTemp creates a private temporary file in dir and removes it again unless write succeeds.
func WriteTemp(root *os.Root, dir string, o TempOptions, write func(io.Writer) error) (*Temp, error) {
	t := &Temp{root: root, name: path.Join(dir, tempPrefix(o.Owner)+crypto.NewID().String()+".tmp")}
	f, err := root.OpenFile(t.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return nil, err
	}
	// The still empty file reveals the permissions that the umask leaves.
	info, err := f.Stat()
	if err == nil {
		err = tolerate(f.Chmod(0o600))
	}
	if err == nil {
		err = write(f)
	}
	if err = errors.Join(err, f.Close()); err == nil {
		mode := info.Mode().Perm()
		if o.Mode != nil {
			mode = o.Mode.Perm()
		}
		err = t.finish(o.Modified, mode)
	}
	if err != nil {
		t.Discard()
		return nil, err
	}
	return t, nil
}

// finish syncs last, so that the times and permissions are as durable as the content.
func (t *Temp) finish(modified time.Time, mode fs.FileMode) error {
	if !modified.IsZero() {
		if err := tolerate(t.root.Chtimes(t.name, modified, modified)); err != nil {
			return err
		}
	}
	f, err := t.root.OpenFile(t.name, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if err = tolerate(f.Chmod(mode)); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	t.Info, err = t.root.Lstat(t.name)
	return err
}

// tolerate ignores that a filesystem has no permissions or times to set, as on FAT and some network mounts.
func tolerate(err error) error {
	if errors.Is(err, errors.ErrUnsupported) || errors.Is(err, fs.ErrPermission) {
		return nil
	}
	return err
}

func (t *Temp) Discard() { t.root.Remove(t.name) }

// Publish moves the file to dst and fails with ErrExists if something is there.
func (t *Temp) Publish(dst string) error {
	defer t.Discard()
	return MoveNew(t.root, t.name, dst)
}

// Replace moves the file over dst, unless dst is no longer the file described by seen.
func (t *Temp) Replace(dst string, seen fs.FileInfo) error {
	defer t.Discard()
	now, err := t.root.Lstat(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return MoveNew(t.root, t.name, dst)
	}
	if err != nil {
		return err
	}
	if !now.Mode().IsRegular() || !os.SameFile(now, seen) || now.Size() != seen.Size() ||
		!now.ModTime().Equal(seen.ModTime()) || ChangeTime(now) != ChangeTime(seen) {
		return fmt.Errorf("%s %w", dst, ErrReplaced)
	}
	return t.root.Rename(t.name, dst)
}

// MoveNew renames a file and never overwrites.
func MoveNew(root *os.Root, from, to string) error {
	err := renameExclusive(root, from, to)
	if errors.Is(err, errNotSupported) {
		err = moveByLink(root, from, to)
	}
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s %w", to, ErrExists)
	}
	return err
}

// moveByLink is atomic about the destination, but only narrows the window for a new file at the source.
func moveByLink(root *os.Root, from, to string) error {
	if err := root.Link(from, to); err == nil {
		linked, err := root.Lstat(to)
		if err != nil {
			return err
		}
		now, err := root.Lstat(from)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && !os.SameFile(linked, now)) {
			return nil
		}
		if err != nil {
			return err
		}
		return root.Remove(from)
	} else if errors.Is(err, fs.ErrExist) || errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if _, err := root.Lstat(to); err == nil {
		return fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return root.Rename(from, to)
}

// RemoveDir removes an empty directory and never a file.
func RemoveDir(root *os.Root, dir string) error {
	err := removeDir(root, dir)
	if err != nil {
		return &fs.PathError{Op: "remove folder", Path: dir, Err: err}
	}
	return nil
}

// The years 1 to 9999.
const minModified, maxModified = -62135596799999, 253402300799999

// ModTime converts untrusted metadata; an absent or absurd value gives the zero time.
func ModTime(ms *int64) time.Time {
	if ms == nil || *ms < minModified || *ms > maxModified {
		return time.Time{}
	}
	return time.UnixMilli(*ms)
}

// Modified is the inverse of ModTime; an absurd time gives nil, because the web app rejects such metadata.
func Modified(t time.Time) *int64 {
	if t.Before(time.UnixMilli(minModified)) || t.After(time.UnixMilli(maxModified)) {
		return nil
	}
	ms := t.UnixMilli()
	return &ms
}
