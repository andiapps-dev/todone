package merge

import (
	"encoding/json"
	"errors"
	"fmt"
	googleuuid "github.com/google/uuid"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"todone-web-api/internal/fracindex"
	"todone-web-api/internal/recur"
)

// FieldSpec describes one synced field of an entity type.
type FieldSpec struct {
	// Immutable fields can only be set when the entity is created.
	Immutable bool
	// Required fields must be present when the entity is created.
	Required bool
	Validate func(json.RawMessage) error
}

// MaxTaskDepth is how deep tasks may nest inside a list: 1 is a task directly in the list, 2 a subtask of
// that, and so on up to this number. It is enforced when a task is created (a task's parent never changes, so
// its depth never does either) and must equal MAX_TASK_DEPTH in web/src/lib/schema.ts; a test checks they match.
const MaxTaskDepth = 10

const (
	TypeList     = "list"
	TypeTask     = "task" // also subtasks: a task with a parent_id
	TypeReminder = "reminder"
	// TypeListPref is one person's own settings for one list (pinned, archived,
	// colour, icon, how finished tasks are shown). Personal like a reminder: it
	// is never sent to the list's other members.
	TypeListPref = "listpref"
	// TypeCategory is one category a list has (To review, Produce, ...). A list has its own set, shared with
	// everyone on it; a task names one by id in its category_id, and one with none has no category.
	TypeCategory = "category"
	// TypeAttachment is one file attached to a task. The row says which file (by its SHA-256, the bytes are kept
	// outside the sync, see package attach), what to call it, and how it is turned when shown. It is shared with
	// everyone on the list.
	TypeAttachment = "attachment"
)

// MaxAttachmentName is the longest file name an attachment keeps, and MaxAttachmentRotation is the turns it can be
// given (in degrees clockwise). They must equal MAX_ATTACHMENT_NAME and ATTACHMENT_ROTATIONS in web/src/lib/schema.ts.
const MaxAttachmentName = 255

// AttachmentRotations are the turns an attachment can be shown at, in degrees clockwise.
var AttachmentRotations = []int{0, 90, 180, 270}

// MaxCategories is how many live categories one list can have, and the longest name one can have. They are
// enforced when a category is created (see store.checkCreate) and must equal MAX_CATEGORIES and
// MAX_CATEGORY_NAME in web/src/lib/schema.ts; a test checks they match.
const (
	MaxCategories   = 30
	MaxCategoryName = 60
)

// CategoryColors are the colours a category can be given: the same ones a list has, plus amber and rose, which the first
// version offered and which categories already made still use. Fixed so every device draws them the same.
var CategoryColors = []string{"red", "orange", "yellow", "green", "teal", "blue", "purple", "pink", "gray", "amber", "rose"}

// Personal reports whether entities of this type belong to the one person who
// wrote them rather than to the whole list.
func Personal(typ string) bool { return typ == TypeReminder || typ == TypeListPref }

// Colours a list can be given (empty = none). Fixed so every device renders them.
var ListColors = []string{"", "red", "orange", "yellow", "green", "teal", "blue", "purple", "pink", "gray"}

// DoneModes are the ways finished tasks can be shown in a list.
// SortModes are the ways one person can have a list sorted ('manual' is the list's own order).
var SortModes = []string{"manual", "alpha", "due", "status"}

var DoneModes = []string{"", "group", "bottom", "hide"}

