# ToDone — Testing

```
./test.sh                  # everything, against a throwaway Postgres in Docker
SIM_SEEDS=300 ./test.sh    # soak the multi-user simulation
```

Without a database (`PGHOST` etc. unset) the Postgres-backed tests **skip**
rather than fail. They refuse to run unless `PGDATABASE` contains `test`, and
each package works in its own schema, so `go test ./...` is safe in parallel.

## Layers

| Package | What it proves | Needs Postgres |
|---|---|---|
| `internal/hlc` | Clock stamps are monotonic, survive a clock going backwards, order correctly as strings, reject malformed or far-future stamps | no |
| `internal/fracindex` | Ordering keys always fit between two neighbours, stay sorted and unique under thousands of random inserts | no |
| `internal/merge` | Per-field last-writer-wins, conflict detection (both directions), idempotent retries, and **convergence**: 200 random seeds of three devices delivering changes in shuffled order with duplicates always end identical | no |
| `internal/store` | Authorization (private by default, viewer/editor/owner), the three-level rule, cross-list write attempts, per-list version numbers with 25 truly concurrent writers, incremental pulls that never skip a change, migrations | yes |
| `internal/api` | The HTTP layer: every route requires a session (clean 401 JSON, never a redirect), session expiry/sliding/logout, tokens stored hashed, cross-origin writes refused, body and batch limits, sharing rules, the conflict inbox, and the live-update stream (who is nudged, who is not, keepalives, cleanup, the per-user cap) | yes |
| `internal/api` (OIDC) | The Authelia login against a **fake provider that really signs RS256 tokens and enforces PKCE**: login CSRF, replayed/forged callbacks, wrong audience/issuer/nonce/expiry/signing key, missing username, open redirects, Secure cookies over HTTPS. Each protection was removed in turn to confirm a test fails. | yes |
| `internal/reminders` | The scheduler and sender: each due reminder is announced once to every device of its owner; late and edited reminders; closed tasks, deleted reminders/lists, removed members and ten-day-old reminders are skipped; dead devices are dropped; failures retry and then give up; Snooze and Done as the server performs them; the real sender produces a VAPID-signed, encrypted request and never follows a redirect; only genuine push services are accepted as endpoints (SSRF). Five planted bugs in the due-reminder query each fail a test. | yes |
| `internal/sim` | **The whole system with several users and devices at once** (below), against the store | yes |
| `internal/api` (sim) | The same simulation with every device talking to the **real HTTP API** as a signed-in user, sequential and concurrent | yes |

## The web client (`web/`)

```
./shots.sh /some/dir [light|dark]   # photograph the screens (phone size) with realistic data
./test-web.sh        # unit + conformance tests, and the engine against the real Go API and Postgres
./e2e.sh             # builds the app and drives it in headless Chrome against the real server
./web.sh npm run check   # type-check the Svelte components
```

Node and npm run in a throwaway container (`web.sh`), so nothing is installed on
the host.

