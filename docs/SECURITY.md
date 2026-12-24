# ToDone — Security review

Reviewed 2026-11-20 from an attacker's point of view. The app is reachable from
the internet, holds a family's private lists and tasks, and sends
push notifications, so the questions were: who can get in, what can a signed-in
person do beyond their own data, and what can an anonymous caller do to the
server.

## Trust boundaries

| Boundary | Control |
|---|---|
| Internet → app | Everything under `/api` needs a session cookie; unauthenticated calls get 401. Only `/healthz`, `/readyz` (says no more than which part is down), `/auth/*`, `/signin` and the static app are open. |
| Who may sign in | With `AUTH_MODE=oidc`: Authelia or another provider (OIDC code flow + PKCE, `state` bound to the browser, one-time pending login, nonce, ID-token signature/audience checked) **and** membership of the group named by `ACCESS_GROUP` (or `ADMIN_GROUP` for admins; defaults `todone` and `todone-admin`). No groups claim means nobody gets in. With `AUTH_MODE=local`: a username and password ToDone checks itself, or a one-time link from an admin (see below). |
| Session | 256-bit random token, only its hash is stored. `HttpOnly`, `Secure`, `SameSite=Lax`. Revocable server-side. |
| Browser attacks | CSRF Origin + Fetch-Metadata check on every unsafe request; strict CSP (`script-src 'self'`, no framing, `base-uri 'none'`); no `innerHTML`/`{@html}` anywhere in the client. |
| Person → other people's data | Every sync write is authorized per list under a row lock; personal entities (reminders, list settings) are owner-checked (a reminder made *for* someone else is also sent to, and answerable by, that person, who can move or remove it but not re-point it; the person who sets it must be able to work on the list, so must the person it is for, and a viewer can only remind themselves; naming oneself in `for_user` means "whoever has this task" and needs the same standing, a viewer being refused); cross-list writes by claiming a different `list_id` are refused (tested). |
| Server → outside | The only outbound calls are to Authelia and to push services. Registered push endpoints are allow-listed (HTTPS, exact hosts, no redirects), so a user cannot make the server call internal addresses. |
| Container | Non-root, no capabilities, read-only root filesystem, scratch image (the compose file sets these). |

## Findings fixed in this review

