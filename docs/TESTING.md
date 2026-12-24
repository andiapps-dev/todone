# ToDone — Testing

```
./test.sh                  # everything, against a throwaway Postgres in Docker
SIM_SEEDS=300 ./test.sh    # soak the multi-user simulation
```

Without a database (`PGHOST` etc. unset) the Postgres-backed tests **skip**
rather than fail. They refuse to run unless `PGDATABASE` contains `test`, and
each package works in its own schema, so `go test ./...` is safe in parallel.

## Coverage, and knowing that every path is covered

```
./coverage.sh         # both, print the report, fail if either is below its floor
./coverage.sh go      # server only
./coverage.sh web     # web client only
```

It prints statement coverage per package, writes click-through reports
(`coverage/go.html`, `web/coverage/index.html`) and a list of every uncovered line
(`coverage/go-uncovered.txt`), and compares the totals with `coverage.min`. That
file is a **ratchet**: when coverage rises, raise the numbers in the same commit,
so it can never quietly fall back.

At the time of writing (2026-12-21): server 96.1%, web client 96.5% of statements (web branches: components 86%,
library 93%, the rest 85%). Both sit just above the 96% floor, so a change that adds code needs its tests in the same
commit. The numbers come from `./coverage.sh`; do not copy them from here.

**Coverage is necessary, not sufficient.** A line can run without anything checking
its result, and a line can run while its other branch never does. So the numbers
are only one of four layers:

1. **Branches, not only lines.** The web report shows branch coverage per file;
   look there for the `if` whose other side never ran.
2. **Planted bugs.** Break the code on purpose and confirm a test fails. Done by
   hand throughout (drag ordering, the 401 classification, the Important star,
   every OIDC protection, the due-reminder query, and more). A test that cannot
   fail is worthless. If a new test passes the first time, break the code it covers.
3. **Fault injection.** Most uncovered code is "the query failed". Three tests
   exercise it for real: every API route with the tables made unreachable (clean
   `internal error`, nothing leaked), every store method with the connection
   closed, and sign-in with each way the identity provider can misbehave.
4. **The simulation and the browser suite**, which check whole behaviours across
   many users and devices rather than lines (below).

**What is deliberately not counted or not reachable**

- `cmd/*`, `main.go`, `internal/sim` and `internal/vectors` are dev tools and
  test harness; they are left out (the script says so).
- The browser suite (`./e2e.sh`) drives the real app but is not instrumented, so
  it adds confidence without adding to the percentages.
- `web/src/main.ts` (the bootstrap and service-worker registration) is 0%: it is
  only exercised by the browser suite.
- A few Go branches are defensive and cannot be reached through the public API
  (for example a list/task id mismatch that route resolution already prevents).
  They remain in the uncovered list on purpose rather than being tested by
  reaching into internals.
- Many remaining uncovered Go statements are the *second* failure inside a
  multi-step transaction. Covering each needs fault injection at a specific
  statement; the cost is higher than the risk, since each is `return err`.

**Mutation testing** answers "would a test notice if this line were wrong?", which no coverage percentage can:

```
./mutate.sh internal/merge/merge.go     # one file, a few minutes
```

