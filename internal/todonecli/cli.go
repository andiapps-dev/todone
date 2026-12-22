package todonecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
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
  attach TASK FILE [--name N]         put a file on a task
  files TASK                          the files on a task
  fetch FILE-ID [--out PATH]          save an attached file (to its own name here, or "-" for the screen)
  detach FILE-ID                      take a file off its task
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
	case "attach":
		err = t.attach(cargs)
	case "files":
		err = t.files(cargs)
	case "fetch":
		err = t.fetch(cargs)
	case "detach":
		err = t.detach(cargs)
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

func (t *tool) attach(args []string) error {
	fs := newFlags("attach")
	name := fs.String("name", "", "")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 2 {
		return usageError("attach needs a task and a file: todone attach TASK FILE [--name N]")
	}
	data, err := os.ReadFile(words[1])
	if err != nil {
		return err
	}
	n := *name
	if n == "" {
		n = filepath.Base(words[1])
	}
	a, err := t.c.Attach(t.ctx, words[0], n, mime.TypeByExtension(filepath.Ext(n)), data)
	if err != nil {
		return err
	}
	return t.emit(a, func() { fmt.Fprintln(t.out, attLine(a)) })
}

func attLine(a Attachment) string {
	return fmt.Sprintf("%s  %s  %d bytes", a.ID, a.Name, a.Size)
}

func (t *tool) files(args []string) error {
	if len(args) != 1 {
		return usageError("files needs a task id: todone files TASK")
	}
	list, err := t.c.Attachments(t.ctx, args[0])
	if err != nil {
		return err
	}
	return t.emit(list, func() {
		for _, a := range list {
			fmt.Fprintln(t.out, attLine(a))
		}
	})
}

func (t *tool) fetch(args []string) error {
	fs := newFlags("fetch")
	out := fs.String("out", "", "")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 1 {
		return usageError("fetch needs a file id: todone fetch FILE-ID [--out PATH]")
	}
	if *out == "-" {
		_, err := t.c.Download(t.ctx, words[0], t.out)
		return err
	}
	var buf bytes.Buffer
	h, err := t.c.Download(t.ctx, words[0], &buf)
	if err != nil {
		return err
	}
	path := *out
	if path == "" {
		// the name the server gives it, cut down to a bare file name so it can never write somewhere else
		_, params, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
		path = filepath.Base(params["filename"])
		if path == "." || path == string(filepath.Separator) {
			path = words[0]
		}
	}
	// Never over something that is already there (a name a list member chose, such as ".bashrc", must not replace a file):
	// say so, and let --out name where it goes.
	mode := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if *out != "" {
		mode = os.O_WRONLY | os.O_CREATE | os.O_TRUNC // the person named this place themselves
	}
	f, err := os.OpenFile(path, mode, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s is already here; pick another place with --out", path)
	}
	if err != nil {
		return err
	}
	_, err = f.Write(buf.Bytes())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(t.out, "saved %s (%d bytes)\n", path, buf.Len())
	return nil
}

func (t *tool) detach(args []string) error {
	if len(args) != 1 {
		return usageError("detach needs a file id: todone detach FILE-ID")
	}
	if err := t.c.Detach(t.ctx, args[0]); err != nil {
		return err
	}
	fmt.Fprintln(t.out, "removed", args[0])
	return nil
}