| # | Severity | Finding | Fix |
|---|---|---|---|
| 1 | Medium | **Stale admin power.** Groups are read at sign-in only and sessions last a year, so an admin demoted at the identity provider stayed admin for up to a year. | Admin power is believed only for `ADMIN_FRESH_HOURS` (24) after the sign-in that checked the group; after that `/api/me` says non-admin and admin routes return 403 until they sign in again. Ordinary use is unaffected. Opening the admin page while lapsed sends the person through the sign-in service by itself (at most once a minute); with their single sign-on session open that needs no password and brings them back, and it is also what re-checks the group. |
| 2 | Medium | **Unauthenticated memory/CPU exhaustion.** `/auth/login` needs no session and stored every start in an unbounded in-memory map, sweeping the whole map on every request. | Capped (`MaxPendingLogins`, 5000); a full table answers 429 and only then sweeps. |
| 3 | Low–medium | **Push allow-list too wide.** `*.googleapis.com` included `storage.googleapis.com`, where anyone can host an endpoint and receive the VAPID-signed, encrypted payload. | Google is matched exactly (`fcm.googleapis.com`). |
| 4 | Low | **Reminder-id squatting.** Reminder ids are derived from (person, task), so an editor could compute another member's id and create it first, blocking that person's reminder on the task. | Creating a reminder under another list member's derived id is refused. |
| 5 | Low | **Conflict inbox outlived access.** After being removed from a list a person still received the other member's value that had beaten theirs. | The inbox only returns conflicts on lists the person can still see. (The simulation's "no silent loss" invariant now excuses authors who have lost access.) |
| 6 | Low | **NUL byte in text** made Postgres reject the row with a server error instead of a clean rejection. | Refused by validation in Go and TypeScript (shared test vectors regenerated). |
| 7 | Low | **Live streams outlived the session.** An open event stream kept running after sign-out, an admin revoke or expiry. | Each keepalive re-checks the session and ends the stream. |
| 8 | Low | **Reflected text.** `/auth/callback?error=…` repeated attacker-chosen text on a trusted page. | Only real OAuth error codes are shown. |
| 9 | Low | **No HSTS / extra headers.** | `Strict-Transport-Security` (no `includeSubDomains`: other hosts on the same domain may be plain http), `Cross-Origin-Opener-Policy`, `Permissions-Policy` (camera, location, payment and USB off; the microphone allowed for the app's own origin only, for add-by-voice: `microphone=()` would block it even when the person allows it in the browser). |
| 10 | Low | Root filesystem writable; two indirect dependencies behind advisories (`x/crypto`, `golang-jwt`). Neither vulnerable code path is used. | `readOnlyRootFilesystem: true`; both dependencies updated. |

Each fix has a test that fails without it (the cap, the freshness window, the
stream check, the error text and the HSTS header were each broken on purpose
to confirm).

## Local accounts (`AUTH_MODE=local`)

For a server with no identity provider, ToDone keeps usernames and passwords
itself. What protects them, each with a test that fails if it is removed:

- **Passwords** are stored as argon2id (19 MiB, 2 passes, per-hash random salt, parameters kept in the hash so the
  cost can rise later). 10 to 200 bytes, not the username; no composition rules. A stored hash with absurd
  parameters is refused rather than run.
- **Guessing** is throttled in three ways, each over 15 minutes: 8 tries for one username from one address, 60 tries from
  one address, and 40 tries for one username from anywhere. A try is counted before the password is checked (a burst
  sent together cannot all slip under the limit) and handed back if it was right, and at most 4 passwords are hashed
  at once, so a flood cannot use up memory. A throttled name is refused even with the right password, so a guess cannot
  succeed late; but strangers guessing at an account cannot lock its owner out from where they usually sign in (an
  address that signed in properly in the last 30 days is not held by the 40-try ceiling). A name guessed at by many
  addresses at once can still be closed to *new* addresses for up to 15 minutes. The address is the connection's own
  unless `TRUST_PROXY=true`, which believes the last `X-Forwarded-For` entry: set it only behind a proxy that writes
  that header. The server logs a warning when the header arrives with it off, because everyone behind the proxy then
  counts as one address. The tables are in memory and bounded; a full table drops the names with the fewest failures first.
- **No account enumeration**: a wrong password, an unknown name and an account with no password give the same message,
  and an unknown name still pays for a hash check.
- **Sign-in form**: a double-submit CSRF token (cookie plus hidden field, constant-time compared), an `Origin` check,
  `frame-ancestors 'none'`, `no-store`, and `return` limited to local paths. The page loads nothing from anywhere.
- **Sessions** are always new at sign-in (a cookie planted beforehand is worthless). Changing or resetting a password
  ends every session of that person, cancels their open links, and ends their API keys and connection codes (each is
  written into their key history as "password_changed"). A key made with a stolen password does not outlive the fix.
- **Who is listed.** The share picker normally offers everyone who has signed in. With `ALLOW_SIGNUP=true` a stranger
  could browse that list, so the search then finds only a person whose whole username is typed.
- **Links** (invitations, resets, the first-run setup link) are 256-bit random, stored only as a hash, work once, last 7
  days, and a newer link cancels an older one. They are shown once, to the admin, and logged only for first-run setup.
- **First run** with no admin makes one named `ADMIN_USER` (default `admin`): with `ADMIN_PASSWORD` if given, otherwise
  with no password and a one-time setup link in the log. There is no default password.
- **Admin power** is a flag an admin sets, read from the database on each request, so it does not lapse or need an
  identity provider; the last admin cannot be demoted.
- The dev-copy tool never copies password hashes or links.

Not built, and said so: no second factor, no e-mail (a lost password is reset by an admin handing over a link), no
account lockout beyond the throttle, no password-breach check.

## Assigning tasks

A task's `assignee` is checked on the server on every push: it must be the list owner, an editor or a helper of that
list, so a viewer, a stranger or a made-up id is refused; clearing it is always allowed. A link typed by hand is normalised on
the device (https added and tracking dropped for a web address; a link into another app kept as typed; anything else
refused) and then validated by the server's rule for a task's link (see "Links are untrusted input").

## Old pages writing to a newer server

A page left open across an update is the same risk as an old client, and is closed the same way twice: the page shows
a blocking dialog and stops syncing, and the server refuses (426) any write from a page that says it is a different build
than the server's (the server's build id is the one written beside the embedded app). Reading by GET is still allowed.
Pages that do not say which build they are (older apps, the browser extension, scripts) are unaffected, because there
is nothing to compare; this protects against the web app's own staleness, not against a hostile client, which the
server's other checks already handle. See "When the page is not the build the server runs" in DESIGN.md.

