# ToDone — Design decisions

Resolves the ambiguities in [REQUIREMENTS.md](REQUIREMENTS.md). Agreed by the
author, 2026-11-19.

## Decisions

| Topic | Decision |
|---|---|
| Storage | **Postgres** (its own database, `todone`). The spike's SQLite-on-NFS (WAL mode, unsupported by SQLite) is retired. |
| Sync | Own state-based sync, **not** a CRDT library or replication product. Per-field last-writer-wins registers, hybrid logical clocks, tombstones. See below. |
| Parent completion | A parent has its **own** completed flag. Subtask progress (2/3) is shown separately. Neither forces the other. When the last subtask is checked the UI may *offer* to complete the parent. |
| Sorting | Alphabetical / due-date / completion are per-list **view modes**. The manual order is always kept underneath, so sorting never destroys it. |
| Reminders | Belong to the **user who set them**, not to the whole list. A task can have several (each its own record); older single reminders are just one of them. A reminder can name someone it is **for**, and naming its own setter means "whoever has this task" (the app records that whenever a reminder is made with no one chosen, on a task that is nobody's or the setter's, on a list with other people on it; a reminder pinned to the setter with **Me** on someone else's task, and every reminder from before 1.35.0, name no one and stay the setter's; the one-off `RemindersFollowAssignee` at 1.35.0's first start pointed the live ones on tasks already given to someone else at that person, recorded as `data-reminders-follow-assignee-1.35.0`, with `SCHEMA_EPOCH` 8 so devices take the result in full) (`for_user`: an owner, editor or helper on the list). The server tells that person while they are the task's assignee, and the person who set it otherwise; it sends the row to both, lets the recipient change what answering needs (time, seen, removed) but not `for_user`, and re-points every reminder that names someone to the new assignee when a task changes hands (`followAssignee`, in the same transaction, deleted ones too, so the new person's copy is brought up to date). Reminders one made for oneself stay one's own when the task is given away (no prompt: sending one is done by making it again for them, because clearing `for_user` would leave the other person's phone holding a copy the server no longer tells it about). The app mirrors the delivery rule in `reminderIsMine`, which the Reminders screen, the counts and the details all use. |
| Sharing roles | `owner` (stored on the list, separate from membership), `editor`, `helper` (acts on existing tasks, below), `viewer` (read-only). |
| Moving tasks | Not in v1. A task's list and a subtask's parent are fixed at creation. |
| Auth | Authelia **OIDC** (or, with `AUTH_MODE=local`, accounts ToDone keeps itself: argon2id passwords, see [SECURITY.md](SECURITY.md)), then the app issues its own long-lived session (forward-auth breaks PWA fetches when a session expires). Account management (password etc.) stays in Authelia. |
| Statistics | Computed client-side from the local database so they update instantly offline. |

## Sync design

### Identity and clocks

- Every entity has a client-generated **UUIDv7**, so offline creates never
  collide and a re-sent create cannot produce a duplicate.
- Every device has a random **node id**. Each field write carries a **hybrid
  logical clock (HLC) stamp** `<13 hex wall-ms>-<4 hex counter>-<node>`.
  Stamps are fixed-width, so plain string comparison orders them.
- A device advances its clock past every stamp it pulls (HLC "observe"), so an
  edit made *after* seeing someone else's change always wins over it.
- The server rejects stamps more than 24 h in the future, so one phone with a
  wrong clock cannot win every future edit.

### Merge rule (per field)

Each field of each entity is an independent last-writer-wins register:

- incoming stamp **greater** than stored → incoming value wins;
- incoming stamp **equal** → already applied, no-op (this is what makes
  retries idempotent);
- incoming stamp **lower** → stored value stays.

Two people editing *different* fields (title vs due date) both survive. Both
sides use the same rule, so every device converges to the same state.

### Conflicts

A conflict is an incoming change that **loses**, whose value **differs** from
the winner, and whose stamp comes from a **different node** (a device's own
older, superseded edits are not conflicts). The losing value is never
discarded: it is stored in `conflicts` and shown to the user who made it
("Sam also changed this — keep yours?"). Resolving it is just a new, later
write.

`deleted` is also a register. Delete wins over a concurrent edit unless
someone later un-deletes.

### Incremental sync

- Every list has a monotonically increasing **version**. A push locks the
  list row, bumps the version, and stamps every row it changes with it. This
  serialises writers per list, so versions are gap-free in commit order and a
  client's per-list cursor can never skip a change (a global sequence cannot
  promise that).
- **Pull** sends the client's cursors `{list_id: version}`. The server returns
  each accessible list's rows with `rev > cursor` (everything for a list with
  no cursor), the new cursors, and which lists the user can no longer see
  (the client then deletes its local copy).
- A client must report **every list it holds** in its cursors. To refetch a
  list from scratch it sets that cursor to `0`; it must never *omit* a held
  list, because the server announces "removed" only for lists the client
  reports. (Found by the multi-user simulation: dropping the cursor after a
  rejected push left a client believing it was still an editor of an
  unshared list.)
- **Push** sends the queued changes. Each change succeeds or is rejected
  independently with a reason, so one bad change never blocks the queue.
- Live updates while the app is open come over SSE; pulling is always
  correct without it.

### Nesting rule

Tasks nest at most `MaxTaskDepth` (10) levels deep: a task in the list is level 1, its subtask level 2, and so on.
It is enforced on the server at create time: a task's parent must exist in the same list, and the walk up through
its parents must be shorter than the limit. A task's `list_id` and `parent_id` are immutable, which is what makes
this safe under sync: a task's depth is fixed when it is created, so two devices can never merge into something too
deep, there are no cycles to guard against, and the check needs no more than the list lock the server already takes.
A whole branch built offline arrives parents-first in one push and is judged against what the same push has just
created. The web app holds the same number (`MAX_TASK_DEPTH` in `web/src/lib/schema.ts`; a Go test checks the two
match) so it refuses early and draws the right screens.

**Deleting hides what is under it.** Deleting a task marks only that task; everything beneath stays in the database
and comes back if it is restored. A task counts as *visible* only when it and every task above it are live. Every
place that lists, counts, searches or reminds uses that one rule (the app's list, search, Today, the counts on the
home page, the reminders view; on the server the due-reminder query and the export), so a reminder on something the
person can no longer see never fires.

**Checking the real data.** The server reads every task once at start-up and logs how they nest (counts by depth,
anything pointing at a missing parent, another list, a loop, or deeper than the limit, and how many live tasks are
hidden by a deleted ancestor). It never changes data.

**On screen: zoom, one level at a time.** Nothing expands in place (it did until this change: a tint and a rail per level
blurred together once several branches were open, and gave nothing to focus on). A task with things under it shows a
count of how much is done across every level and a ›; tapping it *goes into it*. The page becomes that task: a trail
back up ("All tasks › Party › Day of"), its title with a **Details** button, a progress bar ("3 of 6 done, counting
every level"), and only its direct subtasks as rows, with the add bar adding under it. **Every task is a page**, including one with nothing under it: tapping it
opens an empty page with the add bar ready (so the first subtask is one tap away), and its details are behind the
**Details** button, ⋯ → Open details, or the `e` key. A **home** button is in the top bar of every screen but the lists screen (`TopBar`) and goes
straight to the lists, since ‹ steps up one level at a time. While a task still has open subtasks its checkbox is a **progress ring** (`ProgressRing`: the count
of everything under it, with an arc): it is finished by finishing what is under it, so there is nothing to tick by
accident, and tapping the ring goes into the task like the rest of the row. Finishing it early is ⋯ → *Mark done*; a task
that is done is an ordinary checked box again, so a tap reopens it. The level is in the address (`#/l/<list>/z/<task>`, with `/t/<task>` on top when details are
open), so Back goes up a level, a reload, a link and "restore where I was" all land in the right place, and details
opened from a level keep it. A link straight to a nested task (search, a reminder, a notification) lands on the level
it is in, so closing its details leaves it in view; that is the only time a level is chosen for you
(`App.sheetDepth` counts details opened from inside the app, which never are). A level whose task is deleted shows the
list's top instead, and Undo puts you back inside it. Details open one task at a time, with a trail back up and each
subtask a way further down, so deep trees never depend on a narrow screen holding a deep indent. Which branches were
open is no longer a thing, so nothing about it is remembered on the device.

### Ordering

`position` is a base-62 **fractional index**. Inserting between two items
generates a key strictly between theirs without touching any other row, so two
people reordering offline do not clash. Equal keys (two devices inserting into
the same gap) are ordered by id, which is deterministic on every device.

## Interface

Principle: the main screens are quiet, and everything else is one tap away.

- **A task is one line**: checkbox, title, small chips only when something is
  set (subtask progress, due date, reminder), and a "›" to its page. Tapping a task with nothing under it opens a **detail sheet**
  with notes, due date, reminder, a way to its subtasks and Delete. The sheet neither **lists nor adds** subtasks:
  those are done on the task's own page (ticking, renaming, dragging, deleting, nesting, adding, and Check all /
  Uncheck all in that page's menu, with Undo), which is behind the sheet or beside it on a wide screen. A second list
  showed them twice, and a second add field hid all but the one being added. What the sheet has instead: one row,
  "Subtasks · 2 of 8 done ›" (every level counted), that goes to that page; it is left out when that page is already the
  one showing, and when there are no subtasks yet (the first is added by way of the row's "›", which opens the page with
  the cursor in its add box). The sheet is part of the address (`#/l/<list>/t/<task>`), so the
  Back button closes it.
- **Adding is at the bottom of the screen**, where a thumb reaches, and stays focused for rapid entry The microphone sits in the add bar beside the send button (its panel is rendered after the bar, because the bar is positioned with a transform, which would capture a fixed pop-up inside it), which leaves the top bar to the title, search, the bell and the menu.
- **Icons.** The app's few action icons are drawn (`Icon.svelte`: one outline style, one stroke weight, coloured by their text) rather than emoji or text glyphs, which look different on every phone. Emoji remain only in content people chose (list icons) and a few labels.
- **Menus** never run behind a bar fixed at the bottom (`Menu` measures the add bar or selection bar and stops above it), and a menu on a button at the bottom opens upwards (`up`), lined up with its own button (`align`).
- **Select tasks** is a two-row bar: the count and cancel on top, then labelled actions. Rows hide their stars while picking but keep the star's space so nothing shifts.
- **Where a new task goes: on top, at every level**, however it arrives (typed, voice, share sheet, extension, moved
  there), so nobody has to remember a rule and what was just added is in view. Add several and Import a checklist put
  their block on top in the order written, at each level (they insert last-first), as do several moved together; a copy
  sits right after the original; Trash restores to where it was. Until 1.12 a subtask typed under a task went to the
  bottom while a spoken one went to the top. Nothing already stored is reordered. Sorted lists (A to Z, due date) are
  not affected. The order key for "before the first" (`fracindex.before`) steps down one digit at a time, so a level
  that only ever gets new tasks on top lengthens its keys by about a character per 30 additions.
- **List options** live in a ⋯ menu: a bottom sheet on a narrow screen, a dropdown on a wide one. So that its first
  page fits without scrolling, Share, Sort, Done tasks and List settings are pages that replace it, with Back (Escape
  goes back before it closes). Inside a task it offers **Task actions…** (the row's quick actions, so there is one set
  of them) and Share link, then the subtasks' items, with the whole list's under List settings.
  `tests/ui/menuinventory.test.ts` holds every action, per role and state, so a rearrangement cannot drop one. Sort is a view
  (My order, A to Z, Due date). **Finished tasks stay where they were ticked**, struck through: there is no Done
  section and no setting for how they show (a Done group made a ticked task vanish and, with zooming, put one at every
  level). Tidying up is explicit and lives under **Done tasks** in the list menu, acting on the level you are looking at:
  **Hide done** (a view on this device only, remembered per list, never synced; it also turns reordering off, since the
  rows on screen are then not every task), **Move done to bottom** (only in My order and only when a done task has an
  open one after it; positions are rewritten, with Undo), **Uncheck all** and **Clear done** (with Undo). When every task
  at a level is done the page says "All done" above them.
- **Completed lists**: a list whose tasks are all done (and which has at least
  one) moves into a **Completed** group at the bottom of the Lists screen,
  collapsed by default; un-ticking a task brings it back.
- **Sync status** is a small dot that only becomes words when there is something
  to say (offline, syncing, N waiting, a problem), and appears on every screen.
- **The Inbox** is not a smart list but is shown with them: the last card (home page and sidebar) that opens the person's
  own list named Inbox (`lib/inbox.ts`: owned, any case, preferring one shared with nobody) and counts what is left in it.
  That list is left out of the lists below. With no such list the card is absent and the row stays three wide.
- **Today and Important** are two smart lists at the top of the Lists screen, with
  counts. *Today* is every open task due today **or** with one of my reminders
  today (overdue tasks are not included). *Important* is every open starred task.
  Both span all my lists (archived ones excluded), include subtasks as tasks of
  their own (shown with their parent's name; a subtask is never pulled in just
  because its parent matches) and are computed on the device, so they work offline.
- **Important** is a boolean field on a task, shared by everyone on the list like
  any other field (a read-only member cannot change it).
- **Notes** are the one description field, at the bottom of the task sheet below
  the subtasks.
- **Reopening the app** returns to the last list, open task or view: the app saves
  its address per person on the device and restores it on a launch with no address
  (a link or notification that names a place is never overridden). A list or task
  that no longer exists falls back to the Lists screen.
- **Quiet sync**: a routine sync (a live update from someone else, your own edit
  going out) leaves the top bar alone; the words only appear if it is still going
  after 1.5 seconds. Offline, errors and signed-out are shown at once.
- **Reminders on a read-only list** are allowed: a reminder is personal (only its
  owner sees it) and changes nothing shared. Their notification offers Snooze but
  not Done, since completing the task is an edit they may not make.
- **Saved links** (Review/Watch later): a task has an optional `url` field. A task
  with one shows the site name and a ↗ button that opens it in a new tab, and the
  sheet shows the link above the due date. The page's description goes in the notes.
  New links go to the **top** of the list; saving a page that is already in the list
  does nothing (the `#fragment` is ignored). Links come in two ways: **Android's share
  sheet** (the installed app registers as a share target and opens a "save to which
  list" screen, offline-capable because it just adds a task locally) and **a Chrome
  extension** that posts to the capture API with a personal connection code (see API.md).
  iPhone is not supported yet (Safari has no web share target).
- **Add by voice** (microphone button in the top bar of the Lists and list screens): tap, say a sentence such as
  "add milk eggs and bread to shoprite groceries on friday at 9 AM", and it is sent to the same server pipeline the
  Android phone/watch app uses (`POST /api/capture/say`, see API.md), which works out the items, list or task,
  due date and reminder, and files anything doubtful for review. The answer is shown in the panel. From inside a list,
  a sentence naming no list goes into that list. The browser's own speech recognition does the listening
  (Chrome and Edge, on desktop and Android; it sends the audio to Google). Where there is none (Firefox, and I believe an
  iPhone Home-Screen app) the same panel offers a text box, which the keyboard's microphone can dictate into. With no
  connection the sentence is kept on the device and sent when the app is back online (same id each time, so
  a retry never adds it twice).
- **Voice launcher**: opening the app at `/?voice=1` shows the voice panel and starts listening by itself (the
  address is tidied so a reload does not restart it; if the browser will not start listening without a tap, a
  big microphone is ready). It is offered two ways: the installed app's icon menu (long-press the home-screen
  icon, "Add by voice", from the manifest `shortcuts`), and a home-screen shortcut of its own: in Chrome on Android,
  open `https://todone.example.org/?voice=1`, menu, Add to Home screen, Create shortcut. If ToDone is installed, that
  icon opens inside the installed app. When the microphone is refused, the real permission state says why (blocked,
  not asked yet, or refused although allowed).
- Light and dark themes, 44-pixel touch targets, 16-pixel inputs (no iOS zoom).

A person can change this for a list: a button in the add box (an arrow against a line, so it is not mistaken for the
send arrow) flips between top and bottom, and the send arrow follows. It is stored as `add_bottom` in that person's own
settings for the list (`listpref`), so it follows them to every device and nobody else's changes; the server reads it
when placing what they say. "Bottom" is the very end, below ticked tasks too. It covers the add box, "Add several…" and
voice. Shared links, imports, moves and "Needs review" notes stay on top, where they are noticed. The button is left
out of a sorted view, where position is not what is seen (the setting still applies).

## When the page is not the build the server runs

A page that stays open keeps running the code it loaded with (an installed app on a phone can stay old for days). When
the server is updated underneath it, the old page can write things the way the old version did to data the new version
reads differently, which damages lists quietly. So the page checks itself against the server on every reply.

- **Identity.** Each web build gets one id (`vite.config.ts`: the release plus the time), compiled into the page
  (`__BUILD_ID__`) and written beside the app as `build.json`. The server embeds that app, reads `build.json` at start
  (`Server.SetApp`) and stamps every `/api/` reply, errors included, with `X-ToDone-Build` and `X-ToDone-Version`. Two
  builds of the same release differ, so a rebuild for dev is caught. No build file (a fresh clone, a test server with no
  app) means nothing is compared.
- **The page decides** (`lib/buildcheck.ts`, `Api.onServer`): different build means a mismatch, called older, newer or
  rebuilt by comparing the release numbers.
- **Stops, loudly.** `VersionMismatch.svelte` is a centred, blocking dialog that cannot be dismissed: "ToDone has been
  updated", what could go wrong, that nothing is lost, and one large **Reload now**. The page behind is switched off
  (`inert`), and the dialog itself has the focus, not its button, so someone typing when it appears cannot press
  Reload with a stray space or Enter and lose a half-written task. `Engine.pauseSync` stops all syncing; edits made
  meanwhile stay on the device and are sent by the reloaded page.
- **The server refuses too.** The page sends `X-ToDone-Client-Build` with every request; the server answers any
  non-GET request from a page whose build is not its own with 426 ("this page is out of date: reload it"), still naming
  its build so the page can explain. GET requests are allowed. Requests that send no build (older apps, the extension,
  scripts) are not affected.
- **Getting out.** Reload asks the service workers to fetch the new files, waits for them to take over, then reloads. If
  the page after that is still not the server's build (the browser held on to old files; remembered in sessionStorage),
  the dialog says so and offers to remove the app's saved files and service workers and reload. Neither touches the
  device's database, where the lists and unsent edits live.

## The Helper role

A third way to be on someone else's list, between editor and viewer: an **helper acts on the tasks that are already
there but cannot add, delete or restructure them.** It is for the partner or child who ticks off the chores, and for
anyone who is given tasks but should not be able to change the list itself.

| | Owner | Editor | Helper | Viewer |
|---|---|---|---|---|
| See everything on the list | yes | yes | yes | yes |
| Tick and untick tasks (including repeating ones, parents and subtasks, Check all / Uncheck all) | yes | yes | **yes** | no |
| Be given tasks, and give them to anyone who can work on the list | yes | yes | **yes** | no |
| Set or clear due dates; edit notes | yes | yes | **yes** | no |
| Their own reminders and list settings (always personal) | yes | yes | yes | yes |
| Add tasks or subtasks, import, save a link into the list, add by voice | yes | yes | no | no |
| Rename, reorder, move, nest, duplicate | yes | yes | no | no |
| Delete, restore, clear done, move done to the bottom | yes | yes | no | no |
| Star, add a link, change what repeats | yes | yes | no | no |
| Rename, recolour or delete the list; change who is on it | owner only | | | |

**Where it is decided.** The server is the authority: `Store.Push` refuses a helper's change to a task unless every
field in it is in `merge.HelperTaskFields` (`completed`, `assignee`, `due_date`, `last_done`, `description`), and
refuses any change to a task that does not exist yet ("a helper cannot add tasks"). A change is judged whole: a tick
with a rename tucked in is refused entirely. A test fails for any task field that is in neither that set nor
`HelperDeniedTaskFields`, so adding a field forces a decision. The same list is in the web app
(`HELPER_TASK_FIELDS`) and a conformance vector fails if the two differ. The app hides what the server would refuse
(`Engine.canWork` for what a helper may do, `canEdit` for everything else), so a refusal is never the first sign.

**What it looks like.** The list has no add bar, drag handles, row stars or row actions, and its menu has no Add several,
Import, Move done or Clear done (Uncheck all and, on a task's own page, Check all stay). The details keep the tick,
Assigned to, the date chips and the notes; the title, star, link, Repeat and the foot (Move, More, Delete) are off. The
list is marked "helper · shared by …" and the lists page says "helper". The owner chooses the role in People, which
says what each role means as it is chosen.

**Roles change while people are working.** A role is read from the server on every sync, so a change reaches the
person's screen by itself (their check boxes lock or open). Work done offline under a role that has since been taken
away is refused when it arrives, and the app rebuilds that list from the server, so the screen then shows only what the
server kept: a tick made as a helper who was made a viewer meanwhile is dropped; the same tick made as an editor who
became a helper is kept while an add made in that time is not.

## Repeating tasks, assignment and plain words

**Repeating tasks** (`repeat`, `repeat_every`, `repeat_days`, `last_done` on a task). Completing one is an ordinary edit
made by the device: it sets `due_date` to the next date, `last_done` to today, leaves `completed` false and unticks
the subtasks, in one change (Undo reverses all of it). The next date is the first date that fits the pattern **strictly
after both the old due date and today**, so a week missed does not leave it overdue forever; a task with no date counts
as due today; month ends clamp (31 becomes the last day) and 29 February falls on the 28th in other years. This is
`recur.NextDue` in Go (`internal/recur/duedate.go`) and `nextDue` in `web/src/lib/recurtask.ts`; 5,500+ generated
cases are replayed by the web conformance test. Task repeats are separate from reminder repeats (which only the
server advances): a reminder typed with a repeat fires once.

**Plain words.** `internal/when` (Go) finds a date, time and repeat in a sentence; the server uses it on dictated
sentences and `web/src/lib/spoken.ts` is a line-for-line TypeScript port used by the add bar. Both are checked against
14,000+ Go-generated sentences, so the preview while typing is what the server would have done. Whatever was
interpreted rather than stated (no AM/PM, "next friday", a time already passed) is shown as a note under the preview.
A sentence that is only a date is never turned into an empty title; the X keeps the words as typed.

What it understands, beyond a day, a clock time and "every …": **next week** (the coming Monday) and **next month**
(the 1st), both noted as interpreted; **this weekend** (the Saturday, as the task's "This weekend" choice); **in N
months**; a **part of the day** beside a day ("tomorrow morning", "saturday night", "this evening"), which is 9 AM, 2 PM,
6 PM and 8 PM when no time is said (noted as a choice) and settles AM or PM when one is ("tomorrow evening at 7"); **on
the 1st** (the next time that day of the month comes round); a **year** (`dec 3 2027`, `12/3/2027`, `12/3/27`); a day
before a month name (**3 dec**, `on 3 dec`; a bare "5 may" with no "on" or ordinal is a quantity, not a date);
**every other tuesday** (every two weeks); **monday, wednesday and friday** with no "every" (taken as every week, and
noted); and **remind me to …**, which is left out of the title and, with no time said, sets a reminder at 9 AM (noted).
What is deliberately left alone: the nth weekday of a month ("first monday of the month"), a part of the day with no
day beside it ("morning routine"), short forms ("tmrw", "fri", "eow", "end of month"), and anything that is not a real
date. Because the server's parser is the one source, a dictated sentence (watch, phone, `/api/say`) and a typed one
come out the same; a guess in a dictated sentence adds the usual "To review" note, as "next friday" always has.

**Assignment** (`assignee`, a user id). Chosen from the owner, editors and helpers of the list (viewers cannot act on tasks).
The server checks membership on every push that sets it; clearing it is always allowed. Someone who later leaves the
list stays named on the task ("Someone"), and the picker says they are no longer on the list. Moving a task to another
list keeps the assignee only if that person can work on the destination.

**Parents and subtasks stay in step.** `Engine.complete` is the one place a person ticks or unticks a task. It first
changes the task itself (a repeating task moves to its next date and starts its subtasks again instead). Then, going
down, every live task under it takes the same state (`subsTicked` / `subsUnticked` count the ones that changed).
Then, going up, ticking walks the parents: an open parent whose children are now all ticked is ticked too (a repeating
one moves on and the walk stops there), an already-ticked parent is passed over, and the walk stops at a parent that
still has something open; unticking walks all the way up and reopens every ticked parent, even past an open one (older
data can have a ticked grandparent over an open parent). `addTask` reopens ticked parents above a new open subtask in
the same way. It returns the titles it changed (`also`, `reopened`) and one combined `undo`; `lib/completion.ts` words the toast, which stays silent for a plain tick. These are
ordinary edits, so nothing about sync changes: if two devices disagree (a child added while the last one is ticked) the
per-field merge decides and the next tick or add corrects it. Done lists, completed groups and counts stay derived
from tasks; a list is never marked complete itself.

Deleting a task, moving it away and "Check all" can also leave a parent with nothing open under it, so each ends with
`finishEmptied`, which walks up from there and finishes it by the same rule. Two differences from ticking: a parent
with nothing left under it stays open, and a repeating parent is not moved on (only a tick does that). A move of
several tasks looks once, after all of them have gone. Uncheck all does not cascade down or finish anything, but under a ticked task it reopens the tasks above. Because
sync can still leave an open parent over finished subtasks, a row shows the ring only while something under it is
open, and a checkbox otherwise.

**Keep on top** is a boolean on the task (`on_top`), not a position. Display order puts `onTop && !completed` first under
every sort (`keptOnTop`); positions are untouched, so a task returns to its place when released and the flag survives
ticking and unticking. Position arithmetic therefore reads siblings by position alone (`byPosition`), never in display
order, and `reorder` translates a row number into a place within the task's own group. Editors only (a helper may not
reorder).

**Moving, copying and re-parenting are one routine.** A task's list and parent are fixed at creation, so moving it
to another list, putting it under another task (`moveUnder`, which also brings a subtask back to the top level), and
duplicating it (`duplicate`) all go through `Engine.relocate`: write a copy of the branch at the new place, then (for a
move) delete the original, carrying the person's own reminders. `moveUnder` refuses a place inside the task's own branch
and any place that would take its deepest descendant past the limit; the picker only lists places that work. A
duplicate sits right after the original with everything unticked and no reminders.

**Quick actions and picking several.** `lib/longpress.ts` turns a 500ms press (movement of more than 10px cancels it, the
click that follows is swallowed, checkboxes and links keep their own taps) or a right-click into "open the actions". The
actions sheet and the selection bar share state on `app` (`actionsFor`, `selecting`, `selected`), so rows need no extra
props; selecting ends when the list is left. Bulk actions loop over the single-task engine calls and return one combined
Undo. **Move…** works for any picked tasks, subtasks included, to any list including the one they are in (then it only changes their place, as `moveUnder` does); those whose parent is also picked travel with it. **Select all** picks the whole level of the first task picked.

**Moving keeps everything.** A move is a copy into the new list, so every field has to be copied by name; a test
compares all task fields before and after so a new field cannot be forgotten.

## Wide screens

From 960px a sidebar (views and lists, width 200-480px, remembered on the device) sits on the left and the page is
centred in the rest. The page only makes room for it (`.shell.with-sidebar`) when the sidebar exists, that is for a
signed-in person, so the sign-in and loading screens stay centred on the whole window. A task's details dock as a right column (`Sheet dock`) instead of covering the list; other sheets
stay modal. Below 960px nothing changes. Dropdown menus are capped to the room under their button and scroll.

## Everyday shortcuts

- **Add several**: pasting a multi-line list into the add bar (or via the list menu)
  opens a sheet with one task per line (bullets, numbers and checkboxes stripped);
  the same for subtasks. **Clear done** and **Uncheck all** reset a
  shopping list; all have an Undo.
- **Opening a task from a view** (Today, Upcoming, Important, the Reminders tabs, Search) goes into the task exactly as
  tapping it in its list does (`#/l/<list>/z/<task>`: its page, with Details one tap away), never straight to the
  details sheet. Back returns to the view. The activity feed and the share-sheet "Open it" still open the details.
- **Due, repeat and reminders on the task sheet** (`TaskSheet.svelte`).
  Nothing a person needs is folded away, and each job has one place:
  - *Due*: Today, Tomorrow, This weekend, Next week, and **Pick date…**, which opens ToDone's calendar in a popup.
    A date picked that way shows as its own highlighted chip (which opens the calendar again, on that day); *No date*
    clears it. Someone who can only view the list sees the date as text.
  - *Repeat*: one row that is itself the dropdown (Never, Every day / week / month / year; it reads "Needs a date"
    and is off until the task has a date, since a task repeats from its date). Once it repeats, the number, the weekdays
    and a line saying when it was last done sit right below it, with nothing more to open: one control, not a row that
    opens a dropdown. This is the only thing called Repeat on the sheet; the reminder's own repeat is called "Repeat this reminder".
  - *Reminders*: always on view with a count, "No reminders yet" when empty, and one **+ Add reminder** button. It opens
    a **popup** (`ReminderPopup.svelte`), so nothing on the sheet moves: a short list of one-tap times (In 1 hour, This
    evening while it is still before 7 pm, Tomorrow morning, This weekend, Next week, the day before a due date), **On the
    due day** (greyed, saying why, without a due date) and **Pick date & time…**, which shows the calendar in the same
    popup. Tapping a reminder changes it there. Adding or changing one says what was set, with Undo, and the same time
    is never added twice. **Remind me…** in a task's press-and-hold menu opens the same popup. On a wide screen the
    popup sits beside what was pressed; Escape closes only the popup.
- **The picker is ToDone's own** (`ReminderPicker`, `DayCalendar`, `TimePick`), not the phone's: Android Chrome draws
  its date and time picker itself, where the chosen day and AM/PM were hard to make out, and a `datetime-local` field
  saved as soon as its value was complete (a 24-hour clock saved 15:04 while 15:45 was being typed). The chosen day,
  hour, minute and AM/PM are filled solid; a 24-hour device gets 24 hour buttons and no AM/PM; a time that has passed
  is refused; nothing is saved before the button. Under the calendar are four chip times (9, 12, 3, 6) and **Other…**
  for the hour and minute buttons; it starts on the next chip time still to come. Repeat and its time zone are folded,
  and belong to the one reminder being made, so a repeat is never left on for the next.
  Due dates use the same calendar in the same kind of popup (from *Pick date…* or a drop-down menu; past days are
  allowed there), and the morning summary and quiet hours times the same time buttons (saved on **Save time**). No
  screen uses the phone's own picker.
- **A reminder "on the due day"** has a clock time (`on_due`, "07:00") instead of a fixed moment. The apps keep its
  `remind_at` equal to the task's due date at that time, in the person's zone, so the server only ever sees an ordinary
  one-off time and nothing server-side changed except accepting the field. The default clock time is the person's
  **morning summary time** (`/api/settings`, `digestTime`), remembered on the device for offline use (`lib/morning.ts`,
  07:00 until one is seen). Another time (7 PM, say) is chosen in the time buttons that **On the due day…** in the popup shows
  (it starts at the morning time; Set reminder sets it). A weekly task with one of these gives a weekly reminder on its due day, as long as it is ticked
  (the date moves on tick); for one that fires every week whether or not it is ticked, use Pick date & time… with
  *Repeat* instead. `remind_at` is re-fitted by the engine whenever the date can have changed: setting or
  clearing it (`setDue`), giving a task a repeat that fills in a date (`setRepeat`), ticking a repeating task
  (`completeOne`, with Undo), and after every pull, so a date changed by another person or device is followed
  (`refitDueReminders`). With no due date `remind_at` is null: the reminder is listed as "waiting for a due date",
  is not on the Reminders screen, and cannot fire. Moving a task to another list takes it along.
- **Ticking a repeating task** moves its due date on and also this person's reminders on it, which would otherwise
  still fire for the occurrence just finished (the task stays open, and the server only skips reminders of completed
  tasks). "On the due day" ones follow the new date; other one-off ones are carried on by the same number of days at the
  same clock time; a reminder that repeats on its own schedule is left alone. The message says "reminder moved". Other
  people's reminders on a shared repeating task are theirs and are not touched from this device.
- **Move to another list (or a place in this one)**: a task's list is fixed at creation (it decides who sees
  it and which version counter it lives under), so a move is a copy into the new
  list followed by removal of the original, with Undo. Subtasks and the person's
  own reminders come along; others' reminders and the activity history do not.
  Any task can go (a subtask too), either to the top of the other list or under a task
  there (`moveTask(id, list, parent)`; `moveToListTargets` lists the places that leave room within
  the nesting limit). The actions menu, the details page and the selection bar share the two-step picker.
- **People picker**: `GET /api/people` suggests people by username or display name
  (and, with no text, those already shared with). Any signed-in person can find any
  other who has signed in, which suits a family app where everyone who can sign in is trusted.
- **Install prompt**: Android shows a real Install button when the browser offers
  one; iPhones (which have none) and browsers without one get steps (Share, then
  Add to Home Screen; the menu, then Install). A banner on the lists screen (14-day
  "Not now") and an Install entry in the account menu. On iPhone it says why:
  reminders only arrive once installed.
- **Appearance**: Automatic (follows the device), Light or Dark, kept on the device.
- **Recent activity** (`#/activity`, `#/activity/<list>`, `Activity.svelte`, `lib/activity.ts`), reached only from
  menus (account menu; a list's menu). Worked out on the device from field stamps and `by`, so no server change and it
  works offline, and it is *not* a history (only the latest write of each field is known). Filters (task name, who, list, kind,
  time in whole local days) narrow before the event limit. Who starts on others (`by` set and not me). `fold` joins three or more alike in a row
  (person, kind, target, list; same day, under 30 minutes apart). Fields written within 5 s of creation are part of
  creating; a repeating tick reads from `last_done`.
- **Help** (`#/help`, `Help.svelte`): short directions, one collapsed topic each. What can drift is shared or
  tested: shortcuts (`ShortcutList.svelte`, also the `?` sheet), role descriptions (`lib/roles.ts`, also People),
  and the voice examples (`web/testdata/help-voice.json`, run through the real parser by `internal/voice/help_test.go`).
  Change a gesture or a menu name and the wording here needs the same change.
- **Settings** (`#/settings`, `Settings.svelte`) is the one place for what a person sets for themselves, in this order:
  **Your day** (kept on the server, so it follows the person: notifications, morning summary and its time, quiet hours,
  snooze, time zone), **This device** (push on or off here, a test, the shared-list activity messages), **Appearance**,
  and **Saving into ToDone** (where shared things go; connection codes stay on their own page). A section that needs the
  server and cannot reach it says so without hiding the ones that live on the device. `#/settings/sharing` opens at the
  last section; `#/notifications`, the old address, opens at This device.

## Organising, finding and following

- **Me** (`lib/whose.ts`) means mine: `assignee` is me, or the list is not shared (nobody can be assigned there). It
  is the same on Today, Upcoming, Important, inside a shared list (where a task also stays if something under it is
  mine) and in the morning summary (`DigestTasks`). Because an unassigned task would vanish as it was typed, what is
  added in a shared list while Me or a person shows is assigned to them (add bar, add several, import; not voice, which the
  server adds). Reordering is off while a list is filtered, and so is anything
  that would reach a task not showing: Clear done and Select all stop at the filtered person's own rows (not a parent
  shown only to reach them), Check all / Uncheck all / Move done are offered with Everyone only, and changing the
  filter ends a selection. The Today, Upcoming and Important counts (home page, sidebar) follow the saved Me
  choice through `app.justMe`; per-list numbers count the whole list. Done on Today is different on purpose: what *I* ticked off.

- **A list's look is the owner's; pinning and archiving are personal.** Color and icon (everything on the List
  appearance screen) are fields of the list itself (`color`, `icon`). Lists used to carry `done_mode` and
  `hide_done_subtasks` as well; the server still accepts them, so older apps keep working, and the app ignores them. The server already lets only the owner change a list, so only
  the owner can restyle it, and everyone on the list sees the same. Members see the appearance screen read-only,
  with "Set by Olga". Pinned and archived stay one record per person per list (`listpref`, derived id), synced like
  a reminder and never sent to the other members, so even a view-only member has their own.
  Migration: before this, the look lived in the owner's own `listpref`. `Engine.adoptOwnLook` copies it onto the
  list once, after a sync, for each field the list does not have yet, so a look chosen since is never overwritten and
  nothing is copied twice; until then the owner keeps seeing their own settings. A member's older personal color or
  icon is simply no longer used (the `listpref` fields stay valid but are ignored for everyone but an owner who has
  not been migrated yet).
- **Search and filters** run over the local database (works offline): words must
  all match a task's title, notes, parent or list name; filters for done/open,
  due date (overdue, today, 7 days, has/no date) and shared/private lists.
  Filtering by assigned person waits for task assignment.
- **Who did what** is derived, not stored separately: every field already records
  who last wrote it and when, so "Completed by" / "Last changed by" and the
  recent-activity list are computed on the device. Limit: only the latest value of
  each field is known (check then uncheck shows once).
- **A task's History** is the full record, and is the server's (`store/history.go`, `task_history`): written inside
  `pushList` by comparing the task before and after the merge, so a resend or a losing edit records nothing. It is
  fetched when opened (`HistoryPopup.svelte`, `lib/history.ts`) and never stored on a device, so someone removed from a
  list keeps no copy and older apps are unaffected. It therefore needs a connection and says so: "You're offline"
  (nothing asked), "Couldn't load history" with Try again, and it loads by itself on reconnecting. A move is a new
  task, tied to the old one by `moved_from`; reading follows the chain while the person can see each list. Kept a year,
  and erased with the task when the Trash is emptied. Not copied to dev by the seeding tool. A person's reminder changes
  are entries only they are given (`private_to`, `history_reminders.go`); what reminders do by themselves is not said.
  Subtasks and move destinations are not stored as entries of their own: reading gathers what is under the task and
  turns the deletion half of a move into where it went, naming only lists the reader can see.

## Reminders in depth

- Each reminder: `remind_at`, `repeat` (daily/weekly/monthly), `tz`, `on_due` ("On the due day", see the task sheet
  section), `acked_for`
  (the occurrence the person has seen) and `last_due` (server-written).
- **Only the server computes repeats** (`internal/recur`), keeping the wall-clock
  time in the person's zone across daylight saving; monthly series stay anchored
  on their day (the 31st returns after February). When one fires it moves to the
  next future time and records what fired in `last_due`, which the app shows until
  acknowledged.
- **Named days:** a weekly reminder can name weekdays (`repeat_days`, 0 = Sunday) and a monthly one days of the month (1 to 31, or -1 for the last day). A day a short month lacks falls on its last day. With none named it repeats on the weekday or day of the first time. The first occurrence is moved to the first chosen day when the reminder is created.
- **Time zones.** A one-off reminder is an exact moment (UTC), so it fires correctly
  wherever the person is and each device shows it in local time; due dates are plain
  dates read against the device's own date. A repeating reminder has a `tz_mode`:
  `follow` (the default for new ones) fires at the same clock time (`wall`, e.g.
  09:00) wherever the person is, read in the zone their device last reported;
  `fixed` stays on the zone it was made in (`tz`), as does any older reminder with
  no mode. The app reports its zone (`PUT /api/settings/zone`) when it opens and
  when it returns to the foreground; when the zone changes the server re-times the
  person's pending following reminders to the new zone, and quiet hours use it too.
  Editing a reminder's time records the zone it was edited in. Limit: the server only
  knows about a move once the app has been opened there. The zone database ships in
  the binary.
- **Snoozing a repeating reminder** adds a one-off reminder and leaves the schedule
  alone; snoozing a one-off moves it.
- **Preferences** (`/api/settings`): notifications on/off (reminders still show in
  the app and repeats still advance, nothing is replayed later), quiet hours
  (held until they end, overnight windows work), snooze length and nagging.
- **Nagging** (`internal/reminders/nag.go`, `internal/store/nag.go`, 1.22.0). When a reminder has been announced
  and its task is still open, it is announced again after the person's gap (default 1 hour; 5 to 1440 minutes, the
  app offers 30 min to 4 h), up to `MaxNags` = 3 more times and for at most `NagWindow` = 24 hours. On by default for
  everyone, switchable in Settings → Your day. State is in `reminder_state` (`nag_for` = the occurrence that went
  out, `nag_count`, `nag_started_at`, `nag_next_at`), so it survives restarts and a repeating reminder that has
  already moved on to its next time still nags about the one that fired (matched through `last_due`). A series
  starts only when a push was actually delivered, and ends when: the task is done, deleted, or hidden by a deleted
  list or ancestor; the person acknowledges, snoozes (`SnoozeReminder` ends it) or moves the reminder; they turn
  nagging or notifications off; or the limits are reached. It is not an end if the task is reopened inside the
  window (it is the same unanswered reminder). Rules shared with reminders: quiet hours hold a repeat without using
  it up; a failed send is retried after 5 minutes and is not counted; a gone device or no device ends the series;
  only the reminder's owner is ever notified, and a viewer still gets no Done button. A repeat uses the same
  notification tag as the first (it replaces it) with `renotify`, so Android alerts again instead of swapping it
  silently. The switch is stored inverted (`nag_off`) and `PUT /api/settings` starts from the saved values, so an
  older cached app that does not know the fields can neither turn nagging off nor fail validation.
- **Morning summary** (`internal/reminders/digest.go`, in the same pass as reminders). For each person with a device
  it works out their local day and time of day from the zone their device last reported, and sends one notification
  (no id, so no Done/Snooze, tag `daily-summary`, opens Today) once that time has come, if they have it on. The local
  day last handled is kept in `digest_state`, so it goes out at most once a day even across restarts, and a day with
  nothing due is recorded as handled rather than re-checked all morning. Rules: only tasks the person can see (owner
  or member, live list, no deleted task above), not completed, due today or earlier, and theirs by the same rule as "Me" in the app (assigned to them, or on a list with no members)
  (`DigestTasks`); quiet hours hold it until they end; it is dropped once `digestWindow` (3 hours) after its time, so a
  server that was down at 07:00 does not announce "today" at lunchtime; a busy push service is retried on the next pass.
  Limit: like quiet hours it depends on the app having reported the zone, and a task that becomes due later in the day
  is not announced (it is a morning summary, not a reminder).
- **Telling people about shared lists.** Two small things, neither a reminder. (1) When the owner adds someone new, the
  server (`notifyShared`, after answering the request, via `reminders.Deliver`, the same delivery code as reminders)
  sends that person one push if they have notifications on, are not in quiet hours (skipped, not held: it would be stale)
  and have a device. A role change is not announced. (2) In the app, `Engine.ingest` notices when a task we already had
  becomes done by a field whose author (`by`, stamped by the server) is someone else, and calls `onOthersDone` once per
  arrival; the app (`announceOthersDone`) turns that into one plain toast, unless the device turned it off (a
  localStorage switch in Settings, under This device) or the toast area is showing something with an Undo. It stays silent
  for the person's own edits coming back, a list's first fetch, and tasks that arrive already done.
  There is deliberately
  no push for completions: a busy shared grocery list would mean a notification per tick.
- **Telling someone a task is theirs.** `Store.Push` notes every task whose winning `assignee` is now a different
  person than before and not the person pushing (so a change that loses the merge, a repeat, a clear, and a
  self-assignment announce nothing), and after commit hands the list to a handler once per push. The API's
  `notifyAssigned` sends each person one notification (one task: names it and opens it; several: the first three titles),
  with the same rules as the share notice (notifications on, not quiet hours, a device). Batching is per push request,
  which is how the app sends a bulk assignment; there is no delay timer. In the app, `Engine.ingest` raises
  `onAssignedToMe` for the same event (also for a new task arriving with the person on it, but not for a list's first
  fetch), shown with the same toast rules and the same per-device switch.
- Screens: Due now (Done / Got it / snooze / remove), Upcoming (by day) and
  Overdue (tasks past their due date).

## Reminders and platform limits

- **Online:** the server schedules the push (already proven on iPhone and
  Android in the spike).
- **Created or changed while offline:** the server cannot know about it until
  the device syncs. If the time has already passed by then, it fires
  immediately on sync, late.
- **No local scheduling:** browsers cannot schedule notifications on the
  device (the Notification Triggers API was never shipped). Android may
  background-sync after reconnecting; **iOS has no background sync at all**, so
  queued offline changes upload only when the app is next opened.
- **Fallback:** an in-app reminders view lists everything due or overdue.
- **iOS notifications:** need the Home Screen install, no action buttons, no
  custom priority. **Android (Samsung):** the user must enable *Manage
  notification categories for each app*, then *Allow pop-up* on the General
  category.

## Build order

1. Spec and design (this). **Done.**
2. `hlc`, `fracindex`, `merge` — pure packages, fully unit-tested. **Done.**
3. Postgres schema and store (sync push/pull), integration-tested. **Done.**
   Multi-user simulation framework ([TESTING.md](TESTING.md)). **Done.**
4. Auth (Authelia OIDC) and the HTTP/SSE API ([API.md](API.md)). **Done**;
   the simulation also runs over HTTP.
5. Local-first PWA (Svelte + Vite + TypeScript). **Slices 1-2 done**: engine, offline shell, lists, tasks, subtasks, sorting, drag order, bulk check with undo, statistics. **Sharing UI and the conflict review are done too** (People panel, plain-words Review screen). **Reminders are done** (slice 5): per-person reminders, web push with Done/Snooze buttons, the in-app Reminders list as the offline fallback, and per-platform instructions (now in Settings). Remaining: recurring reminders and a people picker for sharing (both beyond the must-have list). The
   simulated `Client` (`internal/sim/client.go`) is the reference for what it
   must do (base stamps, cursor rules, rebuilding after a rejection).
6. Reminders, in-app view, sharing UI, statistics, polish.

## Keyboard

The mouse and the keyboard share one idea of "the current task": the row that has the focus (`li.task:has(:focus-visible)`
is tinted, and the control inside it has the usual focus ring), so nothing is stored or synced for it. `lib/rowkeys.ts`
maps keys to actions as a pure function (no Ctrl/Cmd/Alt, nothing in a text box, a capital letter is not a shortcut) and
`ListView` runs them on the row the key was pressed in:

- **Move** with ↑ ↓ or j k, Home and End; ↓ past the last task goes to the add bar; the Lists screen's cards work the same.
- **Go in** with → (Enter on a task is its button's own action), **up** with ← or Backspace (at the top of a list they do
  nothing, so they cannot take someone out of the list by accident), and **Esc** goes up a level, but only when nothing
  else is open (a sheet, a menu, picking several, or the add bar each take the Esc first; in the add bar it leaves for the
  first task).
- **Act**: `x` tick, `s` star, `e` details, `m` the task's menu (a view-only member gets the details), Delete (with an Undo),
  and Shift+↑/↓ move the task, which is the keyboard way to reorder. Reordering is refused where a position would mean the
  wrong place: a sorted list, or with done tasks hidden. What these do that does not otherwise show (a tick, a move) is
  spoken through a polite live region (`app.announce`).
- **Focus is only moved after a key press** (`lib/focusmode.ts`), never after a tap or click: arriving at a level puts it on
  the row you came out of, else the first task, else the add bar; a sheet gives it back to what opened it when it closes.
  Something that already has the focus (the add bar, a sheet) is never robbed of it.

Not built yet: a quick switcher (Ctrl/Cmd+K), multi-select from the keyboard, inline rename.


## Opening the local database with other windows open

Signing out deletes the device's IndexedDB. A second window holding it open blocks that delete, and the next `open`
then queues behind it for ever. So `Db.open` passes `blocking`/`terminated` handlers that close the connection and call
`onRemoved` once; the engine stops and reports `onDatabaseRemoved`, and the app restarts (`app.restart()`), landing on the
sign-in page. As a backstop `app.init` gives `Engine.open` `openTimeoutMs` (10 s) and then shows an error that names the
cause. Tests: `tests/dblet.test.ts`, `tests/ui/dbwindows.test.ts`, and the e2e `twoWindowsScenarios` (real Chrome, two tabs).

## The Trash

`deleteTask`, `deleteMany`, `deleteList` write `deleted` and `trashed`; `restoreTask`/`restoreList` clear both. Silent
deletions (`relocate`'s old rows, Undo of an import via `deleteMany(ids, false)`) write `deleted` only, so
`Engine.trash(now)` (deleted **and** trashed, within `TRASH_DAYS`, with a title, in a list the person can edit, with no
deleted ancestor; lists only for their owner) never lists them. `restoreFromTrash` reopens finished ancestors when
something open returns. Content is emptied at 30 days by the server (`store.PurgeTrash`, daily, leaving a stub) and on
each device (`Engine.emptyExpiredTrash`, at open and after every pull). `SCHEMA_EPOCH` is 3 because of the new field.
Screen: `Trash.svelte` at `#/trash`; tests `tests/trash.test.ts`, `tests/ui/trash.test.ts`,
`internal/store/trash_test.go`, e2e `trashScenarios`.

## Users

`#/admin` (`Admin.svelte`, `lib/admin.ts`) calls `GET /api/admin/users` and shows one card per person, most recently
seen first. Offered in the account menu only when `/api/me` says `isAdmin`; the server enforces it anyway.

## Reordering, the list look, and Copy as text

Every row has a drag handle while `reorderable` (own order, not hiding done tasks, more than one task, not selecting);
a drag starts only from the handle, so press-and-hold on the row still opens the actions. The top bar shows the list's
icon (`TopBar` `icon`; no colour line, which was tried and removed). The sidebar ends with Trash (with its count); new lists are made on the home page. `lib/listtext.ts` builds the Copy as text text, for a whole list or (inside a task, *Copy tasks as text*) what is under it. Going back out of a task restores
the scroll position of the level (`lib/levelscroll.ts`); `Sheet` counts its scroll locks so stacked sheets cannot leave
the page locked.

## Decisions added after 1.12

- **Ticking has one set of rules, written twice.** The app applies them itself (it must work offline); the server needs
  them only for the notification's Done button (`internal/store/complete.go`). Both are held to
  `web/testdata/complete-cases.json`. A change to how ticking behaves goes in that file first.
- **Voice endings.** Added, review, saved, failed: the same four everywhere (`web/src/lib/cue.ts`,
  `android/shared/.../Signal.kt`).
- **Shortcuts** are `pins` in the person's own `listpref`: per person, synced, at most 50 a list. Two devices pinning
  different tasks of one list while both offline keep only the later change.
- **No template type.** "Duplicate list" and "Start again" cover reuse; a template flag can come later if master lists
  start getting in the way.
- **Sort is per person and follows them** (`sort` in their `listpref`). It used to be kept by each device; a device's
  old choices are carried over after its first pull, and never over a value the account already has.
- **One details panel on a wide screen.** Choosing another task replaces the history entry rather than adding one.

## Categories (1.20)

A list can have categories: a shared `category` entity (`list_id` immutable, `name` 1-60, `color` one of five, `position`,
`deleted`), and a task field `category_id`. A person's `group_by_category` list preference (default on) says whether the
list is shown in sections. Decisions:

- **One category per task, and each list owns its set** (max 30 live). A category is never shared between lists, so a
  list's rules and members decide who sees it. Cross-list pages show a task's category as a label only.
- **Editors and owners change categories and file tasks; viewers and helpers cannot** (`category_id` is helper-denied,
  and the server refuses category writes from both roles).
- **Deleting a category does not rewrite its tasks.** They keep the stale `category_id` and show none (`Engine.categoryOf`
  returns undefined), so Undo restores the category and its tasks together, and two devices cannot disagree about it.
- **Moving a task to another list** keeps its category only when that list has one with the same name (case-insensitive);
  the move message names the ones lost. Duplicating a list copies its categories.
- **Data kinds changed, so `SCHEMA_EPOCH` is 5**: each device refetches once. Migration `014_categories.sql` only widens
  the `entities.type` check. No existing row is rewritten: a task with no `category_id` simply has none.
- **While grouped, tasks cannot be dragged** (a drop position among a section is not a place in the list); turn grouping
  off to reorder. Subtask levels (zoomed in) are always flat.
- Categories are reordered with up and down buttons in the manager (no drag, which would need its own touch handling).
- **1.21.0 added** (all client-side except the voice part, no schema change): filter chips above a list (visit-only state;
  every category with its open count, so an empty new one is visible; reordering is off while one is shown; adding while
  one is shown files into it), a trailing `#name` in the add box (`lib/categorytag.ts`: exact match after ignoring case,
  spaces and punctuation, ambiguous or unknown tags stay in the title), and spoken categories: when a sentence's
  destination matches no list or task, `store/say.go` tries it against the default list's (Inbox) categories with
  `voice.MatchName` (a list or task always wins; a near miss is used but flagged for review; no match goes to review).
- Not built: the voice "unsure items go to Inbox as To review" setting; tapping a category label on a task in a flat
  list (the label sits inside the row's button; the task's Category action covers it).

**The Inbox tidy-up (`internal/store/foldinbox.go`).** A one-off data migration the server runs at its first start
under 1.20, for everyone, so no device has to do anything. Per person it finds the lists they own and share with nobody,
named (case-insensitively) "Look at later" or "Needs review", creates their Inbox if missing, gives every Inbox the two
categories "To review" and "Look at later", copies each live task (with subtasks, and what is left to fire of the
person's reminders) into the Inbox with the matching category, deletes the originals, and puts the emptied list in the
Trash. Where shared links go (`user_settings.share_list`) follows to the Inbox, `ask` kept. It writes through `Push` as
the list's owner with server-clock stamps, so every rule applies and devices pull ordinary changes. The copies have ids
derived from the originals' (`foldID`), so a run that stopped halfway is finished by the next start without duplicates;
it is recorded in `schema_migrations` as `data-fold-into-inbox-1.20.0` only once everyone was finished. `SCHEMA_EPOCH` is
6 so every device refetches everything on its next start instead of trusting what it holds. A dev re-seed rebuilds the
database at production's schema, so restart the dev server (it migrates and folds again) and sign out and in on devices.
Voice's doubtful-add notes (`Store.CaptureSay`) go to the person's own Inbox under its "To review" category, both made
if missing, so the folded lists are not re-created; a "Needs review" list a person still has (one that was shared, so was
not folded) keeps being used, and a caller can still name a review list. A caller-facing setting for this is not planned.

## Attachments (1.34)

A file on a task is a small synced row (entity type `attachment`: `list_id`, `task_id`, `sha256`, `size`, `mime`, `has_thumb`,
`added_at` fixed when made; `name`, `rotation`, `deleted` changeable) plus bytes kept outside the database in `ATTACHMENTS_DIR`,
named by their SHA-256 (`ab/cd/<sha>` and `<sha>.thumb`), so the same file twice is stored once, and a copy or move of a task
copies only rows. The bytes go up first (`PUT /api/lists/{id}/blobs/{sha}`, hash checked on write, temp file then rename) and the
server accepts a row only if the file is there at the stated size; the author is the stamp on `sha256`, which is how a helper is
limited to their own. A daily sweep deletes files no row names after 24 hours (a grace for uploads whose row has not arrived and
for Undo). Files are served only after a role check, with the type sniffed from the bytes: PNG, JPEG, GIF, WebP and PDF inline,
everything else as a download, always `nosniff` and a locked-down CSP. The client keeps pending uploads and a 24-hour/200 MB LRU
cache in its own IndexedDB (`todone-<id>-files`), wiped at sign-out. The Android share sheet works through a `POST` share target:
the service worker stores the files in a cache and redirects to `/share?files=N`; without a worker the server handles the words only.
The public API and CLI use a raw-body upload so a script needs no multipart. No per-user quota yet (the Users page shows use).