// Schemas lists every synced entity type and the fields clients may write.
// Anything not listed here is rejected, so a client can never write columns
// the server owns (owner, rev, ...).
var Schemas = map[string]map[string]FieldSpec{
	TypeList: {
		"name":    {Required: true, Validate: str(1, 200)},
		"deleted": {Validate: boolean},
		// Set with deleted when a person deletes the list themselves (not for the app's own housekeeping): it
		// is what the Trash lists, and for TrashDays it can be brought back (see store.PurgeTrash).
		"trashed": {Validate: boolean},
		// How the list looks, set by its owner and the same for everyone on it (only the owner may change a list):
		// colour, icon, how finished tasks show, and whether finished subtasks show.
		"color":              {Validate: oneOf(ListColors)},
		"icon":               {Validate: str(0, 8)},
		"done_mode":          {Validate: oneOf(DoneModes)},
		"hide_done_subtasks": {Validate: boolean},
	},
	TypeTask: {
		"list_id":     {Immutable: true, Required: true, Validate: uuid},
		"parent_id":   {Immutable: true, Validate: nullable(uuid)}, // null = top-level task
		"title":       {Required: true, Validate: str(1, 500)},
		"description": {Validate: str(0, 10000)},
		"completed":   {Validate: boolean},
		"important":   {Validate: boolean},           // starred; shared by everyone on the list
		"on_top":      {Validate: boolean},           // kept above the others at its level while open; shared too
		"category_id": {Validate: nullable(uuid)},    // the category (of this list) it is in; null = none. Shared too
		"url":         {Validate: nullable(linkURL)}, // a saved link (Review/Watch later), web or into another app; null = none
		"due_date":    {Validate: nullable(date)},
		"assignee":    {Validate: nullable(uuid)}, // who it is for (a list member's id); null = nobody
		// A repeating task: when it is completed it is not finished but moves to its next due date (see
		// recur.NextDue). repeat_every is "every N days/weeks/months/years"; repeat_days names weekdays (weekly)
		// or days of the month (monthly), as for a reminder; last_done is the day it was last completed.
		"repeat":       {Validate: oneOf(recur.TaskRepeats)},
		"repeat_every": {Validate: intBetween(1, 99)},
		"repeat_days":  {Validate: dayList},
		// The last day a repeating task may fall on; after it, completing the task finishes it (recur.NextDueUntil). null = never ends.
		"repeat_until": {Validate: nullable(date)},
		"last_done":    {Validate: nullable(date)},
		"position":     {Required: true, Validate: position},
		"deleted":      {Validate: boolean},
		"trashed":      {Validate: boolean}, // see the list's: deleted by a person, so it is in the Trash
		// Set on the copy that moving a task makes (a task's list and parent never change, so a move is a new task):
		// the id of the task it was, so its history carries on (see store.History).
		"moved_from": {Immutable: true, Validate: uuid},
	},
	// A category belongs to a list. Only editors and the owner change them: it is how the list is organised, which
	// a helper or viewer may not change. Deleting one leaves its tasks pointing at it; they simply show no category.
	TypeCategory: {
		"list_id":  {Immutable: true, Required: true, Validate: uuid},
		"name":     {Required: true, Validate: str(1, MaxCategoryName)},
		"color":    {Validate: oneOf(CategoryColors)},
		"position": {Required: true, Validate: position},
		"deleted":  {Validate: boolean},
	},
	// An attachment belongs to a task in a list. Everything about the file is fixed once it is attached (to change the
	// file, attach another); what can change is its name, how it is turned, and whether it is still there.
	TypeAttachment: {
		"list_id":   {Immutable: true, Required: true, Validate: uuid},
		"task_id":   {Immutable: true, Required: true, Validate: uuid},
		"sha256":    {Immutable: true, Required: true, Validate: sha256Hex},
		"size":      {Immutable: true, Required: true, Validate: intBetween(1, 1<<31-1)},
		"mime":      {Immutable: true, Validate: str(0, 255)},
		"has_thumb": {Immutable: true, Validate: boolean}, // a small picture was kept for it (images)
		"added_at":  {Immutable: true, Required: true, Validate: timestamp},
		"name":      {Required: true, Validate: str(1, MaxAttachmentName)},
		"rotation":  {Validate: intOneOf(AttachmentRotations)},
		"deleted":   {Validate: boolean},
	},
	// A reminder belongs to the user who set it; the server fills in the
	// owner, so it is not a client-writable field.
	TypeReminder: {
		"task_id":   {Immutable: true, Required: true, Validate: uuid},
		"remind_at": {Validate: nullable(timestamp)},
		// How it repeats ("" = once) and the person's time zone, which the
		// server needs to keep a daily 9:00 at 9:00 across daylight saving.
		"repeat": {Validate: oneOf(recur.Repeats)},
		"tz":     {Validate: str(0, 64)},
		// "follow": fires at the same clock time wherever the person is (the server
		// uses the zone their device last reported); "fixed": stays on tz.
		// Absent (older reminders) behaves as fixed.
		"tz_mode": {Validate: oneOf([]string{"", "follow", "fixed"})},
		// The clock time ("09:00") a following reminder fires at.
		"wall": {Validate: clockTime},
		// "On the due day": the clock time ("07:00") this reminder fires at on its task's due date. The apps keep
		// remind_at in step with the due date (it is null while the task has none), so the server only ever sees an
		// ordinary one-off time. Empty or absent is an ordinary reminder.
		"on_due": {Validate: clockTime},
		// Weekly: weekdays 0 (Sunday) to 6. Monthly: days 1 to 31, or -1 for the
		// last day. Empty means the day of the first reminder time.
		"repeat_days": {Validate: dayList},
		// The occurrence the person has acknowledged (it matches remind_at, or
		// last_due for a repeating reminder). last_due is written by the server
		// when it moves a repeating reminder on: the occurrence that just fired.
		"acked_for": {Validate: nullable(timestamp)},
		"last_due":  {Validate: nullable(timestamp)},
		// Whom it is for: someone else on the list who can work on it. It is delivered to them while they are the task's
		// assignee, and to the person who set it otherwise (the person it is for is named here, the setter is the
		// entity's owner). Null or absent is an ordinary reminder for the person who set it.
		"for_user": {Validate: nullable(uuid)},
		"deleted":  {Validate: boolean},
	},
	TypeListPref: {
		"list_id":            {Immutable: true, Required: true, Validate: uuid},
		"add_bottom":         {Validate: boolean}, // what this person adds goes to the end, not the top
		"pins":               {Validate: idList},  // tasks of this list this person keeps as shortcuts
		"sort":               {Validate: oneOf(SortModes)},
		"pinned":             {Validate: boolean},
		"archived":           {Validate: boolean},
		"color":              {Validate: oneOf(ListColors)},
		"icon":               {Validate: str(0, 8)},
		"done_mode":          {Validate: oneOf(DoneModes)},
		"hide_done_subtasks": {Validate: boolean},
		"group_by_category":  {Validate: boolean},           // this person has the list shown in sections by category (absent = yes, if it has any)
		"none_after":         {Validate: intBetween(0, 30)}, // how many categories this person has before the "No category" section (absent = none: it is first)
	},
}

