// Package storage keeps encrypted chunks on the filesystem, addressed only by validated IDs.
package storage

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"pavilion/server/internal/fsutil"
)

// MinSweepAge protects directories and objects whose database row does not exist yet.
const MinSweepAge = 24 * time.Hour

const (
	tmpDir = ".tmp"
	marker = ".pavilion-instance"
	// Only contents that a person deleted get this name in the temporary directory.
	deletedPrefix = "deleted-"
)

var (
	ErrInvalidID  = errors.New("invalid content ID or chunk index")
	ErrNotFound   = errors.New("content or chunk not found")
	ErrExists     = errors.New("content already exists")
	ErrIncomplete = errors.New("stored chunks do not match the expected count and sizes")
	ErrSize       = errors.New("chunk length does not match")
	ErrChecksum   = errors.New("chunk checksum does not match")
	ErrDetached   = errors.New("storage_path has lost its instance marker; is the disk still mounted?")
)

// Store is safe for concurrent use.
type Store struct {
	objects string
	uploads string
	locks   keyedLocks
	content keyedLocks
	rename  func(from, to string) error
	missing sync.Map
	kept    sync.Map
	// instance is set once a marker was found or written; the marker must then stay in place.
	instance atomic.Pointer[string]
}

// Usage counts stored bytes, including unreferenced contents.
type Usage struct {
	ObjectBytes int64
	UploadBytes int64
	Objects     int64
}

type SweepResult struct {
	Uploads   int
	TempFiles int
}

// ReferencedFunc reports whether an uploads row still uses the ID.
type ReferencedFunc func(ctx context.Context, contentID string) (bool, error)

// New opens the directories and creates them when they are missing.
func New(objects, uploads string) (*Store, error) {
	for _, dir := range []string{filepath.Join(objects, tmpDir), filepath.Join(uploads, tmpDir)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	return View(objects, uploads), nil
}

// View opens the directories without creating anything, for commands that only read.
func View(objects, uploads string) *Store {
	return &Store{objects: objects, uploads: uploads, rename: os.Rename}
}

// Instance returns the ID in the marker file, or "" when there is none.
func (s *Store) Instance() (string, error) {
	data, err := os.ReadFile(filepath.Join(s.objects, marker))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(data))
	if !ValidID(id) {
		return "", fmt.Errorf("%s does not contain an instance ID", filepath.Join(s.objects, marker))
	}
	s.instance.Store(&id)
	return id, nil
}

// SetInstance replaces the marker file.
func (s *Store) SetInstance(id string) error {
	if !ValidID(id) {
		return ErrInvalidID
	}
	tmp, err := os.CreateTemp(filepath.Join(s.objects, tmpDir), "marker-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(id + "\n")
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(s.objects, marker)); err != nil {
		return err
	}
	s.instance.Store(&id)
	return fsutil.SyncDir(s.objects)
}

// attached fails when the marker is gone, because an unmounted disk looks like an empty directory.
func (s *Store) attached() error {
	if s.instance.Load() != nil && !exists(filepath.Join(s.objects, marker)) {
		return ErrDetached
	}
	return nil
}

// CleanTemp removes temporary files of uploads; only call it at startup, while nothing else uses the store.
func (s *Store) CleanTemp() error {
	_, err := cleanTemp(s.uploads, time.Now().Add(time.Hour))
	return err
}

// TempDir is on the data disk and is emptied at startup.
func (s *Store) TempDir() string { return filepath.Join(s.uploads, tmpDir) }

// ValidID reports whether id is 32 lowercase hex characters.
func ValidID(id string) bool {
	return len(id) == 32 && isHex(id)
}

