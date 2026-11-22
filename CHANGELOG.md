# Changelog

What changed between versions of ToDone, grouped by what it means for people using it rather than by commit.
The server, the web app, the phone app and the watch app share one version number (`internal/version`); a
test fails if they disagree. Dates are when the work was done. Nothing has been tagged in git yet: the
versions below group the history (`git log`) into releases after the fact.

## [1.2.0] — 2026-11-21 — a Stats screen, shared-list notifications, a morning summary, and subtasks that follow their parent

- **A Stats screen** (account menu → *Stats & storage*). It counts your lists (yours, shared by you, shared with you,
  archived) and tasks (to do, done, subtasks, overdue, due today, important, repeating, given to someone, saved links,
  notes, reminders), shows what was added and finished in the last week and month, the longest-waiting task and the
  list with most left to do, and how much room ToDone takes in this browser: the browser's own figure and allowance,
  the size of your lists and tasks, changes waiting to sync, whether the browser promised not to clear the data, and
  the size of each list. It is worked out from this device's copy, so it works offline.
- **A list's look is the owner's.** The color, icon and how finished tasks show (everything on *List appearance*) are
  now set by the owner of a list and are the same for everyone on it. Other people see them read-only, with "Set by
  Olga". Pinning and archiving a list are still your own. A look an owner already chose is kept: it is copied onto the
  list automatically the next time they open the app. A color or icon someone else had picked for a list you own is no
  longer used.
