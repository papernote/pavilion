package files

import (
	"context"
	"sync"
)

// Slots limits how many operations of one user run at the same time.
type Slots struct {
	max   int
	mu    sync.Mutex
	users map[string]*slot
}

type slot struct {
	busy  chan struct{}
	users int
}

func NewSlots(max int) *Slots { return &Slots{max: max, users: map[string]*slot{}} }

func (s *Slots) enter(userID string) (*slot, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.users[userID]
	if u == nil {
		u = &slot{busy: make(chan struct{}, s.max)}
		s.users[userID] = u
	}
	u.users++
	return u, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if u.users--; u.users == 0 {
			delete(s.users, userID)
		}
	}
}

// Try takes a slot if one is free.
func (s *Slots) Try(userID string) (release func(), ok bool) {
	u, leave := s.enter(userID)
	select {
	case u.busy <- struct{}{}:
		return func() { <-u.busy; leave() }, true
	default:
		leave()
		return nil, false
	}
}

// Wait takes a slot as soon as one is free.
func (s *Slots) Wait(ctx context.Context, userID string) (release func(), err error) {
	u, leave := s.enter(userID)
	select {
	case u.busy <- struct{}{}:
		return func() { <-u.busy; leave() }, nil
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}