It makes small deliberate breakages of one file (`go-mutesting`) and lists the ones every test of that package
let through. It is never run on the checkout: the script copies the module to a throwaway directory, mutates the
copy, and afterwards fails loudly if the real tree differs by a single byte, so mutated code cannot be
committed. (Run in place, the tool leaves a mutated line behind whenever it is interrupted.) It only runs the tests of
the file's own package, so a mutant that only the web conformance vectors or a database test would catch shows as a
survivor; read the survivors before adding tests. Results so far: `internal/merge/merge.go` 97% (63 of 65, after
adding tests for the first run's 14 survivors), `internal/recur/duedate.go` 81% (117 of 145, up from 75% after a slow-definition cross-check of every step from 1 to 7).
The 28 survivors left were read one by one and are equivalent: the safety limits on the search loops (12x100 months,
200 years, a few days of slack in the weekly search window), `every < 2` for `every < 1` (a step of 1 stays 1), time-of-day
tweaks on a date-only value, and a second `sort.Ints` that `monthDays` has already done. A mutation score is not a target
to push to 100%; it is a list to read

### Sign-in code, every week (`mutate-auth.sh`)

`internal/auth` is where a missed bug is a security hole, and its behaviour is mostly proved by HTTP-level tests in
`internal/api` that need Postgres, which plain `mutate.sh` cannot run. `./mutate-auth.sh internal/auth/throttle.go`
starts a throwaway database and, for each mutant, runs the `internal/auth` tests plus the local-account, OIDC, session and
security tests of `internal/api` (`mutate-exec-auth.sh`). A mutant takes about 15 seconds, so `internal/auth/throttle.go`
(54 mutants) takes a quarter of an hour and the whole package a few hours. The *Mutation testing of sign-in* workflow runs
every file on its own runner each Sunday and lists the survivors in the job summary (`mutation-report.sh`). It fails while
a survivor is neither killed by a new test nor read and listed in `mutation-accepted.txt` (the mutant's checksum, then why
it is harmless). The first run, on `throttle.go`, found 9 survivors: nothing tested that the table of failed tries holds
exactly 10,000 names, that a name already in it never pushes another out, or that a swept-out entry makes room before a
live one is evicted.

## Screen tests (`web/tests/ui/`)

The Svelte screens are tested without a browser: `tests/ui/harness.ts` boots the
**real** `App`, sync engine and app state in jsdom against a small in-memory
server (and `fake-indexeddb`), so a test navigates by address, clicks and types
like a person, and reads the page. Tests start with `// @vitest-environment jsdom`
(the rest of the suite runs in plain Node). Handlers like
`ui.server.on('/api/tokens', ...)` script what the server says; `ui.server.calls`
records what the app asked for.

Writing these found a real bug (Undo after deleting or archiving a list did
nothing, because the Undo closure read a prop that no longer named the list).

Attachments are covered at every layer: the blob store and sweep (`internal/attach`), the rules and roles in `internal/store`,
the HTTP, v1 API and CLI tests in `internal/api`, unit and real-server tests in `web/tests/attachments.test.ts` (users ana, ben
and cai), screen tests in `tests/ui/attachments.test.ts` and `sharefiles.test.ts`, the service-worker share logic in
`tests/swshare.test.ts`, and a real-Chrome scenario in `e2e/attachments.go`. What none of them cover: the Android share sheet
itself, the phone camera, iPhone HEIC conversion, and a real touch pinch; those are on the manual checklist in the CHANGELOG notes.

## Version skew (`skew.sh`)

Phones keep the web app they last loaded, so for a while after a release the server answers the *previous* client.
`./skew.sh v1.32.3` extracts that release's `web/`, then runs its server-backed tests (the ones that drive its real sync
engine) against this tree's server and a fresh database. CI runs it against the latest earlier release tag on every push.
A failure means the change would break clients already out there: keep the server compatible, or release the break in two
steps. It does not cover the Android and Wear apps, which are not exercised against a newer server.

## Upgrade and restore (`upgrade.sh`)

Migrations are tested one at a time, but what people actually do is take an install that has lived on an older release,
back it up, and start a newer server on it. `./upgrade.sh v1.30.0` does that: the old release's own server and its
server-backed tests fill a database, `pg_dump` and `psql` copy it the way SELF-HOSTING.md says, and this tree's server
starts on the copy and applies the newer migrations. Then everything each person's sync pull returned before must be
there, unchanged, when asked with their *old* sign-in session (so sessions survive too), and every migration must be
recorded. CI runs it from the previous release and from ten releases back. A planted migration that deleted tasks fails
it. It cannot show data shapes the old tests never create, or how long a large production database takes to migrate.

## Fuzzing (`fuzz.sh`)

`internal/when`, `internal/recur` and `internal/voice` take whatever people type or dictate. Go fuzz targets
(`fuzz_test.go` in each) feed them arbitrary text and check what must always hold: no panic, dates are real dates, a
repeat has a sensible count, a next due date is after the last one. CI runs each for 10 seconds; run `./fuzz.sh 120` for
longer. A failure is saved under `testdata/fuzz/` and runs as an ordinary test from then on. The first run found that a
task due 9999-12-31 repeating daily was given the due date "10000-01-01".

## Scripts, workflows and the release path