// HelperTaskFields are the only task fields a list's helper (stored as the role "helper") may write. A helper acts on the tasks that are
// already there: ticking them off (completed, and for a repeating task its next due_date and last_done), giving them to
// someone (assignee), and setting the date and notes. Everything else about a task (its title, where it sits, whether it
// exists, its link, star and repeat rules) is the editors', and a helper cannot create a task at all.
// A test fails for any task field that is in neither this set nor HelperDeniedTaskFields, so adding a field means
// deciding which side it is on.
var HelperTaskFields = map[string]bool{"completed": true, "assignee": true, "due_date": true, "last_done": true, "description": true}

// HelperDeniedTaskFields are the task fields a helper may not write (see HelperTaskFields).
var HelperDeniedTaskFields = map[string]bool{
	"list_id": true, "parent_id": true, "title": true, "important": true, "on_top": true, "category_id": true, "url": true, "repeat": true, "repeat_every": true,
	"repeat_days": true, "repeat_until": true, "position": true, "deleted": true, "trashed": true, "moved_from": true,
}

// HelperRefusal reports why a helper may not make c to an existing task, or "" if they may.
func HelperRefusal(c Change) string {
	for _, name := range sortedFields(c.Fields) {
		if !HelperTaskFields[name] {
			return fmt.Sprintf("a helper cannot change a task's %s", strings.ReplaceAll(name, "_", " "))
		}
	}
	return ""
}

var uuidRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ValidID reports whether s is a lower-case canonical UUID.
func ValidID(s string) bool { return uuidRE.MatchString(s) }

// asString decodes a JSON string. A pointer is used because encoding/json
// quietly accepts null for a plain string (leaving ""), which would let
// `description: null` through as if it were an empty string.
func asString(v json.RawMessage) (string, error) {
	var s *string
	if err := json.Unmarshal(v, &s); err != nil || s == nil {
		return "", errors.New("must be a string")
	}
	return *s, nil
}

