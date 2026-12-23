# ToDone — HTTP API

Same-origin JSON API. Everything under `/api` needs a session cookie and
answers JSON; unauthenticated calls get **`401 {"error":"not signed in"}`,
never a redirect** (a service worker's `fetch` cannot follow a login page).

## Signing in

With the default `AUTH_MODE=oidc`, an OpenID Connect provider such as Authelia (authorization-code flow with PKCE) is used **once**
to establish who you are; ToDone then issues its own long-lived session
(`todone_session`, one year from sign-in, HttpOnly, SameSite=Lax, Secure over
HTTPS). The identity provider's own tokens are short (Authelia's last 1h/90m), which would sign people out of
a PWA constantly.

| | |
|---|---|
| `GET /auth/login[?return=/path]` | Redirects to the identity provider. `return` must be a local path; anything else is ignored. |
| `GET /auth/callback` | Completes sign-in, sets the session cookie, redirects to `return` (default `/`). |
| `POST /auth/logout` | Deletes the session server-side; 204. |

Protections (each has a test that fails if it is removed): PKCE; `state` bound
to the browser by a short-lived cookie (login CSRF); the pending login is
single-use; the ID token's signature, issuer, audience and expiry are
verified; the `nonce` must match; open redirects are impossible; only a hash of
the session token is stored.

A user row is created at first sign-in. People can only be shared a list after
they have signed in once.

### Local accounts (`AUTH_MODE=local`)

A server with no identity provider keeps the accounts itself. The session, the
cookie and everything after sign-in are the same; only how someone proves who
they are differs. In this mode `/auth/login` shows a username and password
form, `/auth/callback` does not exist, and these are added:

| | |
|---|---|
| `POST /auth/login` | The form post: `username`, `password`, `csrf` (and `return`). 303 to `return` on success; 401 with the same message for a wrong password, an unknown name and an account with no password yet; 429 with `Retry-After` after 8 tries for that name from one address in 15 minutes (or 60 from one address, or 40 for the name from anywhere, unless the address signed in lately). |
| `GET /auth/link/{token}`, `POST /auth/link` | Where a person opens the one-time link an admin gave them to choose a password (new account or reset). 410 once used or expired. |
| `GET /auth/signup`, `POST /auth/signup` | Only when `ALLOW_SIGNUP=true`: a stranger makes an ordinary (never admin) account. |
| `POST /api/me/password` | `{"current","new"}`: change your own password. Every other session of yours ends; this one is replaced. 403 for a wrong current password. |
| `POST /api/admin/people` | Admin: `{"username","displayName","isAdmin"}`. Makes an account with no password and returns `{"link","expiresInDays"}`. 409 if the name is taken. |
| `POST /api/admin/users/{id}/link` | Admin: a fresh one-time link for a person (a reset if they have a password, an invitation if not). Cancels their older link. |
| `PUT /api/admin/users/{id}/role` | Admin: `{"isAdmin"}`. The last admin cannot be demoted (409). |
| `PUT /api/admin/users/{id}/name` | Admin: `{"displayName"}` (up to 60 characters; empty goes back to the username). Local accounts only. Returns `{"displayName"}`. |

The admin routes answer 404 when an identity provider is in use. API keys work
the same in both modes.

## The public API (`/api/v1`) and API keys

For a person's own scripts and tools (Home Assistant, a Shortcut, a cron job). Described by
[`internal/api/openapi/v1.json`](../internal/api/openapi/v1.json), which is also served at
`GET /api/v1/openapi.json`; a test fails if that file and the routes in `internal/api/v1.go` differ.

- **Keys.** A signed-in person makes up to **10** keys in the app (Settings → Connected apps → Manage integrations → API),
  each with a name, what it may do (`capture`: save links and tasks, `read`, or `write`, which includes both) and,
  optionally, **which lists** it may use. The secret (`tdn_…`) is shown once; only a hash is kept, and the list shows its first
  8 characters. A key works until its owner deletes it (set `TOKEN_IDLE_DAYS` to expire unused ones), with one exception: while
  `SESSION_MAX_DAYS` is above 0, a key stops working (`401`, code `owner_signin_required`) once its owner has not signed in for
  that long, and works again when they do. Group membership is only checked at sign-in, so this is what stops a person removed
  from the group keeping working keys for ever; with `SESSION_MAX_DAYS=0` (what both deployments use) there is no such pause, and
  removing someone is still the admin's **Revoke**. Keys cannot make or delete keys, and never give admin power. Existing
  connection codes are `capture` keys.