## The Helper role

A helper may only change certain fields of tasks that already exist (see "The Helper role" in DESIGN.md). It is
enforced in `Store.Push`, the one place every write passes through (the app, the notification's Done button, voice and
link capture all use it), so nothing depends on the app hiding a control. Checked in tests as each role, with requests
sent from a real browser that bypass the app: adding, renaming, reordering, moving, deleting, trashing, starring,
linking and repeating are refused; a change that mixes an allowed field with a forbidden one is refused whole; an
helper cannot create a task even with only an allowed field; one cannot use the role to reach another list; a
demoted helper's queued work is refused as read-only; and saving a link into the list (an add) is refused, as for a
viewer. The multi-user simulation includes helpers and has them try each of these as adversaries.

## Saving links: connection codes

Added later (see API.md). A connection code lets the browser extension add tasks.

- **Scope.** A code works on `/api/capture/*` only: list the person's editable lists (and read where they chose
  shared things to go), add a task. It cannot change that choice. It cannot read tasks, manage codes, or reach anything else, and is never
  an admin. Codes are made, listed and deleted from the signed-in app only.
- **Storage.** 256 random bits, shown once; only a SHA-256 is kept (like sessions).
  At most 10 per person. Deleting one, blocking the person, or losing the access group
  at sign-in ends them at once; one unused for 90 days ends by itself.
