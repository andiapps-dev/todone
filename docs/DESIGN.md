# ToDone — Design decisions

Resolves the ambiguities in [REQUIREMENTS.md](REQUIREMENTS.md). Agreed with
David 2026-11-19.

## Decisions

| Topic | Decision |
|---|---|
| Storage | **Postgres** (shared instance `postgres-host`, 192.168.1.50; own database `todone`). Needs a UDM Pro IDS allow rule `192.168.50.10/24 → 192.168.1.50`. The spike's SQLite-on-NFS (WAL mode, unsupported by SQLite) is retired. |
| Sync | Own state-based sync, **not** a CRDT library or replication product. Per-field last-writer-wins registers, hybrid logical clocks, tombstones. See below. |
| Parent completion | A parent has its **own** completed flag. Subtask progress (2/3) is shown separately. Neither forces the other. When the last subtask is checked the UI may *offer* to complete the parent. |
| Sorting | Alphabetical / due-date / completion are per-list **view modes**. The manual order is always kept underneath, so sorting never destroys it. |
| Reminders | Belong to the **user who set them** (one row per task+user), not to the whole list. |
| Sharing roles | `owner` (stored on the list, separate from membership), `editor`, `viewer` (read-only). |
| Moving tasks | Not in v1. A task's list and a subtask's parent are fixed at creation. |
| Auth | Authelia **OIDC**, then the app issues its own long-lived session (forward-auth breaks PWA fetches when a session expires). Account management (password etc.) stays in Authelia. |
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

### Three-level rule

Enforced on the server at create time: a subtask's parent must exist in the
same list and must itself be a top-level task. A task's `list_id` and
`parent_id` are immutable.

### Ordering

`position` is a base-62 **fractional index**. Inserting between two items
generates a key strictly between theirs without touching any other row, so two
people reordering offline do not clash. Equal keys (two devices inserting into
the same gap) are ordered by id, which is deterministic on every device.

## Interface

Principle: the main screens are quiet, and everything else is one tap away.

- **A task is one line**: checkbox, title, and small chips only when something is
  set (subtask progress, due date, reminder). Tapping it opens a **detail sheet**
  with notes, due date, reminder, subtasks (with Check all / Uncheck all and undo)
  and Delete. The sheet is part of the address (`#/l/<list>/t/<task>`), so the
  Back button closes it.
- **Adding is at the bottom**, where a thumb reaches, and stays focused for rapid entry.
- **List options** (people, sort, rename, delete) live in a ⋯ menu. Sort is a view
  (My order, A to Z, Due date); finished tasks always sink into a collapsible
  **Completed** group, which is the "sort by completion status".
- **Completed lists**: a list whose tasks are all done (and which has at least
  one) moves into a **Completed** group at the bottom of the Lists screen,
  collapsed by default; un-ticking a task brings it back.
- **Sync status** is a small dot that only becomes words when there is something
  to say (offline, syncing, N waiting, a problem), and appears on every screen.
- Light and dark themes, 44-pixel touch targets, 16-pixel inputs (no iOS zoom).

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
   the simulation also runs over HTTP. Not deployed: needs the database,
   a secrets manager items and the Authelia client ([DEPLOY.md](DEPLOY.md)).
5. Local-first PWA (Svelte + Vite + TypeScript). **Slices 1-2 done**: engine, offline shell, lists, tasks, subtasks, sorting, drag order, bulk check with undo, statistics. **Sharing UI and the conflict review are done too** (People panel, plain-words Review screen). **Reminders are done** (slice 5): per-person reminders, web push with Done/Snooze buttons, the in-app Reminders list as the offline fallback, and a Notifications screen with per-platform instructions. Remaining: recurring reminders and a people picker for sharing (both beyond the must-have list). The
   simulated `Client` (`internal/sim/client.go`) is the reference for what it
   must do (base stamps, cursor rules, rebuilding after a rejection).
6. Reminders, in-app view, sharing UI, statistics, polish.