- **Keys limited to lists.** `POST /api/v1/keys` takes `lists`: 1 to 50 list ids the person can see. Such a key sees only those
  lists: others are `404` (as if they did not exist) in every route, in `/changes` and in the capture targets; it cannot create
  lists or use `capture/say` (which can make one), and `GET /api/v1/me` reports `lists`. A list shared with the person later is
  not included; a list the person loses is gone for the key too. A key with no `lists` (`null`) uses every list.
- **Renaming and replacing.** `PATCH /api/v1/keys/{id}` `{label}` renames a key; `POST /api/v1/keys/{id}/rotate` gives it a new
  secret (shown once, like a new key) and ends the old one at once, keeping its name, access and lists. Both are for the signed-in
  browser only, and both are in the key's history (`renamed`, `rotated`).
- **Calling.** `Authorization: Bearer tdn_…`. No CORS: keys are for servers and scripts, not web pages.
- **Errors** are always `{"error": {"code": "not_found", "message": "…"}}`: `invalid`, `unauthorized`, `forbidden`,
  `not_found`, `conflict`, `method_not_allowed`, `too_large`, `rate_limited`, `key_limit`, `idempotency_mismatch`,
  `owner_signin_required`, `internal_error`.

| | |
|---|---|
| `GET /api/v1/me` | Any key: `{id, username, displayName, scopes}` |
| `GET /api/v1/lists`, `GET /api/v1/lists/{id}`, `GET /api/v1/lists/{id}/categories` | `read`. Lists you own or share, with your `role` |
| `POST /api/v1/lists` `{name, color?, icon?, id?}`, `PATCH /api/v1/lists/{id}`, `DELETE /api/v1/lists/{id}` | `write`. Only the owner changes or deletes a list; delete moves it to the Trash |
| `GET /api/v1/lists/{id}/tasks` | `read`. Tasks and subtasks in the list's order, a page at a time: `limit` (1-200, default 50), `cursor` (the last page's `next`), `done`, `due_before`, `due_after`, `assignee` (an id or `me`), `category`, `parent` (`top`, `any` or a task id), `q` |
| `GET /api/v1/tasks` | `read`. The same tasks and filters as a list's, across every list the key may use, ordered by list then position; `cursor` pages through it |
| `GET /api/v1/lists/{id}/members` | `read`. `{owner, members}` with ids, so an `assignee` can be named. Anyone who can see the list may ask |
| `POST /api/v1/lists/{id}/categories` `{name, color?, id?}`, `PATCH /api/v1/categories/{id}`, `DELETE /api/v1/categories/{id}` | `write`. Owner and editors, as in the app; a helper or viewer is `403`. Deleting a category leaves its tasks as they are; they show no category |
| `GET /api/v1/trash` | `read`. `{lists, tasks}` that were deleted and can still be restored (30 days) |
| `POST /api/v1/tasks/{id}/restore`, `POST /api/v1/lists/{id}/restore` | `write`. Brings it back: a list with its tasks, a task by itself (a subtask deleted on its own is restored on its own, as in the app). A task whose list is in the Trash is `409` (`conflict`): restore the list first. Restoring what is not deleted changes nothing; what has been emptied is `404` |
| `GET /api/v1/tasks/{id}`, `/subtasks`, `/reminders`, `/history` | `read`. A task's `ETag` header is its `etag` |
| `POST /api/v1/lists/{id}/tasks`, `POST /api/v1/tasks/{id}/subtasks` `{title, notes?, due?, assignee?, categoryId?, url?, important?, repeat?, repeatEvery?, repeatDays?, repeatUntil?, position?: "top"\|"bottom", id?}` | `write`. Added at the bottom unless `position` says top. `assignee` may be `me`. `repeatUntil` (`YYYY-MM-DD` or `null`) is the last day a repeating task may fall on: ticking it when its next date would come after that finishes it instead of moving it on |
| `PATCH /api/v1/tasks/{id}` | `write`. Only the fields sent change. `"completed": true` ticks it as the app does (a repeating task moves to its next date). Send `If-Match: <etag>` to be refused with `412` if it changed since you read it; without it the last write wins, field by field, as in the app. A task's list and parent never change |
| `POST /api/v1/tasks/{id}/complete`, `/reopen`, `DELETE /api/v1/tasks/{id}` | `write`. Delete moves it (and what is under it) to the Trash |
| `GET /api/v1/tasks/{id}/attachments`, `POST /api/v1/tasks/{id}/attachments?name=…` | `read` / `write`. The files on a task, oldest first; and attaching one: the request body is the file's bytes (any `Content-Type`), `name` is its name (default `file`). Same rules as the app: not a viewer; the server's size limit (`413`) and files per task (`400`); a server with no file storage answers `404` |
| `GET /api/v1/attachments/{id}`, `DELETE /api/v1/attachments/{id}` | `read` / `write`. Download a file (a picture or PDF as it is, anything else as a download, always `nosniff`); remove one from its task (a helper only their own, an editor or the owner any) |
| `POST /api/v1/tasks/{id}/reminders` `{remindAt, repeat?, repeatDays?, tz?, tzMode?, wall?, id?}`, `DELETE /api/v1/reminders/{id}` | `write`. Reminders are yours alone: nobody else's are ever shown or deletable |
| `GET /api/v1/changes?cursor=` | `read`. What changed since the cursor, deletions included (`deleted: true`), lists you lost access to in `removed`, and the `cursor` to use next. Without a cursor: everything you can see. Poll this instead of a webhook |
| `GET /api/v1/capture/targets`, `POST /api/v1/capture`, `POST /api/v1/capture/say`, `POST /api/v1/capture/say/{id}/undo` | As the `/api/capture*` routes below; need `capture` (or `write`) |
| `GET /api/v1/keys`, `POST /api/v1/keys` `{label, scopes?, lists?}`, `PATCH /api/v1/keys/{id}` `{label}`, `POST /api/v1/keys/{id}/rotate`, `DELETE /api/v1/keys/{id}` | Signed-in browser only. A `POST` with no `scopes` makes a `capture` key; the eleventh key is `400` with code `key_limit` |

