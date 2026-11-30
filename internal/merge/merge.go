// Package merge is the pure (database-free) core of ToDone's sync: it merges
// an incoming change into a stored entity using per-field last-writer-wins
// registers ordered by hybrid logical clock stamps.
//
// Because every field is an independent register and the rule is the same on
// the server and on clients, every replica converges to the same state no
// matter the order or number of times changes are delivered.
package merge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"todone-web-api/internal/hlc"
)

// MaxClockSkew is how far in the future an incoming stamp may be.
const MaxClockSkew = 24 * time.Hour

// Stamp re-exports the clock stamp type for callers that only deal with merging.
type Stamp = hlc.Stamp

type FieldState struct {
	Value json.RawMessage `json:"value"`
	Stamp hlc.Stamp       `json:"stamp"`
	// Base is sent by a client with an edit: the stamp of the value it was
	// looking at when it made the change (empty if the field had no value). It lets the server tell "Kim saw
	// Sam's edit and changed it" from "Kim never saw it and overwrote it".
	// It is never stored.
	Base hlc.Stamp `json:"base,omitempty"`
	// By is the user who wrote the value; set by the server, never trusted
	// from a client.
	By string `json:"by,omitempty"`
	// At is when the server received a deletion (Unix milliseconds), set by the
	// server on a `deleted` field and never trusted from a client. The stamp is the
	// deleting device's clock, which may be badly wrong; the Trash keeps things for
	// TrashDays from the later of the two.
	At int64 `json:"at,omitempty"`
}

// Row is the stored state of one entity.
type Row struct {
	Type   string                `json:"type"`
	ID     string                `json:"id"`
	Fields map[string]FieldState `json:"fields"`
}

// Change is what a client pushes: new values for some fields of one entity.
// If the entity does not exist yet it is created.
type Change struct {
	Type   string                `json:"type"`
	ID     string                `json:"id"`
	Fields map[string]FieldState `json:"fields"`
}

// Conflict records two concurrent writes from different devices with
// different values: neither writer had seen the other's. One value stays (the
// Winner, by stamp) and the other (the Loser) is kept so its author can be
// told, instead of their edit vanishing silently. The loser is either the
// incoming write (it arrived late and lost) or the stored value (the incoming
// write replaced it without having seen it).
type Conflict struct {
	Field  string
	Loser  FieldState
	Winner FieldState
}

type Result struct {
	Row       Row
	Created   bool
	Changed   bool // any field's value or stamp advanced: persist and bump the list version
	Conflicts []Conflict
}

func sameValue(a, b json.RawMessage) bool {
	var ca, cb bytes.Buffer
	if json.Compact(&ca, a) != nil || json.Compact(&cb, b) != nil {
		return bytes.Equal(a, b)
	}
	return bytes.Equal(ca.Bytes(), cb.Bytes())
}

func sortedFields(m map[string]FieldState) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Validate checks a change against the schema without applying it.
func Validate(c Change, existing *Row, now time.Time) error {
	spec, ok := Schemas[c.Type]
	if !ok {
		return fmt.Errorf("unknown entity type %q", c.Type)
	}
	if !ValidID(c.ID) {
		return fmt.Errorf("invalid id %q", c.ID)
	}
	if len(c.Fields) == 0 {
		return fmt.Errorf("change has no fields")
	}
	for _, name := range sortedFields(c.Fields) {
		f := c.Fields[name]
		fs, ok := spec[name]
		if !ok {
			return fmt.Errorf("unknown field %q", name)
		}
		if err := hlc.Validate(f.Stamp, now, MaxClockSkew); err != nil {
			return fmt.Errorf("field %q: %w", name, err)
		}
		if len(f.Value) == 0 {
			return fmt.Errorf("field %q: missing value", name)
		}
		if f.Base != "" {
			if _, _, _, err := hlc.Parse(f.Base); err != nil {
				return fmt.Errorf("field %q: bad base: %w", name, err)
			}
		}
		if fs.Validate != nil {
			if err := fs.Validate(f.Value); err != nil {
				return fmt.Errorf("field %q: %w", name, err)
			}
		}
		if existing != nil && fs.Immutable {
			if cur, has := existing.Fields[name]; has && !sameValue(cur.Value, f.Value) {
				return fmt.Errorf("field %q cannot be changed after creation", name)
			}
		}
	}
	if existing == nil {
		for name, fs := range spec {
			if fs.Required {
				if _, has := c.Fields[name]; !has {
					return fmt.Errorf("missing required field %q", name)
				}
			}
		}
	}
	return nil
}

// Apply merges c into existing (nil if the entity is new). It never mutates
// existing. An error means the whole change is rejected and nothing applies.
func Apply(existing *Row, c Change, now time.Time) (Result, error) {
	if err := Validate(c, existing, now); err != nil {
		return Result{}, err
	}
	res := Result{Row: Row{Type: c.Type, ID: c.ID, Fields: map[string]FieldState{}}}
	if existing == nil {
		res.Created, res.Changed = true, true
	} else {
		for k, v := range existing.Fields {
			res.Row.Fields[k] = v
		}
	}

	for _, name := range sortedFields(c.Fields) {
		in := c.Fields[name]
		base := in.Base
		in.Base = "" // never stored
		cur, has := res.Row.Fields[name]
		switch {
		case !has:
			res.Row.Fields[name] = in
			res.Changed = true
		case hlc.Compare(in.Stamp, cur.Stamp) > 0:
			// The incoming write wins. If its author had not seen the value
			// it replaces (the stored stamp is newer than what they based the
			// edit on), and a different device wrote it with a different
			// value, the replaced value is a conflict loser, not silently lost.
			// An empty base means "I saw no value for this field", so any
			// stored value is one they did not see. (Treating "unknown" as
			// "saw nothing" can only over-report conflicts, never hide one.)
			if hlc.Compare(cur.Stamp, base) > 0 &&
				cur.Stamp.Node() != in.Stamp.Node() && !sameValue(in.Value, cur.Value) {
				res.Conflicts = append(res.Conflicts, Conflict{Field: name, Loser: cur, Winner: in})
			}
			res.Row.Fields[name] = in
			res.Changed = true
		case hlc.Compare(in.Stamp, cur.Stamp) == 0:
			// Already applied: retries are no-ops.
		default:
			// Lost. It is only a conflict if it is a genuinely different
			// value from a different device; a device's own older edit
			// arriving late is just superseded history.
			if !sameValue(in.Value, cur.Value) && in.Stamp.Node() != cur.Stamp.Node() {
				res.Conflicts = append(res.Conflicts, Conflict{Field: name, Loser: in, Winner: cur})
			}
		}
	}
	return res, nil
}