func isHex(s string) bool {
	for i := range len(s) {
		if c := s[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (s *Store) objectDir(id string) string {
	return filepath.Join(s.objects, id[:2], id[2:4], id)
}

func (s *Store) uploadDir(id string) string {
	return filepath.Join(s.uploads, id)
}

// keyedLocks has one lock per ID, so that a long copy of one content never delays another.
type keyedLocks struct {
	mu   sync.Mutex
	held map[string]*keyedLock
}

type keyedLock struct {
	sync.Mutex
	users int
}

func (k *keyedLocks) lock(id string) (unlock func()) {
	k.mu.Lock()
	if k.held == nil {
		k.held = map[string]*keyedLock{}
	}
	l := k.held[id]
	if l == nil {
		l = &keyedLock{}
		k.held[id] = l
	}
	l.users++
	k.mu.Unlock()
	l.Lock()
	return func() {
		l.Unlock()
		k.mu.Lock()
		defer k.mu.Unlock()
		if l.users--; l.users == 0 {
			delete(k.held, id)
		}
	}
}

// LockContent serializes combined file and database changes of one content; never call it inside a transaction.
func (s *Store) LockContent(id string) (unlock func()) { return s.content.lock(id) }

// Begin creates the directory for a new upload; an empty one left by a crash is reused; never call it inside a transaction.
func (s *Store) Begin(contentID string) error {
	if !ValidID(contentID) {
		return ErrInvalidID
	}
	defer s.locks.lock(contentID)()
	if exists(s.objectDir(contentID)) {
		return ErrExists
	}
	dir := s.uploadDir(contentID)
	if err := os.Mkdir(dir, 0o700); errors.Is(err, fs.ErrExist) {
		if entries, err := os.ReadDir(dir); err != nil || len(entries) > 0 {
			return ErrExists
		}
		// An old leftover directory must not be swept before its uploads row exists.
		if err := touch(dir); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return fsutil.SyncDir(s.uploads)
}

// Staged is a verified chunk on disk that does not belong to an upload yet.
type Staged struct {
	store *Store
	path  string
}

// Discard removes the temporary file; it does nothing after a successful Publish.
func (c *Staged) Discard() { os.Remove(c.path) }

// Stage durably stores exactly size bytes with hash sum in a temporary file.
func (s *Store) Stage(r io.Reader, size int64, sum [sha256.Size]byte) (*Staged, error) {
	tmp, err := os.CreateTemp(filepath.Join(s.uploads, tmpDir), "chunk-*")
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(r, size+1))
	switch {
	case err != nil:
	case n != size:
		err = ErrSize
	case subtle.ConstantTimeCompare(hash.Sum(nil), sum[:]) != 1:
		err = ErrChecksum
	default:
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	return &Staged{store: s, path: tmp.Name()}, nil
}

// Publish makes the staged chunk part of an upload, replacing any previous one.
func (c *Staged) Publish(contentID string, index int) error {
	if !ValidID(contentID) || index < 0 {
		return ErrInvalidID
	}
	s := c.store
	defer s.locks.lock(contentID)()
	dir := s.uploadDir(contentID)
	// Commit prefers the object directory, so a chunk written next to it would be lost.
	if !exists(dir) || exists(s.objectDir(contentID)) {
		return ErrNotFound
	}
	if err := os.Rename(c.path, filepath.Join(dir, strconv.Itoa(index))); err != nil {
		return err
	}
	return fsutil.SyncDir(dir)
}

// Reopen undoes a Commit that was not registered; the caller must know that the object is its own.
func (s *Store) Reopen(contentID string) error {
	if !ValidID(contentID) {
		return ErrInvalidID
	}
	defer s.locks.lock(contentID)()
	from, to := s.objectDir(contentID), s.uploadDir(contentID)
	if !exists(from) {
		return ErrNotFound
	}
	if exists(to) {
		return ErrExists
	}
	if err := s.move(from, to, s.objects, s.uploads); err != nil {
		return err
	}
	return errors.Join(fsutil.SyncDir(s.uploads), fsutil.SyncDir(filepath.Dir(from)))
}

// Matches reports whether a committed chunk has exactly this size and hash.
func (s *Store) Matches(contentID string, index int, size int64, sum [sha256.Size]byte) (bool, error) {
	f, n, err := s.OpenChunk(contentID, index)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return false, err
	}
	return n == size && subtle.ConstantTimeCompare(hash.Sum(nil), sum[:]) == 1, nil
}

// Commit moves an upload whose chunk i is exactly sizes[i] bytes to the object store; repeating it is safe.
func (s *Store) Commit(contentID string, sizes []int64) error {
	if !ValidID(contentID) {
		return ErrInvalidID
	}
	defer s.locks.lock(contentID)()

	if err := s.attached(); err != nil {
		return err
	}
	from, to := s.uploadDir(contentID), s.objectDir(contentID)
	if exists(to) {
		// A crash after the move leaves the object in place for the client's retry.
		if err := checkComplete(to, sizes); err != nil {
			return err
		}
		if err := touch(to); err != nil {
			return err
		}
		if !exists(from) {
			return nil
		}
		return retire(from, s.uploads)
	}
	if err := checkComplete(from, sizes); err != nil {
		return err
	}
	parent := filepath.Dir(to)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	// Protects a crashed commit from check -delete-unreferenced and tells the object from an earlier one with its ID.
	if err := touch(from); err != nil {
		return err
	}
	if err := s.move(from, to, s.uploads, s.objects); err != nil {
		return err
	}
	return errors.Join(
		fsutil.SyncDir(parent),
		fsutil.SyncDir(filepath.Dir(parent)),
		fsutil.SyncDir(s.objects),
		fsutil.SyncDir(s.uploads),
	)
}

func (s *Store) move(from, to, fromRoot, toRoot string) error {
	err := s.rename(from, to)
	if errors.Is(err, syscall.EXDEV) {
		return copyAcross(from, to, fromRoot, toRoot)
	}
	return err
}

func copyAcross(from, to, fromRoot, toRoot string) error {
	tmp, err := os.MkdirTemp(filepath.Join(toRoot, tmpDir), "move-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := fsutil.CopyFile(filepath.Join(from, e.Name()), filepath.Join(tmp, e.Name())); err != nil {
			return err
		}
	}
	if err := fsutil.SyncDir(tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, to); err != nil {
		return err
	}
	if err := fsutil.SyncDir(filepath.Dir(to)); err != nil {
		return err
	}
	return retire(from, fromRoot)
}

// retire removes dir so that a crash never leaves it half deleted under its own name.
func retire(dir, root string) error {
	tmp, err := os.MkdirTemp(filepath.Join(root, tmpDir), "old-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.Rename(dir, filepath.Join(tmp, "dir")); err != nil {
		return err
	}
	return fsutil.SyncDir(filepath.Dir(dir))
}

func checkComplete(dir string, sizes []int64) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if len(entries) != len(sizes) {
		return ErrIncomplete
	}
	for _, e := range entries {
		n, err := strconv.Atoi(e.Name())
		if err != nil || n < 0 || n >= len(sizes) || strconv.Itoa(n) != e.Name() || !e.Type().IsRegular() {
			return ErrIncomplete
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if info.Size() != sizes[n] {
			return ErrIncomplete
		}
	}
	return nil
}

// OpenChunk opens a committed chunk for reading and returns its length.
func (s *Store) OpenChunk(contentID string, index int) (*os.File, int64, error) {
	if !ValidID(contentID) || index < 0 {
		return nil, 0, ErrInvalidID
	}
	f, err := os.Open(filepath.Join(s.objectDir(contentID), strconv.Itoa(index)))
	if errors.Is(err, fs.ErrNotExist) {
		if err := s.attached(); err != nil {
			return nil, 0, err
		}
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

// FirstMiss reports whether the content is noticed as missing for the first time since the start.
func (s *Store) FirstMiss(contentID string) bool {
	_, seen := s.missing.LoadOrStore(contentID, struct{}{})
	return !seen
}

// FirstKept reports whether the content is kept despite its release for the first time since the start.
func (s *Store) FirstKept(contentID string) bool {
	_, seen := s.kept.LoadOrStore(contentID, struct{}{})
	return !seen
}

// Verify checks that a committed content has exactly the given chunk sizes.
func (s *Store) Verify(contentID string, sizes []int64) error {
	if !ValidID(contentID) {
		return ErrInvalidID
	}
	return checkComplete(s.objectDir(contentID), sizes)
}

// HasObject reports whether a directory for the content exists.
func (s *Store) HasObject(contentID string) bool {
	return ValidID(contentID) && exists(s.objectDir(contentID))
}

// Objects calls fn for every stored content until fn returns false.
func (s *Store) Objects(fn func(contentID string) bool) error {
	err := s.eachObject(func(id, _ string) error {
		if !fn(id) {
			return errStop
		}
		return nil
	})
	if errors.Is(err, errStop) || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

var errStop = errors.New("stop")

// ObjectTime returns when the content was committed.
func (s *Store) ObjectTime(contentID string) (time.Time, error) {
	if !ValidID(contentID) {
		return time.Time{}, ErrInvalidID
	}
	info, err := os.Stat(s.objectDir(contentID))
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, errors.Join(s.attached(), ErrNotFound)
	}
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime(), nil
}

// ObjectSize returns the stored bytes of a content.
func (s *Store) ObjectSize(ctx context.Context, contentID string) (n int64, err error) {
	if !ValidID(contentID) {
		return 0, ErrInvalidID
	}
	err = addSize(ctx, s.objectDir(contentID), &n)
	return n, err
}

// Delete removes a committed content; only a deletion that a person asked for may lead here.
func (s *Store) Delete(contentID string) error {
	if !ValidID(contentID) {
		return ErrInvalidID
	}
	if err := s.attached(); err != nil {
		return err
	}
	defer s.locks.lock(contentID)()
	dir := s.objectDir(contentID)
	if !exists(dir) {
		return nil
	}
	// The rename makes the deletion complete even when a crash interrupts the removal of the chunks.
	away := filepath.Join(s.objects, tmpDir, deletedPrefix+contentID)
	if err := errors.Join(os.MkdirAll(filepath.Dir(away), 0o700), os.RemoveAll(away)); err != nil {
		return err
	}
	if err := os.Rename(dir, away); err != nil {
		return err
	}
	if err := fsutil.SyncDir(filepath.Dir(dir)); err != nil {
		return err
	}
	return os.RemoveAll(away)
}

// CleanDeleted finishes interrupted deletions; run it periodically.
func (s *Store) CleanDeleted() error {
	entries, err := os.ReadDir(filepath.Join(s.objects, tmpDir))
	if err != nil {
		return err
	}
	for _, e := range entries {
		id, ok := strings.CutPrefix(e.Name(), deletedPrefix)
		if !ok || !ValidID(id) {
			continue
		}
		if err := s.remove(id, filepath.Join(s.objects, tmpDir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// Abort removes an unfinished upload; a missing one is not an error.
func (s *Store) Abort(contentID string) error {
	if !ValidID(contentID) {
		return ErrInvalidID
	}
	return s.remove(contentID, s.uploadDir(contentID))
}

func (s *Store) remove(id, dir string) error {
	defer s.locks.lock(id)()
	return os.RemoveAll(dir)
}

// Usage walks both directories, so callers should not run it on every request.
func (s *Store) Usage(ctx context.Context) (Usage, error) {
	var u Usage
	err := s.eachObject(func(_, dir string) error {
		u.Objects++
		return addSize(ctx, dir, &u.ObjectBytes)
	})
	if err != nil {
		return Usage{}, err
	}
	if err := addSize(ctx, s.uploads, &u.UploadBytes); err != nil {
		return Usage{}, err
	}
	return u, nil
}

func addSize(ctx context.Context, root string, total *int64) error {
	return filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		// Files may disappear while walking a live store.
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		*total += info.Size()
		return nil
	})
}

// SweepUploads removes old upload directories without a row and old temporary files, but never an object.
func (s *Store) SweepUploads(ctx context.Context, referenced ReferencedFunc) (SweepResult, error) {
	var res SweepResult
	cutoff := time.Now().Add(-MinSweepAge)
	entries, err := os.ReadDir(s.uploads)
	if err != nil {
		return res, err
	}
	for _, e := range entries {
		if !e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		removed, err := s.sweepDir(ctx, e.Name(), s.uploadDir(e.Name()), cutoff, referenced)
		if removed {
			res.Uploads++
		}
		if err != nil {
			return res, err
		}
	}
	res.TempFiles, err = cleanTemp(s.uploads, cutoff)
	return res, err
}

// CleanObjectTemp removes copies that crashed commits left beside the objects.
func (s *Store) CleanObjectTemp() error {
	_, err := cleanTemp(s.objects, time.Now().Add(-MinSweepAge))
	return err
}

func cleanTemp(root string, cutoff time.Time) (removed int, err error) {
	entries, err := os.ReadDir(filepath.Join(root, tmpDir))
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, tmpDir, e.Name())); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

func (s *Store) sweepDir(ctx context.Context, id, dir string, cutoff time.Time, referenced ReferencedFunc) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	defer s.locks.lock(id)()
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.ModTime().After(cutoff) {
		return false, nil
	}
	used, err := referenced(ctx, id)
	if err != nil {
		return false, fmt.Errorf("check references: %w", err)
	}
	if used {
		return false, nil
	}
	return true, os.RemoveAll(dir)
}

func (s *Store) eachObject(fn func(id, dir string) error) error {
	outer, err := os.ReadDir(s.objects)
	if err != nil {
		return err
	}
	for _, a := range outer {
		if !isShard(a) {
			continue
		}
		middle, err := os.ReadDir(filepath.Join(s.objects, a.Name()))
		if err != nil {
			return err
		}
		for _, b := range middle {
			if !isShard(b) {
				continue
			}
			dir := filepath.Join(s.objects, a.Name(), b.Name())
			ids, err := os.ReadDir(dir)
			if err != nil {
				return err
			}
			for _, e := range ids {
				id := e.Name()
				if !e.IsDir() || !ValidID(id) || id[:4] != a.Name()+b.Name() {
					continue
				}
				if err := fn(id, filepath.Join(dir, id)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func isShard(e fs.DirEntry) bool {
	return e.IsDir() && len(e.Name()) == 2 && isHex(e.Name())
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func touch(path string) error {
	now := time.Now()
	return os.Chtimes(path, now, now)
}