**Writes are the app's own writes.** A `POST` or `PATCH` becomes the same field changes the apps send, stamped by the server's
clock, and goes through the same code as `/api/sync/push`: the same validation, role limits (a viewer's key cannot change a task, a
helper's can tick, assign, date and annotate), history, notices to people given a task, and live updates.

**Retrying.** Every `POST` that makes something accepts `Idempotency-Key` (up to 100 characters) or your own `id`: the same one
again answers `200` with `Idempotent-Replay: true` and the thing the first request made, never a second one. The server also
remembers for 24 hours what each `Idempotency-Key` was used for: the same key sent for a *different* request (another body) is
`422` with code `idempotency_mismatch`, instead of quietly answering with the first one's result. After a day the key is forgotten.

**Limits.** Per key: 60 reads in a burst, then 1 a second; 30 writes in a burst, then 1 every 2 seconds. Over it is `429`
(`rate_limited`) with `Retry-After`. A key's limit never slows another key or the person's own app. Every answer carries
`RateLimit-Limit`, `RateLimit-Remaining` and `RateLimit-Reset` (seconds until the allowance is full again) for the limit that applies
to that request. Reads are also counted per person across all their keys (150 in a burst, then 3 a second), so making more keys
does not buy more reads. There is no limit by address on the key routes: keys are 256-bit random secrets, so guessing is
infeasible, and behind the proxies an address is not a reliable thing to count; floods are for your reverse proxy to stop.

**Versioning.** `/api/v1` only ever gets additions: new routes, new optional fields, new fields in answers. Clients must ignore
fields they do not know. Anything removed or changed in meaning would be a `/api/v2`, and `/api/v1` would then answer with a
`Deprecation` header and a `Sunset` date at least six months ahead before it went.

**Deliberately not offered.** Moving a task to another list (a task's list never changes; the app's move copies the task with its
subtasks and reminders and deletes the original, which is not one atomic thing to promise a script: add it to the new list and
delete the old). Changing who a list is shared with. Webhooks (poll `/changes`). Keys that expire by date.

**Audit trail.** Every key remembers where and with what it was last used (`lastUsedFrom`, `lastUsedAgent` on `GET /api/v1/keys`),
and `GET /api/v1/keys/events` (signed-in browser only, never a key) is the person's own history, newest first: a key made,
first used, renamed, replaced, deleted, or ended by an administrator, each with the key's name, the start of its secret, what it could do, and where
it came from. The newest 200 events per person are kept. Settings → Manage integrations → "Key activity" shows them. The
address is what the proxies in front of ToDone report (`X-Forwarded-For`, else the connection's), and a client can add to that
header: it is a lead for a person reading their own history, never used to allow or refuse anything. Text is stripped of control
and invisible characters and cut at 200. Key events are also written to the server log. The dev copy of the database (`seed`) never
includes them.

**The API reference.** `/api/docs` is Swagger UI on the description above, for signed-in people only (anyone else is sent to
sign in and back). Choose **Authorize**, paste a key, then **Try it out** on any call: the requests are real, from the page, with
only that key (the page sends no cookie), so a "Read and write" key changes real data. Explore with "Read only". The files are
served from this site under a policy that allows nothing from elsewhere, and are the published library unchanged (a test checks
their hashes; to update, replace the files in `internal/api/apidocs/` and the sums in `apidocs_test.go`, and keep `LICENSE` and
`NOTICE`). The description itself, `/api/v1/openapi.json`, stays public.

**The `todone` command-line tool.** `go run ./cmd/todone help` lists it: `me`, `lists`, `tasks LIST`, `show`, `add LIST TITLE`,
`edit`, `done`, `reopen`, `rm`, `trash`, `restore`, `attach`, `files`, `fetch`, `detach` (files on a task), `changes` and `smoke` (`tasks --all` reads every list). It talks only HTTP, like any other client (a test fails if it imports
anything of the server's), takes its address and key from `--url`/`--key`, `TODONE_URL`/`TODONE_KEY` or `TODONE_KEY_FILE`, waits
out a `429`, and never prints the key. `todone smoke` tries every kind of call on a scratch list it deletes again, and checks
that each operation it used is in the published description. It needs a "Read and write" key, and is the check to run after any deployment.

The older `/api/capture*` and `/api/tokens` paths still work, with the same rules.

## Endpoints

| | |
|---|---|
| `GET /api/me` | `{id, username, displayName}` |
| `GET /api/changelog` | `{markdown}`: the release notes (`CHANGELOG.md`, built into the program), for the app's "What's new" page. Signed in only. |
| `GET /api/version` | `{version}`: the server's release number (shown in the web app's account menu). |
| `POST /api/sync/push` | `{changes:[Change]}` → `{results:[{type,id,ok,error?,conflicts?}]}` (same order) |
| `POST /api/sync/pull` | `{cursors:{listId:version}}` → `{lists, entities, removed}` |
| `GET /api/events` | Server-sent events: `hello`, `sync` (`{"type":"list"|"access","list":id,"version":n}`), `: ping` every 20 s |
| `GET /api/lists/{id}/members` | `{members:[{userId,username,displayName,role}]}` (404 if you cannot see the list) |
| `PUT /api/lists/{id}/members/{username}` | `{"role":"editor"|"helper"|"viewer"}` → 204. A helper can tick, assign, date and annotate existing tasks but not add, delete or rename (see DESIGN.md). Owner only. 404 if that user has never signed in. A person newly added to the list gets a push notification ("Sam shared a list with you", the list name and whether they can edit); a role change to someone already on it is not announced, and nothing is sent if they have notifications off, are in quiet hours, or have no device registered. Sharing never waits on, or fails because of, the push. |
| *(push, sync)* | A `POST /api/sync/push` that gives a task to someone other than the caller (sets `assignee` to them, or creates the task with them on it) sends that person a push notification, one per person per request ("Kim gave you a task" / "Kim gave you 5 tasks"), under the same rules as the sharing notice. Only a change that wins the merge counts; self-assignment, clearing, and repeating the same person announce nothing. The sync never waits on, or fails because of, the push. |
| `DELETE /api/lists/{id}/members/{userId}` | 204. Owner removes anyone; a member may remove themselves. |
| `GET /api/tasks/{id}/history?before=<cursor>` | `{entries:[{id,userId?,name?,field,old?,new?,sub?,from?,to?,at}], people:{userId:name}, next?}`: what happened to a task and what is under it, newest first, 50 at a time; `next` is the cursor for older ones. See *Task history* below. |
| `GET /api/conflicts` | `{conflicts:[{id,listId,entityType,entityId,field,yourValue,keptValue,…}]}` |
| `POST /api/conflicts/{id}/dismiss` | 204 |
| `GET /api/push/config` | `{enabled, publicKey}`: whether web push is set up, and the key browsers subscribe with |
| `POST /api/push/subscribe` | `{endpoint, keys:{p256dh,auth}, label}` → 204. The endpoint must be a real push service over HTTPS (Google, Mozilla, Apple, Windows); anything else is 400, because the server POSTs to it. Registering a device someone else used moves it to you. |
| `POST /api/push/unsubscribe` | `{endpoint}` → 204 (your own devices only) |
| `POST /api/push/test` | Sends a test notification to your devices → `{devices, sent, failed}`; dead devices are dropped |
| `GET /api/settings`, `PUT /api/settings` | Your notification preferences `{pushEnabled, quietStart, quietEnd, tz, snoozeMinutes, digestEnabled, digestTime}` (quiet times and `digestTime` are `"HH:MM"`, quiet times may be empty for none; snooze 1-1440; the morning summary defaults to on at `07:00`). A `PUT` that leaves a field out keeps its saved value, so an older copy of the app cannot switch the summary off by accident. Invalid values are 400. |
| `PUT /api/settings/zone` | `{tz}` an IANA zone name → `{changed}`. The app sends its device's zone; a change re-times the caller's following reminders and moves quiet hours. Unknown zone is 400. |
| `POST /api/reminders/{id}/snooze` | `{minutes?}` (1-1440, default 10; body optional) → 204. Used by the notification's Snooze button |
| `POST /api/reminders/{id}/done` | → 204. Ticks the reminder's task as the app would: everything under it too, parents whose subtasks are all done, and a repeating task moves to its next date (with the caller's reminders) instead of finishing. Pressing it again the same day does not move a repeating task twice. 403 for a view-only member (a helper may). Used by the Done button |
| `GET /healthz` | `ok`: the process is up (an orchestrator or health check restarts the container on this) |
| `GET /readyz` | `ready`, or `503` `not ready: database, reminders, push` naming the parts that are not working: the database does not answer, no reminder pass has succeeded for 5 minutes, or sends have been failing for 5 minutes with none succeeding. Monitoring watches this one |
| (any writing request) | `429` with `Retry-After` when one person has made more than 300 at once (then 5 a second). Treat it as "try again later", never as a refusal |
| `GET /signin` | A small page to sign in and run an end-to-end sync check (public; no session needed to load it) |

A stored `deleted` field also carries `at` (Unix milliseconds), set by the server when it received the deletion;
the Trash is emptied 30 days after the later of that and the stamp. Anything a client sends as `at` is ignored.

A `Change` is `{type:"list"|"task"|"reminder", id, fields:{name:{value,stamp,base?}}}`.
`base` is the stamp of the value the user was looking at when they edited
(omit if the field had none). See [DESIGN.md](DESIGN.md).

## Rules a client must follow

- **401** means sign in again (navigate to `/auth/login?return=…`); keep the
  outbox, nothing is lost.
- **Per-change rejection** (`ok:false`) is final for that change: drop it from
  the outbox, reset that list's cursor to `0` and re-pull (never *omit* the
  list from `cursors`). A legitimate edit should never be rejected; if one is,
  that is a bug.