| Test | What it proves |
|---|---|
| `tests/conformance.test.ts` | The TypeScript clock, ordering keys, field validation and merge produce **exactly** what Go does, replaying 6,000+ Go-generated vectors (`web/testdata/vectors.json`; a Go test fails if they drift). Planting a bug in each module fails the suite. |
| `tests/engine.test.ts` | The sync engine: offline work, restarts, retried pushes, sharing, concurrent edits, "use mine" conflict resolution, rejections and rebuilds, expired sessions, live nudges, and auto-sync after an edit. 12+ tests run against the real server. |
| `e2e/` (`./e2e.sh`) | The whole app in Chrome (reminders included: set one, see it due, Snooze and Done from the Reminders list, offline, and a real push message turned into a notification with Done/Snooze by the service worker): signed-out state, creating lists/tasks/subtasks, bulk check with undo, drag-to-reorder, and the core promise: **go offline, reload, keep working, reconnect and watch it sync**, plus an offline edit surviving a reload; and, in **two separate browsers**, sharing (the list appearing live on the other person's phone, their edit arriving without a reload, view-only locking their screen, removal) and a real edit conflict resolved with "Use mine". |

Design work starts from `./shots.sh`, which seeds a realistic account (shared list,
subtasks, overdue and finished items, a reminder) and writes PNGs of each screen
in light or dark, so changes are judged by looking, not by reading markup.

The e2e runs found real bugs the unit tests could not: nothing triggered a sync
after a local edit (it waited for the next timer), and sharing a list seconds
after creating it failed (the list had not reached the server yet; the People
panel now syncs first and no longer mislabels that error).

## The multi-user simulation (`internal/sim`)

Simulated people use simulated devices. Each device is a faithful model of what
the PWA must do: a local database that works offline, an outbox of unsent
changes, its own clock (skewed by up to ±10 minutes), optimistic local edits,
push-then-pull sync, and rebuilding a list after the server rejects something.

A run is driven by a **seed**: the same seed always produces the same sequence,
so any failure can be replayed exactly.

Each step a random device does something plausible: create a list, add a task
or subtask, retitle, tick, bulk-tick-then-undo, drag-reorder, set a due date or
reminder, delete, rename a list; or sync; or go offline/online; or an owner
shares, re-roles or unshares a list; or it **misbehaves** (edit as a read-only
member, write to a list it has no access to, name another list's task while
claiming its own, make a fourth level, send a stamp from the year 2027, set a
field that does not exist, rename a list it does not own). The network can lose
requests, and — worse — lose *responses* after the server already applied the
change, so clients must retry safely.

When the steps end, the network is restored and every device syncs until
nothing changes. Then these invariants are checked:

1. **Convergence.** Each device holds exactly what the server says its user may
   see: nothing missing, nothing extra, nothing stale, same values, same clock
   stamps.
2. **Privacy.** Checked live on every server response *and* at the end: no
   device ever receives a list or task it has no access to, and no one receives
   anyone else's reminders.
3. **Authorization.** Every forbidden change is rejected; the framework knows at
   push time who may do what, so an accepted forbidden write is a violation.
4. **No legitimate work rejected.** A change a user is allowed to make must
   never be refused (that silently discards their work).
5. **Structure.** At most three levels, parents exist in the same list, tasks
   live in their own list.
6. **No acknowledged create is lost** and none is duplicated.
7. **No silent loss of an edit.** Every acknowledged write that did not survive
   was either replaced by a later write from the same device, an equal value, or
   someone who had seen it — or it is recorded as a conflict so its author can be
   told.

Modes: clean network, flaky network, no sharing, and a **concurrent** mode where
every device runs on its own goroutine against the real database at the same
time (run it with `-race` to check the harness too).

### Replaying a failure

A failure prints the seed, every violation, and the last 80 operations:

```
SIM_SEED=17 ./test.sh -run TestReplay -v          # full operation log for seed 17
SIM_SEED=17 SIM_FAULTS=0 ./test.sh -run TestReplay -v
```

### Does the framework actually catch bugs?

`TestChecksCatchBrokenServers` plugs in deliberately broken servers and
requires the checks to fail: one that silently drops writes, one that leaks
other users' lists, one that never reports conflicts. A test framework that
cannot fail is worthless. `TestMissingBaseHintOnlyOverReportsConflicts` checks
the opposite: a degraded server must fail *safe*.

Not yet covered by a planted-bug test: the authorization and structure
invariants (they are exercised by the adversarial devices, but no broken server
yet disables enforcement).

### Over HTTP

Devices talk to the server through the `Server` interface (`Push`/`Pull`).
`*store.Store` implements it, and so does `sim.HTTPServer`, which uses the real
API with a session cookie (`internal/api/sim_http_test.go`). The same
invariants hold with sessions, JSON, routing and limits in the path. Pointing
`HTTPServer` at the deployed URL would exercise the live stack.

## What the simulation has found so far

Every one of these was a real defect, found by an invariant, not by reading
code:

- **Edits to a task created in the same offline session were rejected.** A
  device that creates a task and edits it before syncing sends both in one
  push; the server resolved each change's list before applying the batch, so
  the edit could not find the task.
- **Two devices filling the same empty field silently overwrote each other.**
  An empty "what had you seen" hint was treated as "unknown" instead of "saw
  nothing".
- **A conflict was only recorded when the late write lost**, not when a write
  replaced a value its author had never seen. Clients now send the stamp they
  were looking at (`base`) with every edit.
- **A retried push recorded the same conflict twice** (unique index added).
- **A client that dropped its cursor after a rejected push never learned it had
  been unshared.** Clients must reset a held list's cursor to `0`, never omit it.
- Several harness bugs (the framework's own expectations), each of which the
  self-checks or a replay exposed.
