package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/files"
)

const (
	spoolMemory = 1 << 20
	// maxListMemory bounds the lists that wait in memory for slow clients; more of them go to files.
	maxListMemory = 64 << 20
	// The files of all lists together may use this much, and at most a tenth of the free space.
	maxSpoolBytes = 2 << 30
	// Public lists get their own budget so that visitors cannot starve users.
	maxPublicBytes = 512 << 20
	publicQueries  = 2

	userQueries  = 2
	queryWait    = 10 * time.Second
	queryLimit   = 2 * time.Minute
	userFiles    = 2
	maxDirect    = 4
	directLimit  = time.Minute
	minSendRate  = 128 << 10
	minSendLimit = 2 * time.Minute

	nodeChangeRate  = 100
	nodeChangeBurst = 5000
)

var (
	errNoSpace  = errors.New("no space for the list")
	errListBusy = RateLimited(5 * time.Second)
)

// spooler separates reading a list from sending it, so that a slow client holds no database snapshot.
type spooler struct {
	dir     string
	budget  func(used int64) int64
	queries *files.Slots
	// allQueries limits the queries of everyone together where it is set.
	allQueries *files.Slots
	files      *files.Slots
	// Direct lists hold a database connection each, so they are limited per user and in total.
	directUser *files.Slots
	direct     chan struct{}
	memory     memoryBudget

	mu    sync.Mutex
	used  int64
	users map[string]int64
}

func newSpooler(dir string, maxBytes int64) *spooler {
	return &spooler{
		dir: dir, queries: files.NewSlots(userQueries), files: files.NewSlots(userFiles),
		directUser: files.NewSlots(1), direct: make(chan struct{}, maxDirect), users: map[string]int64{},
		budget: func(used int64) int64 {
			free, _, err := admin.DiskSpace(dir)
			if err != nil {
				return maxBytes
			}
			return min(maxBytes, (free+used)/10)
		},
	}
}

// reserve fails with errNoSpace when waiting for other lists would not help.
func (s *spooler) reserve(userID string, own, n int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	budget := s.budget(s.used)
	switch {
	case own+n > budget/2:
		return errNoSpace
	case s.used+n > budget || s.users[userID]+n > budget/2:
		return errListBusy
	}
	s.used += n
	s.users[userID] += n
	return nil
}

func (s *spooler) free(userID string, n int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.used -= n
	if s.users[userID] -= n; s.users[userID] == 0 {
		delete(s.users, userID)
	}
}

// sendSpooled sends the JSON body that produce writes; produce must close its rows before it returns.
func (d *Deps) sendSpooled(w http.ResponseWriter, r *http.Request, produce func(ctx context.Context, out io.Writer) error) error {
	d.initSpools()
	return d.spool.send(w, r, caller(r).UserID, produce)
}

// sendPublic is sendSpooled for visitors without an account, who are told apart by their address.
func (d *Deps) sendPublic(w http.ResponseWriter, r *http.Request, produce func(ctx context.Context, out io.Writer) error) error {
	d.initSpools()
	return d.publicSpool.send(w, r, externalIPKey(ClientIP(r)), produce)
}

func (d *Deps) initSpools() {
	d.spoolOnce.Do(func() {
		d.spool = newSpooler(d.Store.TempDir(), maxSpoolBytes)
		d.publicSpool = newSpooler(d.Store.TempDir(), maxPublicBytes)
		d.publicSpool.allQueries = files.NewSlots(publicQueries)
	})
}

func (s *spooler) send(w http.ResponseWriter, r *http.Request, userID string, produce func(ctx context.Context, out io.Writer) error) error {
	l := &spooledList{spooler: s, userID: userID, w: w}
	defer l.close()
	if err := l.read(r.Context(), produce); err != nil {
		if l.sending {
			panic(http.ErrAbortHandler)
		}
		return err
	}
	if l.sending {
		return nil
	}
	release, err := l.keep()
	if err != nil {
		return err
	}
	defer release()
	l.start(min(minSendLimit+time.Duration(l.size()/minSendRate)*time.Second, chunkTransferLimit))
	w.Header().Set("Content-Length", strconv.FormatInt(l.size(), 10))
	if err := l.sendStored(); err != nil {
		panic(http.ErrAbortHandler)
	}
	return nil
}