- A network error or 5xx is retried with the same outbox; pushes are
  idempotent, so resending is always safe.
- **SSE is only a nudge to pull.** On `sync`/`access`, pull. On reconnect,
  pull. A missed event delays an update and never loses data.
- Open at most 10 event streams per user (the 11th gets 429).

## Limits and errors

| | |
|---|---|
| Body | 4 MiB → 413 |
| Changes per push | 5000 → 400 |
| Unknown JSON fields, malformed JSON, trailing data | 400 (a typo is never silently ignored) |
| Cross-origin unsafe request (`Origin` ≠ app origin, or `Sec-Fetch-Site: cross-site`) | 403 |
| No access to a list | 404 (indistinguishable from "does not exist") |
| Forbidden action on a list you can see | 403 |

## Reminders

A reminder is an entity (`type:"reminder"`, fields `task_id`, `remind_at` as an
RFC 3339 instant, `repeat` (`""`, `daily`, `weekly`, `monthly`), `repeat_days` (weekdays 0-6 for weekly,
1-31 or -1 for monthly), `tz`, `tz_mode` (`follow` or `fixed`), `wall` (`HH:MM`, for
following reminders), `acked_for`,
`last_due`, `deleted`, and `for_user`, below) owned by the person who set it: other members of the list
never receive it, except the one it names in `for_user`. `for_user` (a user id, or absent) says whom it is for. Another person who can work on the list (owner, editor or helper): they
receive the row, are notified while they are the task's assignee, and may change `remind_at`, `acked_for` and `deleted` but
not `for_user` or the repeat. The setter's own id means "whoever has this task": it is the setter's until the task has an
assignee, and the server then writes the assignee's id into `for_user` (and again at every reassignment, deleted reminders
included); a task given to nobody leaves it as it was and the setter is notified. Absent means the setter's alone, as every
reminder was before 1.35.0 (the server's one-off at that version's first start set `for_user` on the live ones whose task was
already given to someone else; `data-reminders-follow-assignee-1.35.0` in `schema_migrations`). A viewer may only create reminders with no `for_user`. The v1 REST reminder calls never set it.
A task can have any number (ids are random; older reminders
keep their derived id). The server moves a repeating reminder on after it fires
(writing `remind_at` and `last_due`). A person's own list settings (pinned, archived, where new tasks go) are a similar
personal entity, `type:"listpref"` (`list_id`, `pinned`, `archived`, `add_bottom`, `pins` (up to 50 task ids kept as shortcuts), `sort` (`manual`, `alpha`, `due` or `status`); it still accepts the old `color`, `icon`,
`done_mode`, `hide_done_subtasks`, which are ignored), with the derived id UUIDv5 of
`pref|userId|listId`. A list's look is set on the list entity itself (`color`, `icon`, `done_mode`,
`hide_done_subtasks`) and, like any change to a list, only its owner may write it. A scheduler on the server announces each reminder time
once, by Web Push, when it falls due; a reminder set offline and synced after its
time fires at once; ones more than seven days overdue are not announced (the
in-app list still shows them). A send that fails (no network, a busy push
service, or one refusing the server's key) is retried further apart each time, up
to every 15 minutes, until it succeeds or is that old (a day for a repeating one,
which then moves on). Snooze and Done from a notification are ordinary
later edits made by the server's own clock, so they sync to every device (snoozing
a repeating reminder adds a one-off reminder instead). Quiet hours hold a
notification until they end; with notifications switched off nothing is sent.

