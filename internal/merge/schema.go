package merge

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
	"unicode/utf8"

	"todone-web-api/internal/fracindex"
)

// FieldSpec describes one synced field of an entity type.
type FieldSpec struct {
	// Immutable fields can only be set when the entity is created.
	Immutable bool
	// Required fields must be present when the entity is created.
	Required bool
	Validate func(json.RawMessage) error
}

const (
	TypeList     = "list"
	TypeTask     = "task" // also subtasks: a task with a parent_id
	TypeReminder = "reminder"
)

// Schemas lists every synced entity type and the fields clients may write.
// Anything not listed here is rejected, so a client can never write columns
// the server owns (owner, rev, ...).
var Schemas = map[string]map[string]FieldSpec{
	TypeList: {
		"name":    {Required: true, Validate: str(1, 200)},
		"deleted": {Validate: boolean},
	},
	TypeTask: {
		"list_id":     {Immutable: true, Required: true, Validate: uuid},
		"parent_id":   {Immutable: true, Validate: nullable(uuid)}, // null = top-level task
		"title":       {Required: true, Validate: str(1, 500)},
		"description": {Validate: str(0, 10000)},
		"completed":   {Validate: boolean},
		"due_date":    {Validate: nullable(date)},
		"position":    {Required: true, Validate: position},
		"deleted":     {Validate: boolean},
	},
	// A reminder belongs to the user who set it; the server fills in the
	// owner, so it is not a client-writable field.
	TypeReminder: {
		"task_id":   {Immutable: true, Required: true, Validate: uuid},
		"remind_at": {Validate: nullable(timestamp)},
		"deleted":   {Validate: boolean},
	},
}

var uuidRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ValidID reports whether s is a lower-case canonical UUID.
func ValidID(s string) bool { return uuidRE.MatchString(s) }

func asString(v json.RawMessage) (string, error) {
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		return "", errors.New("must be a string")
	}
	return s, nil
}

func str(min, max int) func(json.RawMessage) error {
	return func(v json.RawMessage) error {
		s, err := asString(v)
		if err != nil {
			return err
		}
		if n := utf8.RuneCountInString(s); n < min || n > max {
			return fmt.Errorf("length must be %d-%d", min, max)
		}
		return nil
	}
}

func boolean(v json.RawMessage) error {
	var b bool
	if err := json.Unmarshal(v, &b); err != nil {
		return errors.New("must be true or false")
	}
	return nil
}

func uuid(v json.RawMessage) error {
	s, err := asString(v)
	if err != nil {
		return err
	}
	if !ValidID(s) {
		return errors.New("must be a lower-case UUID")
	}
	return nil
}

func date(v json.RawMessage) error {
	s, err := asString(v)
	if err != nil {
		return err
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return errors.New("must be a date like 2026-11-19")
	}
	return nil
}

func timestamp(v json.RawMessage) error {
	s, err := asString(v)
	if err != nil {
		return err
	}
	if _, err := time.Parse(time.RFC3339, s); err != nil {
		return errors.New("must be an RFC 3339 timestamp")
	}
	return nil
}

func position(v json.RawMessage) error {
	s, err := asString(v)
	if err != nil {
		return err
	}
	if !fracindex.Valid(s) {
		return errors.New("not a valid position key")
	}
	return nil
}

func nullable(inner func(json.RawMessage) error) func(json.RawMessage) error {
	return func(v json.RawMessage) error {
		if string(v) == "null" {
			return nil
		}
		return inner(v)
	}
}
