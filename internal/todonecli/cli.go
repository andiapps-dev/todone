package todonecli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

const usage = `todone: your lists and tasks from the command line, through the ToDone API.

  todone [--url ADDRESS] [--key KEY] [--json] <command> ...

  me                                  who the key belongs to and what it may do
  lists                               your lists
  tasks LIST [--open|--done] [--due-before D] [--due-after D] [--q WORDS]
  tasks --all [same filters]          tasks from every list the key may use
  show TASK                           one task, with its subtasks
  add LIST TITLE... [--due D] [--notes N] [--top] [--sub-of TASK] [--idempotency-key K]
  edit TASK [--title T] [--due D | --no-due] [--notes N] [--important=true|false]
  done TASK | reopen TASK | rm TASK
  trash                               what was deleted and can still be restored
  restore TASK | restore --list LIST  bring a task (with its subtasks) or a list back from the Trash
  changes [--cursor C]                what changed since a cursor
  smoke                               try every kind of call on a scratch list, then clean up (exit 1 if one fails)

LIST is a list's name or id. Dates are YYYY-MM-DD.
The address and key come from --url/--key, else TODONE_URL and TODONE_KEY (or TODONE_KEY_FILE, a file holding the key).
Make a key in the app: Settings, Connected apps, Manage integrations, API (choose "Read and write").
`

// Run is the whole tool: args without the program name, where to write, and how to read the environment.
// It returns the exit code: 0 done, 1 something failed, 2 it was used wrongly.
func Run(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	return RunContext(context.Background(), args, stdout, stderr, getenv)
}

func RunContext(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("todone", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	urlFlag := fs.String("url", "", "")
	keyFlag := fs.String("key", "", "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(stderr, err)
		fmt.Fprint(stderr, usage)
		return 2
	}
	rest := fs.Args()
	if len(rest) == 0 || rest[0] == "help" || rest[0] == "-h" {
		fmt.Fprint(stdout, usage)
		if len(rest) == 0 {
			return 2
		}
		return 0
	}
	base, key := *urlFlag, *keyFlag
	if base == "" {
		base = getenv("TODONE_URL")
	}
	if key == "" {
		key = getenv("TODONE_KEY")
	}
	if key == "" && getenv("TODONE_KEY_FILE") != "" {
		b, err := os.ReadFile(getenv("TODONE_KEY_FILE"))
		if err != nil {
			fmt.Fprintln(stderr, "todone: cannot read the key file:", err)
			return 2
		}
		key = strings.TrimSpace(string(b))
	}
	if base == "" || key == "" {
		fmt.Fprintln(stderr, "todone: say where ToDone is and which key to use: --url and --key, or TODONE_URL and TODONE_KEY.")
		return 2
	}
	t := &tool{c: New(base, key), out: stdout, err: stderr, json: *asJSON, ctx: ctx}
	cmd, cargs := rest[0], rest[1:]
	var err error
	switch cmd {
	case "me":
		err = t.me()
	case "lists":
		err = t.lists()
	case "tasks":
		err = t.tasks(cargs)
	case "show":
		err = t.show(cargs)
	case "add":
		err = t.add(cargs)
	case "edit":
		err = t.edit(cargs)
	case "done":
		err = t.setDone(cargs, true)
	case "reopen":
		err = t.setDone(cargs, false)
	case "rm":
		err = t.rm(cargs)
	case "trash":
		err = t.trash()
	case "restore":
		err = t.restore(cargs)
	case "changes":
		err = t.changes(cargs)
	case "smoke":
		err = t.smoke()
	default:
		fmt.Fprintf(stderr, "todone: no command %q\n\n%s", cmd, usage)
		return 2
	}
	if err != nil {
		if u, ok := err.(usageError); ok {
			fmt.Fprintln(stderr, "todone:", string(u))
			return 2
		}
		fmt.Fprintln(stderr, "todone:", err)
		return 1
	}
	return 0
}

type usageError string

func (u usageError) Error() string { return string(u) }

type tool struct {
	c    *Client
	out  io.Writer
	err  io.Writer
	json bool
	ctx  context.Context
}

func (t *tool) emit(v any, human func()) error {
	if t.json {
		enc := json.NewEncoder(t.out)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	human()
	return nil
}

func (t *tool) me() error {
	m, err := t.c.Me(t.ctx)
	if err != nil {
		return err
	}
	return t.emit(m, func() {
		fmt.Fprintf(t.out, "%s (%s)\nthis key may: %s\n", m.DisplayName, m.Username, strings.Join(m.Scopes, ", "))
	})
}

func (t *tool) lists() error {
	ls, err := t.c.Lists(t.ctx)
	if err != nil {
		return err
	}
	return t.emit(ls, func() {
		for _, l := range ls {
			shared := ""
			if l.Shared {
				shared = "  (shared)"
			}
			fmt.Fprintf(t.out, "%s  %s  [%s]%s\n", l.ID, l.Name, l.Role, shared)
		}
	})
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parse lets flags come before or after the words: "add Groceries Milk --due 2026-12-24".
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var words []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, usageError(err.Error())
		}
		args = fs.Args()
		if len(args) > 0 {
			words = append(words, args[0])
			args = args[1:]
		}
	}
	return words, nil
}