## Saving links (browser extension, share sheet)

A page can be saved to a list as a task: the page's title becomes the task title,
its address goes in the task's `url` field, and a summary goes in the notes. New
links go to the **top** of the list.

The extension cannot use the browser's sign-in cookie, so it uses a **connection
code** (capture token): `Authorization: Bearer tdn_…`. A code works on the capture
routes only (it can list the person's lists and add tasks; it reads nothing else,
manages no tokens, is never an admin) and stops working the moment it is deleted
or the person is blocked or loses access.

| | |
|---|---|
| `GET /api/tokens` | the person's codes (name, made, last used; never the secret) — cookie only |
| `POST /api/tokens` `{label}` | make one; the secret is returned **once** (`{token, item}`); at most 10 — cookie only |
| `DELETE /api/tokens/{id}` | revoke one at once — cookie only |
| `GET /api/capture/targets` | `{lists:[{id,name,role,categories:[{id,name,color}]}], defaultList, ask}`: lists the person owns or may edit, by name, each with its live categories in their order, and where they chose shared things to go (below) — cookie or code |
| `GET /api/settings/share` | `{listId, ask}`: the same choice. `listId` is `""` when none is chosen or the chosen list can no longer be added to (deleted, removed, or now view-only). A list the person has *archived* is still reported; the web app notices that itself and asks instead. Cookie only. |
| `PUT /api/settings/share` | Body `{listId, ask}`; replies with it. `listId` must be `""` or a list the person owns or may edit, else 400. Cookie only: a connection code can read the choice (through `targets`) but not change it. |
| `POST /api/capture` | `{url, title, summary, due, listId}` **or** `{…, newList}` — cookie or code. `url`, `due` (`YYYY-MM-DD`), `categoryId` and `id` are optional (`categoryId` files the task in that category of `listId`; one that is deleted, or belongs to another list, is ignored and the task is still saved; ignored with `newList`) (`id` is a lower-case UUID the client makes up: sending the same one again returns that task with `duplicate:true` instead of adding another, which makes retries from a queue safe); with no `url` it is a plain task from words (needs a `title`), which is what the phone and watch voice app sends |

