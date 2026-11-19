// Package sim is ToDone's multi-user test framework: simulated users and
// devices (each with a local database, an offline queue and a skewed clock)
// make seeded-random edits, go offline, share and unshare lists, hit flaky
// networks and misbehave, against the real server. After every run the
// invariants in check.go are verified: convergence, privacy, authorization,
// structure and "no edit silently lost". Any failure is replayable from its
// seed.
//
// Clients talk to the server through the Server interface, so the same
// simulations can later run over HTTP against the deployed API.
package sim

import (
	"context"
	"errors"
	"math/rand"
	"sync"

	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

// Server is the sync surface a device uses. *store.Store implements it.
type Server interface {
	Push(ctx context.Context, userID string, changes []merge.Change) ([]store.ChangeResult, error)
	Pull(ctx context.Context, userID string, cursors map[string]int64) (store.PullResult, error)
}

// Admin is the online-only management surface (sharing, conflict inbox).
type Admin interface {
	SetMember(ctx context.Context, ownerID, listID, userID, role string) error
	RemoveMember(ctx context.Context, actorID, listID, userID string) error
	Conflicts(ctx context.Context, userID string) ([]store.Conflict, error)
}

var errNetwork = errors.New("network unavailable")

// Flaky wraps a Server with network faults. A lost *request* never reaches the
// server; a lost *response* is worse: the server applied the change but the
// client does not know, so it will retry. Both must be survivable.
type Flaky struct {
	Inner        Server
	LoseRequest  float64
	LoseResponse float64

	mu  sync.Mutex
	rng *rand.Rand
	On  bool
}

func NewFlaky(inner Server, seed int64, loseReq, loseResp float64) *Flaky {
	return &Flaky{Inner: inner, rng: rand.New(rand.NewSource(seed)), LoseRequest: loseReq, LoseResponse: loseResp, On: true}
}

func (f *Flaky) roll(p float64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.On && f.rng.Float64() < p
}

func (f *Flaky) Push(ctx context.Context, userID string, cs []merge.Change) ([]store.ChangeResult, error) {
	if f.roll(f.LoseRequest) {
		return nil, errNetwork
	}
	res, err := f.Inner.Push(ctx, userID, cs)
	if err != nil {
		return res, err
	}
	if f.roll(f.LoseResponse) {
		return nil, errNetwork
	}
	return res, nil
}

func (f *Flaky) Pull(ctx context.Context, userID string, cur map[string]int64) (store.PullResult, error) {
	if f.roll(f.LoseRequest) || f.roll(f.LoseResponse) {
		return store.PullResult{}, errNetwork
	}
	return f.Inner.Pull(ctx, userID, cur)
}

// ---- deliberately broken servers: used to prove the invariants have teeth ----

// Lossy reports success for pushes but silently discards a fraction of them.
type Lossy struct {
	Inner Server
	Every int // drop every Nth change
	mu    sync.Mutex
	n     int
}

func (l *Lossy) Push(ctx context.Context, userID string, cs []merge.Change) ([]store.ChangeResult, error) {
	l.mu.Lock()
	var keep []merge.Change
	drop := map[int]bool{}
	for i, c := range cs {
		l.n++
		if l.Every > 0 && l.n%l.Every == 0 {
			drop[i] = true
			continue
		}
		keep = append(keep, c)
	}
	l.mu.Unlock()
	res, err := l.Inner.Push(ctx, userID, keep)
	if err != nil {
		return nil, err
	}
	out := make([]store.ChangeResult, 0, len(cs))
	j := 0
	for i, c := range cs {
		if drop[i] {
			out = append(out, store.ChangeResult{Type: c.Type, ID: c.ID, OK: true}) // lies
		} else {
			out = append(out, res[j])
			j++
		}
	}
	return out, nil
}
func (l *Lossy) Pull(ctx context.Context, u string, c map[string]int64) (store.PullResult, error) {
	return l.Inner.Pull(ctx, u, c)
}

// Leaky answers every pull with everyone's data, ignoring who is asking.
type Leaky struct {
	Inner Server
	Users []string
}

func (l *Leaky) Push(ctx context.Context, u string, cs []merge.Change) ([]store.ChangeResult, error) {
	return l.Inner.Push(ctx, u, cs)
}
func (l *Leaky) Pull(ctx context.Context, user string, cur map[string]int64) (store.PullResult, error) {
	out, err := l.Inner.Pull(ctx, user, cur)
	if err != nil {
		return out, err
	}
	for _, other := range l.Users {
		if other == user {
			continue
		}
		o, err := l.Inner.Pull(ctx, other, nil)
		if err != nil {
			return out, err
		}
		out.Lists = append(out.Lists, o.Lists...)
		out.Entities = append(out.Entities, o.Entities...)
	}
	return out, nil
}

// StripBase removes the "what the editor had seen" hint from every pushed
// field, which makes overwrites of unseen values undetectable.
type StripBase struct{ Inner Server }

func (s *StripBase) Push(ctx context.Context, u string, cs []merge.Change) ([]store.ChangeResult, error) {
	out := make([]merge.Change, len(cs))
	for i, c := range cs {
		n := merge.Change{Type: c.Type, ID: c.ID, Fields: map[string]merge.FieldState{}}
		for k, f := range c.Fields {
			f.Base = ""
			n.Fields[k] = f
		}
		out[i] = n
	}
	return s.Inner.Push(ctx, u, out)
}
func (s *StripBase) Pull(ctx context.Context, u string, c map[string]int64) (store.PullResult, error) {
	return s.Inner.Pull(ctx, u, c)
}

// NoConflicts is an Admin whose conflict inbox is always empty: a server that
// never tells anyone their edit lost.
type NoConflicts struct{ Admin }

func (NoConflicts) Conflicts(context.Context, string) ([]store.Conflict, error) { return nil, nil }