- **CSRF.** A bearer request on a capture route skips the same-origin check (the
  extension's origin is `chrome-extension://…`). That is safe because a web page cannot
  attach an `Authorization` header cross-site without a CORS preflight, which the
  server never grants. The skip applies to capture routes only, and a bearer header on
  any other route does not bypass anything (tested).
- **Links are untrusted input.** What the browser extension and the share sheet send must be an http(s) address with a
  host (no embedded login, no spaces; `CheckURL`). A task's own link (`CheckLink`) may also be a link into another app,
  `scheme://something` such as `nn://note/69d90b5a…` for Notesnook, because lists are shared and a link planted by
  another member is one tap from the person it was shared with, schemes that can run script, read files or reach the
  browser or system are refused outright: `javascript` (including the `javascript://x%0Aalert(1)` form), `data`,
  `vbscript`, `file`, `blob`, `filesystem`, `about`, `view-source`, `chrome`, `chrome-extension`, `chrome-untrusted`,
  `chrome-search`, `moz-extension`, `resource`, `intent`, `jar`, `search`, `search-ms` and anything starting `ms-`
  (Windows handlers such as `ms-msdt`). A scheme needs two or more characters and the `//` (so `mailto:`, `tel:` and
  a one-letter drive are out), and no login in it. A web link opens in a new tab with `rel="noopener noreferrer"`; an
  app link opens in place (a new tab would be left empty), and the browser asks before it launches an app. Page titles
  and descriptions are plain text, never HTML. Server and client validate the link identically (shared test vectors).
- **The default list is checked on the server, twice.** Saving the choice refuses any list the person cannot add to, and
  reading it leaves out a list they have since lost (removed, demoted to view-only, deleted), so nothing is ever saved
  somewhere they cannot see. The capture itself re-checks permission regardless of what the extension was told.
- **No server-side fetching.** The page description comes from the extension (which
  reads the page you are on) or from what the share sheet sent. The server never
  fetches a link on anyone's behalf, so there is no SSRF surface.
- **The extension** asks for no broad host access: it reads the current page only
  when clicked (`activeTab`) and is allowed to talk to the one server it was connected
  to. The code is kept in the extension's own storage.

## Attached files

Anyone who can open a task can be handed a file by its owner, so a file is treated as hostile content from another person.

- **Who.** Members only: a viewer looks, a helper adds files and removes their own, editors and the owner remove any. A
  stranger gets 404 (not 403) for a file in a list they are not in, the same as for the list itself. The row naming a file
  is accepted only once the file is on the server at the size it states, so a row cannot point at a file that is not there. Knowing a file's hash is not enough to be given the file: the row's author must have sent
  the bytes to this server (`blob_uploads`) or already share a list that has the file, so someone removed from a list cannot attach
  its files again. A row the Trash has emptied stays empty, and putting a removed file back counts against the five-a-task limit.
  A file's thumbnail is kept from its first upload and cannot be replaced by another member. `todone fetch` never overwrites a file.
- **What is served.** The kind of file is decided from its first bytes, never from the type the uploader claimed. Only PNG,
  JPEG, GIF, WebP and PDF are shown in the browser; everything else (HTML and SVG included) is sent as a download
  (`application/octet-stream`, `Content-Disposition: attachment`) with `X-Content-Type-Options: nosniff`, and every file is
  sent with `Content-Security-Policy: default-src 'none'; sandbox` (a PDF without `sandbox`, which its viewer needs), so a
  script in an uploaded file never runs with this site's cookies.
- **Content-addressed.** A file is stored under its SHA-256 and the hash is verified while it is written (a mismatch is
  refused, and nothing is left behind), so a file cannot be swapped for a different one later. Two people attaching the
  same bytes share one copy, which is not visible to either; a file is only reachable through a row in a list the asker
  belongs to, never by its hash.
- **Mealie import.** Only when `MEALIE_URL` and `MEALIE_TOKEN` are set. The server alone talks to Mealie, to the one configured address, read-only. The token is never sent to a browser, and is not sent anywhere a redirect points (redirects are not followed). A recipe name or picture id from the app is checked against Mealie's own shapes before it goes into a request path, so a person cannot steer a request elsewhere. Pictures are passed on only when Mealie says they are `image/webp` and are served with `nosniff`. Every request counts against the person's request allowance, so a signed-in person cannot use ToDone to flood Mealie. Mealie's own error text is never shown, only a plain message.
- **Limits.** Per-file size (`ATTACHMENT_MAX_MB`) and files per task (`ATTACHMENT_MAX_PER_TASK`) are enforced by the server;
  a client that skips its own checks is refused. Uploads are streamed to disk, not held in memory. There is no per-person
  quota yet.
- **Pictures.** The browser scales large pictures and re-draws JPEGs, which drops their location and camera data; a
  picture a person attaches by another client is stored as sent.

## Residual risks and decisions for the owner

1. **Removed from the access group ≠ signed out.** Group membership is checked only
   at sign-in, so a removed member who keeps using the app keeps ordinary access
   for as long as they keep using it (the deployments set no hard limit,
   `SESSION_MAX_DAYS=0`, by choice: nobody who uses the app has to sign in again), and
   keeps their connection codes, unless an admin presses **Revoke**: removing someone is both steps. Sessions
   unused for 60 days and codes unused for 90 end by themselves. Closing it properly
   means re-checking groups in the background (a refresh token from the identity provider); not built. API keys follow the same rule when
   `SESSION_MAX_DAYS` is above 0: a key stops working (401 `owner_signin_required`) once its owner has not signed in for that long,
   so a removed member's keys end with their sessions. With 0, as deployed, only **Revoke** ends them. A key can also be limited to
   chosen lists, which bounds what a leaked one can reach.
2. **Single-factor.** Sign-in is only as strong as the identity provider's policy; with a single factor (`one_factor` in Authelia), a stolen password
   is enough to reach lists from the internet. Require a second factor at the provider for this client once everyone
   has enrolled one. With `AUTH_MODE=local` there is no second factor.
3. **Rate limits are per person only.** Each signed-in person (their connection codes with them) may make 300
   writing requests at once and then 5 a second; past that the answer is 429, which the apps treat as "later". A
   flood of unfinished sign-ins drops the oldest instead of blocking new ones. There is no limit by address (behind
   the proxies a household can look like one), so unauthenticated floods are for your reverse proxy to stop. There
   are no quotas on how much one person stores (5000 changes per request, no cap on rows), and `/api/people` lists
   everyone who has signed in. Acceptable for a family. Brute force against tokens is infeasible (256 bits) and
   passwords are Authelia's to defend. API keys have their own limits per key and per person (docs/API.md); there is no
   throttle on wrong keys by address, a decision: the secrets cannot be guessed, and the address behind the proxies is unreliable.
4. **Sharing needs no consent.** An owner can add any signed-in person to a list; it
   simply appears for them. They can leave it.
5. **Cookie name.** `__Host-` prefixing would add a little defence against subdomain
   cookie injection; skipped because it needs HTTPS in development too.
6. **Not done here:** an automated dependency-vulnerability scan (`govulncheck`
   needed an unpinned download that was declined); `npm audit` is clean.
