# ToDone — HTTP API

Same-origin JSON API. Everything under `/api` needs a session cookie and
answers JSON; unauthenticated calls get **`401 {"error":"not signed in"}`,
never a redirect** (a service worker's `fetch` cannot follow a login page).

## Signing in

Authelia (OpenID Connect, authorization-code flow with PKCE) is used **once**
to establish who you are; ToDone then issues its own long-lived session
(`todone_session`, one year from sign-in, HttpOnly, SameSite=Lax, Secure over
HTTPS). Authelia's own tokens last 1h/90m, which would sign the family out of
a PWA constantly.

| | |
|---|---|
| `GET /auth/login[?return=/path]` | Redirects to Authelia. `return` must be a local path; anything else is ignored. |
| `GET /auth/callback` | Completes sign-in, sets the session cookie, redirects to `return` (default `/`). |
| `POST /auth/logout` | Deletes the session server-side; 204. |

Protections (each has a test that fails if it is removed): PKCE; `state` bound
to the browser by a short-lived cookie (login CSRF); the pending login is
single-use; the ID token's signature, issuer, audience and expiry are
verified; the `nonce` must match; open redirects are impossible; only a hash of
the session token is stored.

A user row is created at first sign-in. People can only be shared a list after
they have signed in once.

## Endpoints

| | |
|---|---|
| `GET /api/me` | `{id, username, displayName}` |
| `POST /api/sync/push` | `{changes:[Change]}` → `{results:[{type,id,ok,error?,conflicts?}]}` (same order) |
| `POST /api/sync/pull` | `{cursors:{listId:version}}` → `{lists, entities, removed}` |
| `GET /api/events` | Server-sent events: `hello`, `sync` (`{"type":"list"|"access","list":id,"version":n}`), `: ping` every 20 s |
| `GET /api/lists/{id}/members` | `{members:[{userId,username,displayName,role}]}` (404 if you cannot see the list) |
| `PUT /api/lists/{id}/members/{username}` | `{"role":"editor"|"viewer"}` → 204. Owner only. 404 if that user has never signed in. |
| `DELETE /api/lists/{id}/members/{userId}` | 204. Owner removes anyone; a member may remove themselves. |
| `GET /api/conflicts` | `{conflicts:[{id,listId,entityType,entityId,field,yourValue,keptValue,…}]}` |
| `POST /api/conflicts/{id}/dismiss` | 204 |
| `GET /api/push/config` | `{enabled, publicKey}`: whether web push is set up, and the key browsers subscribe with |
| `POST /api/push/subscribe` | `{endpoint, keys:{p256dh,auth}, label}` → 204. The endpoint must be a real push service over HTTPS (Google, Mozilla, Apple, Windows); anything else is 400, because the server POSTs to it. Registering a device someone else used moves it to you. |
| `POST /api/push/unsubscribe` | `{endpoint}` → 204 (your own devices only) |
| `POST /api/push/test` | Sends a test notification to your devices → `{devices, sent, failed}`; dead devices are dropped |
| `GET /api/settings`, `PUT /api/settings` | Your notification preferences `{pushEnabled, quietStart, quietEnd, tz, snoozeMinutes}` (quiet times `"HH:MM"` or empty for none; snooze 1-1440). Invalid values are 400. |
| `PUT /api/settings/zone` | `{tz}` an IANA zone name → `{changed}`. The app sends its device's zone; a change re-times the caller's following reminders and moves quiet hours. Unknown zone is 400. |
| `POST /api/reminders/{id}/snooze` | `{minutes?}` (1-1440, default 10; body optional) → 204. Used by the notification's Snooze button |
| `POST /api/reminders/{id}/done` | → 204. Completes the reminder's task; 403 for a view-only member. Used by the Done button |
| `GET /healthz` | `ok` |
| `GET /signin` | A small page to sign in and run an end-to-end sync check (public; no session needed to load it) |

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
`last_due`, `deleted`) owned by the person who set it: other members of the list
never receive it. A task can have any number (ids are random; older reminders
keep their derived id). The server moves a repeating reminder on after it fires
(writing `remind_at` and `last_due`). A person's list settings are a similar
personal entity, `type:"listpref"` (`list_id`, `pinned`, `archived`, `color`,
`icon`, `done_mode`, `hide_done_subtasks`), with the derived id UUIDv5 of
`pref|userId|listId`. A scheduler on the server announces each reminder time
once, by Web Push, when it falls due; a reminder set offline and synced after its
time fires at once; ones more than seven days overdue are not announced (the
in-app list still shows them). Snooze and Done from a notification are ordinary
later edits made by the server's own clock, so they sync to every device (snoozing
a repeating reminder adds a one-off reminder instead). Quiet hours hold a
notification until they end; with notifications switched off nothing is sent.

## Not built yet

Rate limiting (relies on the proxy), and Postgres LISTEN/NOTIFY for events and
the reminder scheduler (needed only with more than one replica: both are
in-process, so a second replica would announce reminders twice).