- **Shared lists tell you things.** When someone gives you a task, you get a notification ("Kim gave you a task",
  or "Kim gave you 5 tasks" when several arrive together) and, while the app is open, a short message. When someone
  shares a list with you, you get a notification ("Sam shared a list
  with you": the list name, and whether you can edit it), unless notifications are off or it is your quiet hours.
  While the app is open, a short message says when someone else finishes a task on a shared list ("Kim finished
  “Dishes” in Chores", or one line for many); it never shows for your own changes, and you can switch it off on the
  Notifications screen.
- **Parents and subtasks stay in step.** Ticking a task ticks everything under it, and unticking it unticks everything
  under it. Tick the last open subtask and the task it belongs to is ticked too (and so on up the levels). Unticking a
  subtask, or adding a new one, reopens a ticked parent. The toast says what else changed (“4 subtasks also done”,
  “Party” also done) with one Undo for all of it. A repeating task moves to its next date instead. Lists are not
  marked complete.
- **Morning summary.** At 7am in your own time zone (you can change the time, or switch it off, on the Notifications
  screen) ToDone sends one notification listing what is due today, with how many are overdue; tapping it opens
  Today. If nothing is due there is no notification. It leaves out tasks given to someone else, waits out quiet hours,
  and is skipped rather than sent late if the server was down at the time.
- **Fixed: the sign-in page was off-centre** on a wide window, as if the lists sidebar were there. It is centred again.

## [1.1.0] — 2026-11-21 — plain-words add, repeating tasks, assigning, quick actions, and a wide-screen layout

- **Today, Upcoming and quicker scheduling** (from a UX review against Todoist): Today now shows **Overdue** tasks above
  what is due today, with a **Reschedule** menu that moves them all (Undo restores each date); a new **Upcoming** view
  shows the next 7 days day by day; the home page counts overdue with today, in red. Due dates are one tap from a task
  (Today / Tomorrow / This weekend / Next week chips, no section to open). The drag handles are hidden until you choose
  **Reorder tasks** (titles get a third more room on a phone). A long list name wraps instead of being cut to
  "Birthday Pa…". Desktop keyboard shortcuts: `q` add, `/` search, `g` then `t`/`u`/`i`/`h` to jump, `?` for the list.
- **Quick actions on a task.** Press and hold a task (right-click, or the ⋯ that appears on hover, on a computer) to
  schedule it, star it, tick it, **duplicate** it (with everything under it), **put it under another task** or back at
  the top level, move it to another list, or delete it, without opening it. The task details have a **More…** button
  for the same. Moving under another task never allows more than four levels, and only offers places that fit.
- **Pick several tasks.** *Select several* in the quick actions turns on selection: tap tasks to pick them, then tick,
  schedule, star, move to another list or delete them all at once, with one Undo. Escape or ✕ cancels.
- **Repeating tasks.** A task can repeat every N days, weeks (on chosen weekdays), months or years. Ticking it moves it to
  its next date instead of finishing it, unticks its subtasks and offers Undo ("Done. Next: Tue"); a ↻ marks it on its
  row. The next date is the first one after both the old date and today, so a week you missed does not leave it overdue
  forever. Month ends and leap years are handled the same on the phone and the server.
- **Add in plain words.** Type "Call mom tomorrow at 9am" or "Bins every Tuesday" into a list's add bar and a preview
  shows the date, time and repeat that were understood, and anything that was a guess ("No AM or PM was given…"); the
  ✕ keeps your words as typed. Dictation uses the very same parser, and now understands repeats too ("every Tuesday",
  "daily", "every other week", "monthly on the 15th").
- **Assign a task** on a shared list to the owner or an editor, from its details; the row shows "👤 Kim", and **Only my
  tasks** in the list menu narrows to what is yours. The server refuses anyone who cannot work on that list.
- **Add a link to a task** by hand (a box in its details), for a task that was not shared in.
- **Wide screens**: from 960px a sidebar lists Today, Upcoming, Important and every list (drag its edge to resize it; it
  remembers the width), and a task's details open as a column beside the list instead of covering it. Phones are
  unchanged. The guides on nested tasks are slim rounded bars instead of borders that stop dead.
- **Search starts empty** instead of listing every task. Inside a list it searches that list; from the home page it
  searches everything.
- **Fixed: moving a task to another list lost its link.** The copy carried only the title, notes, done and due date; the
  link, star, repeat settings and assignee are kept now, and a test compares every field so a new one cannot be missed.
- **Fixed: long menus ran off the screen** on short windows and phones and could not be scrolled. They now scroll.

## [1.0.0] — 2026-11-21 — four levels of tasks, importing a checklist, and a lot more testing

- **Tasks can nest four levels deep** (a task, its subtask, and two more levels), where it was one level of subtasks.
  Your Birthday Party plan fits exactly. Nothing about existing data changes: every task already sits at level 1 or 2.
  - In a list, a task with things under it has an arrow and a count of how much is done **across every level**
    ("☑ 3/9"). Branches open one level at a time and stay open on that device. Plain lists look exactly as before.
  - A task's details show a **trail** ("Part of Party › Day of the party › At home"), each step a way back up, and its
    subtasks each show how much is under them. At the deepest level the details say so instead of offering more.
  - Check all / Uncheck all, deleting (with Undo) and moving to another list now take everything beneath a task.
    Deleting says how many go with it.
  - Search, Today and Reminders show the whole path, cut to one line. Overdue counts include every level.
  - Deleting a task now properly hides everything beneath it: a reminder on a hidden subtask used to keep firing;
    the export used to list hidden subtasks. Both fixed.
  - The server logs a read-only **structure audit** when it starts (how tasks nest, and anything odd).
- **Import a checklist** (list menu): paste Markdown or plain indented text, or choose a .md/.txt file, see a preview
  of exactly what will be added, and import into **that list**. Indentation sets the level, `[x]` marks done, bullets
  and `#` headings are understood, a lone title line is left out, and anything deeper than four levels is folded
  beside its parent ("Parent › Child") rather than lost. One Undo takes the whole import back.
- **Choose where shared things go.** Under *Save links & connect apps*, pick **Save straight to a list** (and which list)
  or **Ask me which list each time**. With a default list, sharing from your phone saves the link there, shows
  "Saved to …" for a moment and closes to return you to the app you were in; the Chrome extension saves and closes the
  same way. The share screen's picker has "Always save to the list I pick" to set it on the spot. It works with no
  connection, and if the default list is archived or you lose access, it just asks. Extension 1.1.0 (update it as usual).
- **Shared links say more.** When an app shares only a link (Reddit's does), ToDone now reads what the address
  itself says: a Reddit post becomes "My cat found a box (r/aww)" with a note naming the subreddit, Reddit's short
  share links become "Reddit post in r/AskReddit", and an article whose address ends in its title ("how-to-cook-rice")
  gets that as its title. Share tracking (utm_*, share_id, fbclid…) is removed, so the same page shared twice is
  recognised as already saved. Nothing is fetched: the server still never opens a link on anyone's behalf.
- **Fixed: Undo after deleting or archiving a list did nothing.** The Undo button remembered the list through a
  value that stops naming it once you are back on the home page, so the list stayed deleted. It also hid the reason
  by clearing the message in the same tap. Found by the new screen tests.
- **Test coverage** is now measured (`./coverage.sh`) and held up by a floor in `coverage.min`: server 94%, web
  client 94% of statements (from 85% and 42%). New tests cover every screen, failure handling (database down,
  identity provider misbehaving, every wrong request), the reminder loop, and the date and voice parsers. See
  `docs/TESTING.md`.

## [0.8.0] — 2026-11-20 — taking back mistakes, never missing a stuck item, and consistent words

- **Undo for voice**: a spoken add shows **Undo** and **Open** (web), and **Undo** (phone app), which take back
  everything that sentence added, including its review task (`POST /api/capture/say/{id}/undo`).
- The main page shows how many things are **waiting to be reviewed** (the "Review: …" tasks the voice feature files
  when it is not sure), so they are not forgotten.
- **Phone app warns when something is stuck**: at once if the connection code stops working, or after two hours if
  what you said still has not reached ToDone, with a notification that opens the app. Items remember when they were
  kept; the check runs hourly even with no connection.
- **Export my data** in the account menu: a JSON file of every list you can see, its tasks and your reminders
  (`GET /api/export`).
- **Wording reviewed** (see `docs/WORDING.md`): American spelling (Color), "done" and "Uncheck all" instead of
  finished/ticked/untick, the list menu item and its window are both **List appearance**, the Chrome page is
  **Save links & connect apps**, conflicts are **Replaced edits** (so "review" only means the voice feature),
  **Automatic** instead of "Match my phone", **Install ToDone** everywhere.
- Fixed a timing flake in a browser test.

## [0.7.0] — 2026-11-20 — the apps agree on a version, and the phone app gets a face

- A version number is now visible everywhere: the web app's account menu (it also shows the server's version when
  they differ, which is what a stale cached app looks like), the phone app's home and Admin screens, the watch
  app, the server's startup log, and `GET /api/version`.
- **Phone app redesign**: cards, light and dark, an **Admin** screen (connection settings with address checking and
  a *Test connection* button, the waiting list with *Send now* and *Discard*, recent activity, watch notes) and an
  **Open ToDone** button that opens the web app.
- Web: the microphone button starts listening as soon as it opens (no second tap). Safari fix (not yet confirmed
  on a real iPhone): one recognizer is reused instead of a new one each time, closing the panel stops it cleanly, and a
  microphone that starts but never answers is given up on after 8 seconds with a clear message instead of
  showing "listening" forever.
  On Safari and iPhone browsers, whose recognizer reports audio and then goes silent after its first use in a page,
  the second tap reloads the page and reopens the panel listening for the same list.
- Watch: a single press of the Action button opens the watch app; the lock-screen listener on the phone is more
  patient and listens a second time if it heard nothing.
- A `README.md` and this changelog.

## [0.6.0] — 2026-11-20 — the watch talks only to the phone

- The watch has no network, no server address and no connection code. It hands what you say to the phone over
  Bluetooth (the Wear Data Layer), and the phone app adds it to ToDone, even with the app closed, retrying if
  there is no connection and answering the watch.
- A sentence has an id made on the watch, so a resend by either hop adds it only once.

## [0.5.0] — 2026-11-20 — add by voice in the web app

- A microphone button in the web app and an **Add by voice** shortcut on the installed app's icon that starts
  listening by itself. Same pipeline as the phone and watch.
- Fixed "The microphone is blocked": the server's `Permissions-Policy` said `microphone=()`, which blocks it
  whatever the person allows. It is now allowed for the app's own address only. Refusals are explained from the
  microphone's real permission state.

## [0.4.0] — 2026-11-20 — dates and reminders by voice

- "Add call mom on friday at 9 AM", "…tonight at 6 PM", "…tomorrow", "…in 2 hours", "…on March 3rd". The time
  zone of the device is sent, so 9 AM means 9 AM where you are. Anything uncertain (no AM/PM, "next Friday", a
  time already passed) is filed for review rather than guessed.

## [0.3.0] — 2026-11-20 — speak a sentence, the server places it

- **Natural-language routing**: "Add milk, eggs and bread to groceries" goes to Groceries; "…to shoprite
  groceries" goes under the Shoprite task as subtasks. The server decides (`POST /api/capture/say`); the apps
  only send the sentence.
- **It never guesses.** A destination that matches nothing or several things, a close-but-not-exact name or an
  unsure split puts the items in a *Needs review* list with a note and a reminder five minutes later.
- Items said without commas ("paper towel toilet paper") are split using the names already in use; speech
  recognizers are asked for punctuation. Loose name matching was removed after it proved too clever.
- Phone app: adds several items at once and keeps them while offline, sending them later.

## [0.2.0] — 2026-11-20 — saving links, and the Android voice app

- **Save links** ("Review/Watch later"): a Chrome extension (installed from the server, not a web store) and the
  Android share sheet add a page as a task with a link. Connection codes (`tdn_…`, hashed at rest, scoped to
  capture only, at most 10 each) are made in the web app.
- A first Android voice app for phone and watch (an experiment with Google's assistant integration was
  abandoned and removed).
- Capture accepts a client-chosen id so retries are safe; older apps no longer lose tasks that carry new fields.
- Security review: stale admin power, unauthenticated memory use, a too-wide push allow-list, reminder-id
  squatting, conflict visibility after losing access, NUL bytes, live streams outliving a session, reflected
  text, missing headers (see `docs/SECURITY.md`).
- Today and Important views, restoring your place when reopening, a quieter sync indicator, a trash icon for
  deleting (and Undo that works), and a new app icon (a checkbox with the tick breaking out).

## [0.1.0] — 2026-11-19 — the app

- **Offline-first family lists**: lists, tasks, subtasks, sharing with editor or viewer roles, a people picker,
  per-field last-writer-wins merging with a conflict inbox so nothing is lost silently, live updates, and a
  simulation test that checks several people editing at once.
- Postgres-backed sync, with the TypeScript sync engine held to the Go code by shared test vectors.
- Sign-in through Authelia (OIDC with PKCE) restricted to the ToDone LDAP groups, with admins and revoking.
- **Reminders** as web push with working Done and Snooze actions; repeats (weekdays, days of the month), quiet
  hours, time zones (follow me or stay on one), acknowledge.
- Pin, archive, colour and icon for lists; finished-task views; search; who changed and completed what; add
  several tasks at once; move a task to another list; light, dark or match-my-phone; an install prompt for
  Android and iPhone; a quieter, clearer interface.
