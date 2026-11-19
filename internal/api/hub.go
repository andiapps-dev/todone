package api

import (
	"sync"
)

// Hub fans change notifications out to each user's open event streams. It is
// in-process, which is right for a single replica; a second replica would need
// Postgres LISTEN/NOTIFY behind the same interface. Events are only a nudge to
// pull, so dropping one (full buffer, dropped connection) delays an update but
// never loses data.
type Hub struct {
	mu   sync.Mutex
	subs map[string]map[*Sub]struct{}
}

type Sub struct {
	C chan []byte
}

const (
	subBuffer      = 32
	maxStreamsUser = 10
)

func NewHub() *Hub { return &Hub{subs: map[string]map[*Sub]struct{}{}} }

// Subscribe registers a stream for a user. It returns nil when the user
// already has too many open streams (a runaway client must not exhaust us).
func (h *Hub) Subscribe(userID string) (*Sub, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs[userID]) >= maxStreamsUser {
		return nil, nil
	}
	s := &Sub{C: make(chan []byte, subBuffer)}
	if h.subs[userID] == nil {
		h.subs[userID] = map[*Sub]struct{}{}
	}
	h.subs[userID][s] = struct{}{}
	return s, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs[userID], s)
		if len(h.subs[userID]) == 0 {
			delete(h.subs, userID)
		}
	}
}

// Publish never blocks: a slow reader just misses nudges.
func (h *Hub) Publish(userID string, msg []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs[userID] {
		select {
		case s.C <- msg:
		default:
		}
	}
}

// Streams reports how many streams a user has open (for tests and metrics).
func (h *Hub) Streams(userID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs[userID])
}