`./lint.sh` runs shellcheck over every script and actionlint over the workflows (it also checks the shell inside their
`run:` blocks); CI fails on anything. The release steps that ordinary CI never executes (the Android build with the real
signing key, extracting a version's notes from CHANGELOG.md) are in the *Release rehearsal* workflow: run it by hand
from the Actions tab before a release. It also runs monthly. It pushes, attests and releases nothing. What it cannot
rehearse: the image push, attestations and the GitHub release itself, which need a real tag.

## Settings (`main_test.go`)

How the environment becomes a configuration (`AUTH_MODE`, `ACCESS_GROUP`, `ADMIN_GROUP`, `OIDC_*`, `ALLOW_SIGNUP`,
`TRUST_PROXY`) is a function of its settings (`authConfig`, `groupSettings`), so it is tested without starting a server:
the group defaults, a blank value meaning "not set", oidc refusing to start without its provider, only the word `true`
turning sign-up and proxy trust on, and an unknown mode being refused. Changing a default or swapping the two groups fails
a test. The rest of `main()` (opening the database, wiring the server) is covered by the end-to-end runs, not by unit tests.

## Random order (`shuffle.sh`)

A test that passes only because another ran first is a flake waiting to happen. `./shuffle.sh` runs the Go tests with
`go test -shuffle` and the web tests in random order (test by test for files that need no server; file order only for the
ones that drive the real server, which tell one story per file). It prints its seed, and `./shuffle.sh <seed>` replays it.
CI runs it with a new seed every time. The first try found a voice test that replaced `window.location` and never put it
back, so whichever test ran after it saw a broken page; it now restores it.

## What runs these, and when

A check nobody runs protects nobody, so each one has a trigger, and a test (`wiring_test.go`) fails if a check script is
no longer called by a workflow, or if a new script is called by nothing.

| Check | Runs |
|---|---|
| Go tests, coverage floors, web tests, type check | every push and pull request to `main` (CI), and in `check.sh` before a release is built |
| Browser suite in four engines | every push to `main` (CI) and `check.sh`/`safari.sh` locally |
| Lint, fuzz (short), previous-release client, upgrade, random order | every push and pull request (CI); lint and a 5 s fuzz are also in `check.sh` |
| Publishing a release | the tag's workflow reuses `ci.yml`, so **every CI job is a condition of publishing**; nothing is pushed or attested if one fails |
| Sign-in mutation testing | weekly (Sunday), and by hand |
| Release rehearsal (Android build, notes) | monthly, and by hand before a release |

`./check.sh --ci-like` also runs what only CI used to: the last release's web app against this server, an upgrade from
it, one random-order run (`TAGS_REPO` names a repository that has the release tags) and `compose.sh`, CI's "the compose setup starts" step on a clean copy of the committed tree (the commands are read from `ci.yml`; only amd64, CI also builds arm64). `./audit.sh` (in `check.sh`) runs the
same vulnerability checks as the Security workflow, because those depend on today's advisory list: the same commit can
pass one day and fail the next.

**A pass here must be a pass on GitHub.** `release.sh dev` runs `check.sh --ci-like` and `safari.sh`, and writes `coverage/.release-dev-ok` (the committed tree's hash) only when all of it passed; `github-push.sh` refuses to publish a tree that has no such stamp (`SKIP_RELEASE_CHECK=1` overrides). `coverage.sh` compares totals to two decimals, and `check.sh` asks for `COVERAGE_HEADROOM=0.1` points above the floor in `coverage.min`, because the same tests land a few hundredths lower on GitHub; an earlier version rounded to one decimal, so 95.97% passed here as "96.0" and failed there as 95.9 (the 1.35.0 images were not built because of it).

Gaps to know about: CI cannot stop a push to `main` that fails (the rulesets forbid force-pushes and deleting `main` and moving release tags, but do not require the checks, so a red
run is only visible, though it does stop the release); a scheduled workflow stops if the repository is inactive for 60 days
and its failure is only an email to the maintainer; and the version-skew and upgrade checks need release tags, so plain `check.sh` leaves
them to CI (`--ci-like` runs them).

**Retries are reported.** The browser suite retries a failing test twice on GitHub's slow runners. `flaky-report.sh`
lists any test that failed and then passed (a warning annotation, a job summary, and a list at the end of `safari.sh`'s
output, saved to `coverage/flaky.txt`), so a retry never turns a real problem green without anyone knowing.

## Layers

| Package | What it proves | Needs Postgres |
|---|---|---|
| `internal/hlc` | Clock stamps are monotonic, survive a clock going backwards, order correctly as strings, reject malformed or far-future stamps | no |
| `internal/fracindex` | Ordering keys always fit between two neighbours, stay sorted and unique under thousands of random inserts | no |
| `internal/merge` | Per-field last-writer-wins, conflict detection (both directions), idempotent retries, and **convergence**: 200 random seeds of three devices delivering changes in shuffled order with duplicates always end identical | no |
| `internal/store` | Authorization (private by default, viewer/helper/editor/owner; `helper_test.go` runs every capability as each role and refuses the rest field by field), the four-level nesting limit and the structure audit, cross-list write attempts, per-list version numbers with 25 truly concurrent writers, incremental pulls that never skip a change, migrations | yes |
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

While working, run the file you are changing (`./test-web.sh tests/ui/voice.test.ts`) or one browser scenario
(`E2E_ONLY=voice ./e2e.sh`). Before a release run `./check.sh`: `coverage.sh` already runs every server
and web test, and `e2e.sh` every scenario, so nothing needs running twice. Keep it so: a new browser scenario goes in
the full run (a Go test checks), and large data files are read by tests, not imported (so does a web test).

Node and npm run in a throwaway container (`web.sh`), so nothing is installed on
the host.

| Test | What it proves |
|---|---|
| `tests/conformance.test.ts` | The TypeScript clock, ordering keys, field validation and merge produce **exactly** what Go does, replaying 14,000+ Go-generated vectors (including 5,500 next-due-date cases for repeating tasks and 14,000 sentences for the plain-words parser) (`web/testdata/vectors.json`; a Go test fails if they drift). Planting a bug in each module fails the suite. |
| `tests/engine.test.ts` | The sync engine: offline work, restarts, retried pushes, sharing, concurrent edits, "use mine" conflict resolution, rejections and rebuilds, expired sessions, live nudges, and auto-sync after an edit. 12+ tests run against the real server. |
| `tests/ui/*.test.ts` | Every screen driven like a person (see above): lists and tasks, nested tasks (zooming into a task and back out, the trail, counts across levels, the add bar adding under the level, details keeping the level, links landing on a task's level, the depth limit, importing a checklist), the progress ring, keyboard navigation (keys on a task, focus moving and returning, Esc, reordering), finished tasks staying in place with hide / move to the bottom / uncheck all / clear done at each level, the task sheet, the list menu, search, Today, Important, Reminders, notifications, connection codes, sharing, the account menu, replaced edits, add-by-voice with a hand-driven speech recognizer, start-up states, the install banner, saving a shared link, hearing when someone else finishes a task or gives you one (`tests/ui/othersdone.test.ts` feeds the app incoming changes; the Go side is `internal/api/assignnotice_test.go`, and both were broken on purpose to prove the quiet cases can fail), parents and subtasks staying in step (`tests/cascade.test.ts` checks the rules and Undo on thousands of random task trees, with and without repeating tasks, and was broken on purpose to prove it fails), quick actions and picking several tasks (with `tests/longpress.test.ts` for the hold gesture and `tests/relocate.test.ts` for move/duplicate), repeating tasks, plain-words add, assigning, the wide-screen sidebar and docked details, and long menus. |
| `internal/store/remindfor_test.go`, `web/tests/remindfor.test.ts`, `web/tests/ui/remindfor.test.ts`, `e2e/remindfor.go` | Reminders made for the person a task is given to: who may make one (not a viewer, not for a viewer or a stranger; naming oneself means "whoever has this task"), who is sent it and who can answer it, who is notified (the person it is for while they have the task, the setter otherwise), settings and membership of the person told, the reminder following the task to its next person, brought up to date after being removed in between, moving with a task or falling back where its person cannot work, ticking a repeating task, the popup's choice, the details' labels, the Reminders screen, and two real browsers. Delivery, visibility, write rules and the follow rule were each broken on purpose to prove their tests fail. | yes |
| `e2e/` (`./e2e.sh`) | The whole app in Chrome (reminders included: set one, see it due, Snooze and Done from the Reminders list, offline, and a real push message turned into a notification with Done/Snooze by the service worker): signed-out state, creating lists/tasks/subtasks, bulk check with undo, drag-to-reorder, and the core promise: **go offline, reload, keep working, reconnect and watch it sync**, plus an offline edit surviving a reload; and, in **two separate browsers**, sharing (the list appearing live on the other person's phone, their edit arriving without a reload, view-only locking their screen, removal) and a real edit conflict resolved with "Use mine"; also a plan four levels deep built through the details sheets, accepted by the server, reloaded, partly deleted with Undo, and a checklist imported into a list (`E2E_ONLY=nesting` runs just that). `E2E_ONLY=signedout` checks, with real layout, that on a wide window the sign-in page is centred and has no lists sidebar (screen tests cannot see layout). |

**Asking the server what it would notify.** The test server (`cmd/testserver`, never part of the deployed
image) gives each test user a fake push device and answers `POST /__test/pass?now=<time>` by running one real
scheduler pass as if it were that moment, replying with who would have been notified about what. So
`tests/reminderdevices.test.ts` can tick a repeating task with the real client, sync, and ask the real scheduler
whether the old occurrence's reminder still goes off: the join between the client moving a reminder and the server
firing it, which is where the "reminded about a task I had already done" bug lived. Planting that bug again fails
five of its tests. What this still cannot show is the real push service and the phone's own notification handling.

**The Helper role** (a person who can act on tasks but not add or restructure them) is tested at every layer:
`internal/store/helper_test.go` and `internal/api/helper_test.go` (every capability as owner, editor, helper and
viewer, a change judged whole, other lists out of reach, role changes, the notices, the Done button, saving a link);
`internal/sim` (helpers work and misbehave inside the multi-user simulation); `tests/helpersync.test.ts` (real
server, several people and devices: offline work across a role change, conflicts, forged requests);
`tests/ui/helper.test.ts` (every screen as each role, recording exactly which fields a helper's actions send); the
conformance vectors (the web app's field list equals the server's); and `E2E_ONLY=helper ./e2e.sh` (three real browsers:
owner, helper, viewer). Re-planting the bugs (a server that lets a helper add, a client that does not gate) fails them.

**A page that is not the server's build** is tested at each layer: the server stamps and refuses
(`internal/api/buildid_test.go`), the page decides (`tests/buildcheck.test.ts`, `tests/apibuild.test.ts`), the dialog and
the stopped sync are driven as a person would see them (`tests/ui/versionmismatch.test.ts`, with the harness able to
send a server build), and `E2E_ONLY=version ./e2e.sh` does it for real: a page that is open when the test server is
made to report a different build (`POST /__test/build`, test binary only) says so in the middle of the screen, is
switched off, writes nothing the server keeps, then recovers with a reload and sends what it held.
`E2E_ONLY=live ./e2e.sh` watches one person's page while another edits (adds a reminder, a note, a due date) and fails
if any task title is on screen twice, even for an instant (written to chase the report of an extra row, which turned
out to be an old page).

**Everyone / Me / a person** is worked out twice (the app, and the server for the morning summary), so it is tested
on both sides and together: the pages and the bulk actions that must not reach what is not showing
(`tests/ui/mefilter.test.ts`, `whose.test.ts`), the summary against every kind of list and assignee
(`internal/reminders/digest_mine_test.go`), the real client against the real scheduler as sharing changes
(`tests/mejoin.test.ts`, users mia and max), and three people in real browsers (`E2E_ONLY=me ./e2e.sh`).

**Test people are per file.** The real-server web tests share one server and run in parallel, so a test file that shares
lists with someone must use its own people (`test-web.sh` starts `sam`, `kim` and `lee` for `engine.test.ts`, and one set
per other file: `rex, rita, ruth` for `reminderdevices`, `omar, opal, otto` for `helpersync`). Two files sharing with the
same person made `engine.test.ts` fail intermittently (it expects Kim and Lee to have no other lists): the
"five failures in one file" that came and went for a while before the cause was found. Never reuse another file's people (the 1.35 reminders file uses `rhea, remy, rory`).

**No fixed dates in real-server tests.** The server drops changes from a device whose clock is far from its own, so a test that
gives a device a clock fixed on a past date passes the day it is written and fails a day later (two attachment tests did, and
only `release.sh` noticed). Start fake clocks from `Date.now()` and move them forward. The screen tests' fake users have real
UUID ids, because the client validates them.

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
claiming its own, hang a task under one already at the deepest level, send a stamp from the year 2027, set a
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
5. **Structure.** Nested at most `merge.MaxTaskDepth` (10) levels deep, parents exist in the same list, tasks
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