`POST /api/capture` answers `201 {listId, listName, taskId, duplicate:false, category?}` (`category` is the name it was filed under, when it was), or
`200 … duplicate:true` when the page (ignoring its `#fragment`) is already in the
list, in which case nothing is added (only links are deduplicated; the same words
said twice are two tasks). A `newList` name matching an existing list
the person can edit (ignoring case) reuses it, so saving to "Watch later" twice never
makes two lists. `url` must be http(s) with a host and no spaces, control characters
or login; `javascript:`, `data:` and `file:` are refused (a saved link is shown
as a tappable link). A task's own `url` field, written through sync, may also be a link into
another app (`nn://note/69d90b5a50197fd9aac516dd`); see Security. A missing title falls back to the site name; titles are cut at
500 characters and summaries at 10,000. `403` for a read-only list, `404` for a
list the person cannot see.

Requests that carry a bearer code on a capture route are let through even though
their `Origin` is the extension's (`chrome-extension://…`); every other route, and
every cookie request, keeps the same-origin checks.

The extension itself is served by the app: `GET /extension/…` (the files, so the
popup can read `manifest.json` to see whether a newer version exists) and
`GET /extension.zip` (the folder zipped, with a `config.json` holding this server's
address). There is no web store: load the unzipped folder in the browser.

On a phone, the installed app is a **Web Share Target** (Android): sharing a page to
ToDone opens `/share?title=&text=&url=`, which shows "save to which list" and adds the
task locally (so it works offline and syncs like any other edit). iPhone has no such
feature for web apps, so there is no iPhone share route yet.

### Where shared things go

