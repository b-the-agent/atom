package services

import (
	"sync"
	"time"
)

const signedOutMemory = time.Hour

// SignedOut remembers sessions that just ended so their open sockets and event
// streams close at the next recheck; session stores can't be asked whether a
// session still exists.
type SignedOut struct {
	mu sync.Mutex
	at map[string]time.Time
}

func (s *SignedOut) Add(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	for id, at := range s.at {
		if now.Sub(at) > signedOutMemory {
			delete(s.at, id)
		}
	}

	s.at[sessionID] = now
}

func (s *SignedOut) Has(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, ok := s.at[sessionID]

	return ok
}