// spooledList keeps the end of a list in memory and what came before in a temporary file.
type spooledList struct {
	spooler  *spooler
	userID   string
	w        http.ResponseWriter
	memory   []byte
	file     *os.File
	stored   int64
	reserved int64
	releases []func()
	sending  bool
}

func (l *spooledList) read(ctx context.Context, produce func(ctx context.Context, out io.Writer) error) error {
	waiting, stop := context.WithTimeout(ctx, queryWait)
	defer stop()
	release, err := l.spooler.queries.Wait(waiting, l.userID)
	if err != nil {
		return errListBusy
	}
	defer release()
	if all := l.spooler.allQueries; all != nil {
		release, err := all.Wait(waiting, "")
		if err != nil {
			return errListBusy
		}
		defer release()
	}
	ctx, cancel := context.WithTimeout(ctx, queryLimit)
	defer cancel()
	return produce(ctx, l)
}

func (l *spooledList) size() int64 { return l.stored + int64(len(l.memory)) }

func (l *spooledList) Write(p []byte) (int, error) {
	if l.sending {
		return l.w.Write(p)
	}
	if len(l.memory) > 0 && len(l.memory)+len(p) > spoolMemory {
		if err := l.store(); errors.Is(err, errNoSpace) {
			if err := l.sendDirectly(); err != nil {
				return 0, err
			}
			return l.w.Write(p)
		} else if err != nil {
			return 0, err
		}
	}
	l.memory = append(l.memory, p...)
	return len(p), nil
}

// store moves the memory to the file and leaves both unchanged when it fails.
func (l *spooledList) store() error {
	n := int64(len(l.memory))
	if l.file == nil {
		release, ok := l.spooler.files.Try(l.userID)
		if !ok {
			return errListBusy
		}
		l.releases = append(l.releases, release)
	}
	if err := l.spooler.reserve(l.userID, l.reserved, n); err != nil {
		return err
	}
	l.reserved += n
	if l.file == nil {
		f, err := os.CreateTemp(l.spooler.dir, "list-*")
		if err != nil {
			return errNoSpace
		}
		l.file = f
	}
	if _, err := l.file.WriteAt(l.memory, l.stored); err != nil {
		return errNoSpace
	}
	l.stored += n
	l.memory = l.memory[:0]
	return nil
}

// keep reserves the memory of a complete list, or moves it to the file.
func (l *spooledList) keep() (release func(), err error) {
	n := int64(cap(l.memory))
	if n <= smallMemory {
		return func() {}, nil
	}
	if l.spooler.memory.reserve(n, maxListMemory) {
		return func() { l.spooler.memory.give(n) }, nil
	}
	if err := l.store(); errors.Is(err, errNoSpace) {
		return nil, errListBusy
	} else if err != nil {
		return nil, err
	}
	l.memory = nil
	return func() {}, nil
}

// sendDirectly lets users on a full disk still list files, at the cost of a briefly held snapshot.
func (l *spooledList) sendDirectly() error {
	release, ok := l.spooler.directUser.Try(l.userID)
	if !ok {
		return errListBusy
	}
	l.releases = append(l.releases, release)
	select {
	case l.spooler.direct <- struct{}{}:
		l.releases = append(l.releases, func() { <-l.spooler.direct })
	default:
		return errListBusy
	}
	l.start(directLimit)
	return l.sendStored()
}

func (l *spooledList) start(limit time.Duration) {
	// Only test recorders lack deadlines, and they need none.
	http.NewResponseController(l.w).SetWriteDeadline(time.Now().Add(limit))
	l.w.Header().Set("Content-Type", "application/json")
	l.sending = true
}

func (l *spooledList) sendStored() error {
	if l.stored > 0 {
		if _, err := io.Copy(l.w, io.NewSectionReader(l.file, 0, l.stored)); err != nil {
			return err
		}
	}
	_, err := l.w.Write(l.memory)
	return err
}

func (l *spooledList) close() {
	if l.file != nil {
		l.file.Close()
		os.Remove(l.file.Name())
	}
	l.spooler.free(l.userID, l.reserved)
	for _, release := range l.releases {
		release()
	}
}

// limitNodeChanges is wide enough for bulk operations and sync, but stops endless loops.
func limitNodeChanges() Middleware {
	return limitRate(nodeChangeRate, nodeChangeBurst, func(r *http.Request) string { return caller(r).UserID })
}