func (t *tool) tasks(args []string) error {
	fs := newFlags("tasks")
	open := fs.Bool("open", false, "")
	done := fs.Bool("done", false, "")
	before := fs.String("due-before", "", "")
	after := fs.String("due-after", "", "")
	q := fs.String("q", "", "")
	all := fs.Bool("all", false, "")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if *all != (len(words) == 0) || len(words) > 1 {
		return usageError("tasks needs a list (todone tasks LIST) or --all")
	}
	var l List
	if !*all {
		if l, err = t.c.FindList(t.ctx, words[0]); err != nil {
			return err
		}
	}
	query := TaskQuery{DueBefore: *before, DueAfter: *after, Q: *q}
	switch {
	case *open && *done:
		return usageError("choose --open or --done, not both")
	case *open:
		query.Done = "false"
	case *done:
		query.Done = "true"
	}
	var ts []Task
	if *all {
		ts, err = t.c.AllTasks(t.ctx, query)
	} else {
		ts, err = t.c.Tasks(t.ctx, l.ID, query)
	}
	if err != nil {
		return err
	}
	return t.emit(ts, func() {
		for _, tk := range ts {
			fmt.Fprintln(t.out, line(tk))
		}
	})
}

func line(tk Task) string {
	box := "[ ]"
	if tk.Completed {
		box = "[x]"
	}
	s := fmt.Sprintf("%s %s  %s", box, tk.ID, tk.Title)
	if tk.Due != nil {
		s += "  due " + *tk.Due
	}
	if tk.ParentID != nil {
		s += "  (subtask)"
	}
	return s
}

func (t *tool) show(args []string) error {
	if len(args) != 1 {
		return usageError("show needs a task id: todone show TASK")
	}
	tk, err := t.c.Task(t.ctx, args[0])
	if err != nil {
		return err
	}
	subs, err := t.c.Subtasks(t.ctx, tk.ID)
	if err != nil {
		return err
	}
	return t.emit(map[string]any{"task": tk, "subtasks": subs}, func() {
		fmt.Fprintln(t.out, line(tk))
		if tk.Notes != "" {
			fmt.Fprintln(t.out, "  "+strings.ReplaceAll(tk.Notes, "\n", "\n  "))
		}
		for _, s := range subs {
			fmt.Fprintln(t.out, "    "+line(s))
		}
	})
}

func (t *tool) add(args []string) error {
	fs := newFlags("add")
	due := fs.String("due", "", "")
	notes := fs.String("notes", "", "")
	top := fs.Bool("top", false, "")
	sub := fs.String("sub-of", "", "")
	idem := fs.String("idempotency-key", "", "")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	fields := map[string]any{}
	var tk Task
	if *sub != "" {
		if len(words) < 1 {
			return usageError("add --sub-of TASK needs a title")
		}
		fields["title"] = strings.Join(words, " ")
	} else {
		if len(words) < 2 {
			return usageError("add needs a list and a title: todone add LIST TITLE...")
		}
		fields["title"] = strings.Join(words[1:], " ")
	}
	if *due != "" {
		fields["due"] = *due
	}
	if *notes != "" {
		fields["notes"] = *notes
	}
	if *top {
		fields["position"] = "top"
	}
	if *sub != "" {
		tk, err = t.c.AddSubtask(t.ctx, *sub, fields, *idem)
	} else {
		var l List
		if l, err = t.c.FindList(t.ctx, words[0]); err != nil {
			return err
		}
		tk, err = t.c.AddTask(t.ctx, l.ID, fields, *idem)
	}
	if err != nil {
		return err
	}
	return t.emit(tk, func() { fmt.Fprintln(t.out, line(tk)) })
}

