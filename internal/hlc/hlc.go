// Package hlc implements hybrid logical clock stamps.
//
// A Stamp is "<13 hex wall-clock ms>-<4 hex counter>-<node>". Wall time and
// counter are fixed width, so comparing two stamps as plain strings orders
// them correctly; the node id (a per-device random string) is the final
// tiebreak so two devices can never produce equal stamps.
package hlc

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Stamp string

var stampRE = regexp.MustCompile(`^[0-9a-f]{13}-[0-9a-f]{4}-[0-9a-z]{1,32}$`)

// Parse validates a stamp and returns its parts.
func Parse(s Stamp) (wallMs int64, counter uint32, node string, err error) {
	if !stampRE.MatchString(string(s)) {
		return 0, 0, "", fmt.Errorf("malformed stamp %q", s)
	}
	parts := strings.SplitN(string(s), "-", 3)
	w, _ := strconv.ParseInt(parts[0], 16, 64)
	c, _ := strconv.ParseUint(parts[1], 16, 32)
	return w, uint32(c), parts[2], nil
}

// Node returns the device id embedded in a stamp ("" if malformed).
func (s Stamp) Node() string {
	_, _, n, err := Parse(s)
	if err != nil {
		return ""
	}
	return n
}

// Compare returns -1, 0 or 1. Stamps are fixed-width up to the node id, so
// string comparison is the correct ordering.
func Compare(a, b Stamp) int { return strings.Compare(string(a), string(b)) }

// Validate rejects malformed stamps and stamps further in the future than
// maxSkew. Without the skew limit, one phone with a wrong clock would win
// every later edit to anything it touched.
func Validate(s Stamp, now time.Time, maxSkew time.Duration) error {
	w, _, _, err := Parse(s)
	if err != nil {
		return err
	}
	if w > now.Add(maxSkew).UnixMilli() {
		return errors.New("stamp is too far in the future")
	}
	return nil
}

// Clock generates monotonically increasing stamps for one node.
type Clock struct {
	mu      sync.Mutex
	node    string
	wall    int64
	counter uint32
	now     func() time.Time
}

func New(node string) (*Clock, error) { return NewWithNow(node, time.Now) }

// NewWithNow is New with an injectable time source, so tests and simulations
// can model devices with skewed or frozen clocks.
func NewWithNow(node string, now func() time.Time) (*Clock, error) {
	if !regexp.MustCompile(`^[0-9a-z]{1,32}$`).MatchString(node) {
		return nil, fmt.Errorf("invalid node id %q (want 1-32 chars of 0-9a-z)", node)
	}
	return &Clock{node: node, now: now}, nil
}

func (c *Clock) format() Stamp {
	return Stamp(fmt.Sprintf("%013x-%04x-%s", c.wall, c.counter, c.node))
}

// Now returns a stamp strictly greater than any this clock has produced or
// observed.
func (c *Clock) Now() Stamp {
	c.mu.Lock()
	defer c.mu.Unlock()
	phys := c.now().UnixMilli()
	if phys > c.wall {
		c.wall, c.counter = phys, 0
	} else {
		c.counter++
	}
	if c.counter > 0xffff { // keep the stamp's fixed width: borrow a millisecond
		c.wall++
		c.counter = 0
	}
	return c.format()
}

// Observe advances the clock past a stamp seen from another node, so
// anything this node writes next sorts after it.
func (c *Clock) Observe(s Stamp) {
	w, ctr, _, err := Parse(s)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if w > c.wall || (w == c.wall && ctr > c.counter) {
		c.wall, c.counter = w, ctr
	}
}
