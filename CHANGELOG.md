# Changelog

What changed between versions of ToDone, grouped by what it means for people using it rather than by commit.
The server, the web app, the phone app and the watch app share one version number (`internal/version`); a
test fails if they disagree. Dates are when the work was done. Nothing has been tagged in git yet: the
versions below group the history (`git log`) into releases after the fact.

## Unreleased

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