func str(min, max int) func(json.RawMessage) error {
	return func(v json.RawMessage) error {
		s, err := asString(v)
		if err != nil {
			return err
		}
		// Postgres cannot store \u0000 in jsonb: left in, it would fail the whole
		// request as a server error rather than being refused as bad input.
		if strings.ContainsRune(s, 0) {
			return errors.New("must not contain a NUL character")
		}
		if n := utf8.RuneCountInString(s); n < min || n > max {
			return fmt.Errorf("length must be %d-%d", min, max)
		}
		return nil
	}
}

func oneOf(allowed []string) func(json.RawMessage) error {
	return func(v json.RawMessage) error {
		s, err := asString(v)
		if err != nil {
			return err
		}
		for _, a := range allowed {
			if s == a {
				return nil
			}
		}
		return errors.New("not an allowed value")
	}
}

// MaxPins is how many shortcuts one list can give one person.
const MaxPins = 50

func idList(v json.RawMessage) error {
	var xs []string
	if string(v) == "null" || json.Unmarshal(v, &xs) != nil {
		return errors.New("must be a list of ids")
	}
	if len(xs) > MaxPins {
		return fmt.Errorf("at most %d", MaxPins)
	}
	for _, x := range xs {
		if !ValidID(x) {
			return errors.New("each must be a lower-case UUID")
		}
	}
	return nil
}

// dayList accepts up to 31 whole numbers from -1 to 31 (0 is Sunday for a
// weekly reminder). Which are meaningful depends on the reminder's repeat; the
// server ignores the rest.
func dayList(v json.RawMessage) error {
	var xs []int
	if string(v) == "null" || json.Unmarshal(v, &xs) != nil {
		return errors.New("must be a list of whole numbers")
	}
	if len(xs) > 31 {
		return errors.New("at most 31 days")
	}
	for _, x := range xs {
		if x < -1 || x > 31 {
			return errors.New("days must be from -1 to 31")
		}
	}
	return nil
}

func clockTime(v json.RawMessage) error {
	s, err := asString(v)
	if err != nil {
		return err
	}
	if s == "" {
		return nil
	}
	if _, err := recur.ParseClock(s); err != nil {
		return errors.New("must look like 09:00")
	}
	return nil
}

// MaxURLLength bounds a saved link.
const MaxURLLength = 2048

// CheckURL reports whether s is an http(s) address that is safe to keep and to
// show as a link: absolute, with a host, no control characters, and above all
// not javascript:, data: or file:, which would run or read things when tapped.
func CheckURL(s string) error {
	if err := checkURLText(s); err != nil {
		return err
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return errors.New("must be an http or https address")
	}
	return nil
}

// checkURLText is the part every saved link must pass: a sensible length and no spaces or control characters.
func checkURLText(s string) error {
	if s == "" || len(s) > MaxURLLength {
		return fmt.Errorf("must be 1-%d characters", MaxURLLength)
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == ' ' {
			return errors.New("must not contain spaces or control characters")
		}
	}
	return nil
}

// appLinkRE is the shape of a link to another app: a scheme of two or more letters, digits, "+", "-" or ".", then
// "://" and something after it ("nn://note/69d90b5a"). Without the "//" it would also let in javascript:, data: and
// mailto:, none of which are meant to be saved here.
var appLinkRE = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]{1,31})://(.+)$`)

// blockedSchemes can run script, read local files, or reach into the browser or the system when opened, so a link
// to one is refused however it is written. The list matters because lists are shared: a link someone else planted is
// one tap away from the person it was shared with. (javascript://x%0Aalert(1) runs script, which is why the "//" in
// appLinkRE is not protection enough on its own.)
var blockedSchemes = map[string]bool{
	"javascript": true, "data": true, "vbscript": true, "file": true, "blob": true, "filesystem": true,
	"about": true, "view-source": true, "chrome": true, "chrome-extension": true, "chrome-untrusted": true,
	"chrome-search": true, "moz-extension": true, "resource": true, "intent": true, "jar": true,
	"search-ms": true, "search": true,
}