func (t *tool) edit(args []string) error {
	fs := newFlags("edit")
	title := fs.String("title", "", "")
	due := fs.String("due", "", "")
	noDue := fs.Bool("no-due", false, "")
	notes := fs.String("notes", "", "")
	important := fs.String("important", "", "")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 1 {
		return usageError("edit needs a task id: todone edit TASK --title ...")
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	fields := map[string]any{}
	if set["title"] {
		fields["title"] = *title
	}
	if set["due"] && *noDue {
		return usageError("choose --due or --no-due, not both")
	}
	if set["due"] {
		fields["due"] = *due
	}
	if *noDue {
		fields["due"] = nil
	}
	if set["notes"] {
		fields["notes"] = *notes
	}
	if set["important"] {
		switch *important {
		case "true", "false":
			fields["important"] = *important == "true"
		default:
			return usageError("--important is true or false")
		}
	}
	if len(fields) == 0 {
		return usageError("edit changes nothing: give --title, --due, --no-due, --notes or --important")
	}
	tk, err := t.c.Patch(t.ctx, words[0], fields, "")
	if err != nil {
		return err
	}
	return t.emit(tk, func() { fmt.Fprintln(t.out, line(tk)) })
}

func (t *tool) setDone(args []string, done bool) error {
	if len(args) != 1 {
		return usageError("needs a task id")
	}
	var tk Task
	var err error
	if done {
		tk, err = t.c.Complete(t.ctx, args[0])
	} else {
		tk, err = t.c.Reopen(t.ctx, args[0])
	}
	if err != nil {
		return err
	}
	return t.emit(tk, func() { fmt.Fprintln(t.out, line(tk)) })
}

func (t *tool) rm(args []string) error {
	if len(args) != 1 {
		return usageError("rm needs a task id")
	}
	if err := t.c.DeleteTask(t.ctx, args[0]); err != nil {
		return err
	}
	return t.emit(map[string]string{"deleted": args[0]}, func() { fmt.Fprintln(t.out, "moved to the Trash:", args[0]) })
}

func (t *tool) trash() error {
	tr, err := t.c.Trash(t.ctx)
	if err != nil {
		return err
	}
	return t.emit(tr, func() {
		for _, l := range tr.Lists {
			fmt.Fprintf(t.out, "list %s  %s\n", l.ID, l.Name)
		}
		for _, tk := range tr.Tasks {
			fmt.Fprintln(t.out, line(tk))
		}
	})
}

func (t *tool) restore(args []string) error {
	fs := newFlags("restore")
	list := fs.Bool("list", false, "")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 1 {
		return usageError("restore needs a task id, or --list and a list id: todone restore TASK")
	}
	if *list {
		l, err := t.c.RestoreList(t.ctx, words[0])
		if err != nil {
			return err
		}
		return t.emit(l, func() { fmt.Fprintf(t.out, "restored list %s  %s\n", l.ID, l.Name) })
	}
	tk, err := t.c.RestoreTask(t.ctx, words[0])
	if err != nil {
		return err
	}
	return t.emit(tk, func() { fmt.Fprintln(t.out, line(tk)) })
}

func (t *tool) changes(args []string) error {
	fs := newFlags("changes")
	cursor := fs.String("cursor", "", "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	ch, err := t.c.Changes(t.ctx, *cursor)
	if err != nil {
		return err
	}
	return t.emit(ch, func() {
		for _, l := range ch.Lists {
			fmt.Fprintf(t.out, "list %s  %s\n", l.ID, l.Name)
		}
		for _, tk := range ch.Tasks {
			s := line(tk)
			if tk.Deleted {
				s += "  (deleted)"
			}
			fmt.Fprintln(t.out, s)
		}
		sort.Strings(ch.Removed)
		for _, id := range ch.Removed {
			fmt.Fprintln(t.out, "no longer yours:", id)
		}
		fmt.Fprintln(t.out, "cursor:", ch.Cursor)
	})
}

// now is the time for names that must be unique (a test can replace it).
var now = time.Now