One setting per person, used by the phone's share sheet and the browser extension alike: `{listId, ask}`.
With a `listId` and `ask: false`, a shared page is saved straight to that list (the phone then closes the window to return
to the app it came from; the extension's popup saves and closes itself). With `ask: true`, or no list, the person is asked
which list, with `listId` (if any) offered first. `listId` is kept when `ask` is true, so switching back loses nothing.
Set it in the app under **Settings → Connected apps**. The phone keeps a copy of the last answer so a share still works with
no connection.

### Saying a sentence: `POST /api/capture/say`

For voice and typed shortcuts. Body: `{text, id?, defaultList?, reviewList?}`. The server works out the
items and where they go from the person's own lists and tasks:

- `Add milk, eggs and bread to groceries` → three tasks at the top of the list *Groceries*.
- `Add milk, eggs and bread to shoprite groceries` → three **subtasks** of the task *Shoprite* in *Groceries*
  (either word order, filler like "the / my / list / task / under / in" is ignored, plural endings fold).
- **Speech has no commas**, so in an "add … to …" command the word **"and"** separates items ("milk eggs and
  bread" is three), except in pairs that are one thing ("salt and pepper", "mac and cheese", and any pair you
  already use as a task). Words with no separator at all ("paper towel toilet paper") are split into names the
  person already uses plus a built-in list of ordinary groceries and household items, if the whole run is made of
  such names; a run of four or more unfamiliar words is kept as one item and flagged for review. A spoken "comma"
  also separates. A plain sentence with no "add" ("call mom and dad") is never split on a single "and".
- Names run together or apart ("shop rite" / "shoprite") are the same name. One letter off in a longer word is
  matched but flagged. Anything further off is not guessed at (it goes to review).
- No destination (`buy milk`) → `defaultList` (default `Inbox`, made if missing). Items are split only when
  the words look like a list (a comma, or two "and"s): "salt and pepper" stays one.
- Only lists you may edit are destinations; a viewer's or a helper's list is never written to (saving a link adds a task).

**Dates and reminders.** Spoken dates and times are read first, so they are not mistaken for part of a list
name, and are taken in the zone sent as `tz` (the device's; else the person's saved zone; else the server's):
`Add call mom on friday at 9AM` is a task *call mom* due Friday with the person's own reminder at 9:00 AM;
`Add check grocery list tonight at 6PM` is due today with a reminder at 6 PM. Understood: `today`, `tonight`,
`tomorrow`, `day after tomorrow`, weekdays (`friday`, `on/by/this/next friday`), `March 3rd`, `the 3rd of March`,
`on 12/3`, `in 2 hours / half an hour / 3 days`; times `9am`, `9:30 p.m.`, `at 18:30`, `at noon`, `at 6`. **Repeats** make a repeating task (the task's `repeat`, `repeat_every`, `repeat_days`): `every day`, `daily`, `every 3
days`, `every other week`, `every tuesday`, `every mon, wed and fri`, `every weekday`, `every weekend`, `monthly on the
15th`, `every year`. With no date said it starts on the first day that fits; a time given with it sets a one-off
reminder. A date alone
(`by friday`) sets a due date and no reminder; a time alone is the next time it comes round. Every item of a
multi-item sentence gets the due date and its own reminder. The response (and its `message`) spells out what was
understood: `due`, `remindAt`, `repeat`, "Due Fri Nov 20, reminder at 9:00 AM." Names that look like dates ("Monday plans")
are not read as dates. Whatever had to be interpreted (no AM/PM: the next time it comes round; `next friday`;
a time that has already passed: due date but no reminder) is filed for review like any other doubt.

**Top or bottom.** Items go to the top of the list or task, unless the person has set that list to add at the bottom
(`add_bottom` in their own `listpref`, changed with the button in the app's add box); then they go to the end, in the
order said, and the message says "to the bottom of …". It is read for the list the items land in, including the default
list. Items that cannot be placed, and the review task, always go on top.

**It does not guess.** An exact match is placed with no fuss. Anything else is flagged for review in the
list `reviewList` (made if missing). Without one the note goes in the person's own **Inbox** under its **To review** category (both made if missing; the Inbox is the person's own, never one shared with them; at 30 categories the note goes in without one), and a `Needs review` list they still have keeps being used: a **"Review: <what you said>"** task whose notes say
what was heard, how it was understood, the problem and what was done, with the person's own reminder set for
**5 minutes later**.
- *No match, or more than one thing fits* (`add paint to the garage list`): the items are **not** put in any real
  list; they go under the review task, as its subtasks.
- *A close but not exact match* (a speech recognizer's slip, `shoprit`): placed in the best match **and** a review
  task is made so it gets checked.
- *Unsure whether it was one task or several, or too many items*: placed, and a review task is made.

The response has a ready-to-show `message` (`"Added 3 items to Groceries › Shoprite."`, or why it needs a
look), `listId/listName`, `parentId/parentTitle`, `tasks`, `review`/`reviewTaskId`, `duplicate`. `id` makes a retry
safe: every task id (and the review task and its reminder) is derived from it, so a resend adds nothing.

### Taking a sentence back: `POST /api/capture/say/{id}/undo`

For when it was heard wrong. `{id}` is the `id` the sentence was sent with (the apps always send one). Deletes
the tasks that sentence added (its items, and its review task if it made one), like any deletion, and only for
someone who may edit the list; the list itself stays. Works with a session or a connection code.
`200 {"removed": 3}`; `404` if nothing from that sentence is left; `400` for a bad id.

### Exporting your data: `GET /api/export`

Everything the person can see, as plain JSON (`todone-export.json`, sent as a download): their user, and each
list they own or belong to with its `role`, its fields (name, color, icon…), its tasks (subtasks refer to their
parent by `parent_id`) and the person's own reminders. No sync internals, no deleted things, and never other
people's reminders. A signed-in session only: a connection code gets `401`.

## Not built yet

Rate limiting (relies on the proxy), and Postgres LISTEN/NOTIFY for events and
the reminder scheduler (needed only with more than one replica: both are
in-process, so a second replica would announce reminders twice).
## The Trash

Deleting is a soft delete: `deleted: true` on a task or list. A person's own deletion (Delete, Clear done, Delete
list) also writes `trashed: true`, which is what the app's Trash lists; the app's own housekeeping (moving a task, the
Undo of an import, the server's undo of a spoken sentence) writes only `deleted`, so it is never shown there. Bringing
something back writes `deleted: false, trashed: false`.

The server empties what has been in the Trash for `store.TrashDays` (30) once a day (and two minutes after it starts):
the row is kept as a stub with only `deleted`, `trashed`, `list_id`, `parent_id` (and `task_id` for a reminder), its
list version moves on so devices pull it, and any conflict that quoted the old content is deleted. A list that was
emptied takes all of its tasks and their reminders with it. Rows from before `trashed` existed are never emptied.

## Task history

The server records each field of a task that actually changes (table `task_history`), in the same transaction as the
change, whichever way it arrived. History is **not synced**: a client asks for one task's when someone opens it, and
should say it needs a connection when there is none.

`field` is a task field (`title`, `description`, `completed`, `due_date`, `assignee`, `category_id`, `important`,
`on_top`, `url`, `deleted`), `repeat` (the three repeat fields as `{repeat,every,days}` or `null`), or one of
`created` (`new` is the title), `moved`, `moved_out` and `ticked` (a repeating task completed: `old` and `new` are the
due dates). Show an unknown value as "changed it".

`moved` carries `from` and `to`, each `{list, under?}` (`under` is the title of the task it sat under), either left out
if the caller cannot see that list.

**What is under the task**, at any depth, is included when it was created, completed, ticked, deleted, restored or
moved: those entries have `sub`, its title. `moved` there means it was brought in, and `moved_out` (which also has
`from` and `to`) that it went elsewhere. Other changes to a subtask, and its reminders, are in its own history only. A
subtask carried along when its parent moves is not listed as moved, and neither is the unticking of subtasks that a
repeating task does to be ready for next time.

- Nothing is recorded for reordering, a resend, or an edit that lost to a newer one.
- `reminder` entries (`old` and `new` are `{at,onDue,repeat,days}` or `null`) are returned only to the person whose
  reminder it is. What a reminder does by itself is left out: moving on to its next repeat, being re-timed for a time
  zone, following the due date ("on the due day"), and being carried along when a task is moved.
- One person's edits to a title or notes within 5 minutes are one entry.
- Anyone who can see the task's list may read it, including what happened before they joined. Otherwise, and for a
  task that does not exist, `404`.
- A move makes a new task. A client that moves one sets the unchangeable field `moved_from` (the old task's id) on the
  copy, and history carries on, only as far back as the caller can see the lists it was in.
- Entries are removed after a year, and when the task is emptied from the Trash (with those of the tasks it was moved
  from).

## `GET /api/admin/users`

Administrators only (the `ADMIN_GROUP` group with an identity provider; the admin flag with local accounts). Each person: `id, username, displayName, isAdmin, disabled,
groups, lastLoginAt, sessions, devices` (devices with notifications set up), `lists` (owned), and since 1.5.0
`createdAt`, `lastSeenAt` (latest session activity to within an hour; null if never), `notificationsOn` (their own
switch), `platforms` (for example `"Android · Chrome"`, one per kind of current session) and `tokens` (connected apps).

## Which build answered, and refusing an old page

Every `/api/` reply carries `X-ToDone-Version` (the release) and, when the server has a built app to identify,
`X-ToDone-Build` (one value per build of the web app). The web app sends its own as `X-ToDone-Client-Build` on every
request; if it is present and differs from the server's build, any request other than GET, HEAD or OPTIONS is answered
`426` with `{"error":"this page is out of date: reload it"}`. Requests without the header are not affected.