// CheckLink reports whether s may be saved as a task's link: an http(s) address (as CheckURL), or a link into
// another app such as nn://note/69d90b5a50197fd9aac516dd (Notesnook) that opens it when tapped.
func CheckLink(s string) error {
	if err := checkURLText(s); err != nil {
		return err
	}
	m := appLinkRE.FindStringSubmatch(s)
	if m == nil || strings.EqualFold(m[1], "http") || strings.EqualFold(m[1], "https") {
		if err := CheckURL(s); err != nil {
			return errors.New("must be a web address or a link into an app, like nn://note/123")
		}
		return nil
	}
	scheme := strings.ToLower(m[1])
	if blockedSchemes[scheme] || strings.HasPrefix(scheme, "ms-") {
		return fmt.Errorf("links that start with %s:// are not allowed", scheme)
	}
	if authority, _, _ := strings.Cut(strings.NewReplacer("?", "/", "#", "/").Replace(m[2]), "/"); strings.Contains(authority, "@") {
		return errors.New("must not contain a login")
	}
	return nil
}

func linkURL(v json.RawMessage) error {
	s, err := asString(v)
	if err != nil {
		return err
	}
	return CheckLink(s)
}

// intBetween accepts a whole number from lo to hi.
func intBetween(lo, hi int) func(json.RawMessage) error {
	return func(v json.RawMessage) error {
		var n *float64
		if err := json.Unmarshal(v, &n); err != nil || n == nil || *n != float64(int(*n)) || *n < float64(lo) || *n > float64(hi) {
			return fmt.Errorf("must be a whole number from %d to %d", lo, hi)
		}
		return nil
	}
}

func intOneOf(allowed []int) func(json.RawMessage) error {
	return func(v json.RawMessage) error {
		var n *float64
		if err := json.Unmarshal(v, &n); err == nil && n != nil {
			for _, a := range allowed {
				if *n == float64(a) {
					return nil
				}
			}
		}
		return fmt.Errorf("must be one of %v", allowed)
	}
}

var sha256RE = regexp.MustCompile(`^[0-9a-f]{64}$`)

func sha256Hex(v json.RawMessage) error {
	s, err := asString(v)
	if err != nil {
		return err
	}
	if !sha256RE.MatchString(s) {
		return errors.New("must be a SHA-256 in lower-case hex")
	}
	return nil
}

func boolean(v json.RawMessage) error {
	var b *bool // see asString: a plain bool would accept null
	if err := json.Unmarshal(v, &b); err != nil || b == nil {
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

// TimestampPattern is the shape of a time that may be stored: a four-digit year from 1900, and an offset no further
// than 14 hours from UTC (the widest any place uses). Go's parser accepts more than the database can read (year 0,
// +23:59, a comma before the fraction), and one such value would fail every query that compares times. It is written
// so that PostgreSQL's regular expressions read it the same way: store.DueReminders skips anything that does not match.
const TimestampPattern = `^(19|[2-9][0-9])[0-9]{2}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|[+-](0[0-9]|1[0-3]):[0-5][0-9]|[+-]14:00)$`

var timestampRE = regexp.MustCompile(TimestampPattern)

func timestamp(v json.RawMessage) error {
	s, err := asString(v)
	if err != nil {
		return err
	}
	if _, err := time.Parse(time.RFC3339, s); err != nil || !timestampRE.MatchString(s) {
		return errors.New("must be an RFC 3339 timestamp")
	}
	return nil
}

// MaxPositionLength bounds an ordering key. Keys grow slowly (a character for every few items put in the same
// place), so this is many thousands of such inserts; without it one request could store megabytes in a key.
const MaxPositionLength = 2000

func position(v json.RawMessage) error {
	s, err := asString(v)
	if err != nil {
		return err
	}
	if len(s) > MaxPositionLength || !fracindex.Valid(s) {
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

// ReminderID is the id of the reminder a person has on a task. It is derived
// (UUIDv5 of "userID|taskID"), so there is exactly one per person per task and
// two devices that both set one cannot create two. The TypeScript client
// computes the same value; web/testdata/vectors.json holds the agreed cases.
func ReminderID(userID, taskID string) string {
	return googleuuid.NewSHA1(googleuuid.NameSpaceOID, []byte(userID+"|"+taskID)).String()
}

// ListPrefID is the id of a person's settings for a list: derived, so there is
// exactly one per person per list. The TypeScript client computes the same value.
func ListPrefID(userID, listID string) string {
	return googleuuid.NewSHA1(googleuuid.NameSpaceOID, []byte("pref|"+userID+"|"+listID)).String()
}
