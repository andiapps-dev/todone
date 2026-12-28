# Changelog

What changed between versions of ToDone, grouped by what it means for people using it rather than by commit.
The server, the web app, the phone app and the watch app share one version number (`internal/version`); a
test fails if they disagree. Dates are when the work was done. Each version is tagged in git; the earliest releases (before 1.0.0) were
grouped from the history after the fact.

## [1.37.0] — 2026-12-28 — Share links, a tidier menu, and better saving from Outlook

- **The list's ⋯ menu is shorter and tidier.** On a phone it now opens as a sheet from the bottom, and its first page fits without scrolling. Longer groups are pages of their own with **‹ Back**: **Share…** (people, and Share link), **Sort**, **Done tasks** (Check all, Uncheck all, Move done to bottom, Clear done) and **List settings** (categories, rename, appearance, pin, duplicate, Copy as text, List activity, archive, delete). On a computer it is the same list as a dropdown. Nothing was removed; "Copy list" is now **Copy as text** and the list's "Recent activity" is **List activity**.
- **Copy tasks as text.** Inside a task, ⋯ copies just what is under it (still to do, indented per level) under the task's name, like Copy as text does for a whole list.
- **Tidier details.** The Category button when selecting tasks on a phone is no longer cut to "Categ…"; nothing shows through below **Move… / Task actions…** in a task's details; choices you cannot change (as a helper or viewer) read as plain text and the star is not offered; menu items no longer wrap on a computer; **Keep on top** has a flag of its own and **Task actions…** a bolt, so neither looks like another action; the add bar inside a task says **Add subtask**; and Help now covers Share link and copying a list as text.
- **Inside a task, ⋯ has one Task actions… entry** that opens the same quick actions as pressing and holding, so dates, **Remind me…** and the rest are there too. The whole list's settings are under **List settings**.
- **Share a link to a list or a sublist.** ⋯ → **Share…** → **Share link** (inside a sublist it is on the menu's first page; or press and hold a task that has subtasks). On a phone it opens the share sheet; on a computer it copies the link. It gives nobody access: only people on the list can open it. On Android the link can open in the installed app; on iPhone it opens in Safari. Signing in from such a link now takes you to the page it points at.
- **A task's link is clickable when you are inside the task.** Open a task that has subtasks and its link now shows under its title (🔗 site name ↗), opening in a new tab. Before, the link was only the ↗ on its row in the list above, so once you were inside there was no way to reach it without opening Details.
- **The Chrome extension now saves an Outlook email properly.** On outlook.live.com, outlook.office.com and outlook.office365.com, the task is titled with the folder and the email's **subject**, like "Inbox: Invoice 42 is due" (it used to say "Mail - Your Name - Outlook"), the sender and time go in its notes, and the saved link **opens that email** from anywhere. Outlook's own address for an open email only works inside an Outlook that is already open; pasted into a new tab it lands on the inbox. Any other site is saved exactly as before. If you select some text on the page first, that still becomes the notes.
- **The extension no longer saves a page as just "reddit.com".** When a page's title is only the site's name, it uses the page's own main heading (a Reddit post's title), and failing that the words in the address ("Norovirus going around (r/newjersey)"), the same way a link shared from the phone already did. A page with a real title is saved as before.
- The extension keeps a Reddit post's own link (it could save just reddit.com), and an Outlook email's subject is no longer mistaken for the folder name ("Inbox: Inbox").
- **To get it,** download the extension again from your server (`/extension.zip`) and reload it in `chrome://extensions`; the popup says when a newer one is available. Tasks you saved earlier keep their old links.
- **A dev instance's extension wears the red tick** and is named "ToDone Dev: save this page", like the dev app, so it is never mistaken for the real one in the toolbar. It also downloads as `todone-extension-dev.zip` and unzips into `todone-extension-dev`, because Chrome tells an unpacked extension by its folder, and the two used to unzip into the same one, so installing the dev copy replaced the real one. (Only for a server run as the dev instance; `icons.sh` makes the red icons.)
- Nothing else changes on the server.

## [1.36.0] — 2026-12-24 — Recipes from Mealie

- **Import a recipe's ingredients from Mealie.** If your server is connected to a [Mealie](https://mealie.io), a list's **⋯ → Import…** now has two choices in one sheet: *Checklist or file* (as before) and *Recipe from Mealie*. Search by name, tap a recipe (with its picture), and its ingredients come up ticked; untick what you have, then **Import**. The recipe is added as one task that opens its page in Mealie, with the ingredients as its subtasks, and one **Undo** takes it all back. **Back** returns to the search and **Cancel** adds nothing. It goes into the list, or under the task you are inside.
- **Without Mealie nothing changes**: the menu still says **Import a checklist…**.
- **For people who run a server.** Set `MEALIE_URL` and `MEALIE_TOKEN` (both or neither; the token is a Mealie user's API token). ToDone only reads recipes, keeps the token on the server, and passes on the pictures itself. See the self-hosting guide.
- Not in this version: scaling by servings (none of the recipes tried had quantities Mealie had parsed, so there was nothing to scale), and sending anything back to Mealie.

## [1.35.1] — 2026-12-23 — The 1.35.0 release, built

- **Nothing changes in the app.** The 1.35.0 images were not built because the Go test run on GitHub measured 95.9% against the 96% coverage floor. 1.35.1 is the same app with more tests of what happens when the database fails part-way (the REST API, access keys, task history, list members, the Inbox tidy-up, and reminders for someone), so the floor is cleared with room to spare. Use 1.35.1; the 1.35.0 notes below describe it.

## [1.35.0] — 2026-12-23 — Reminders for the person a task is given to

- **Remind the person a task is given to.** On a shared list, when a task is given to someone else, the reminder popup asks **Remind: Me or <their name>**, and starts on them. A reminder for them is notified on their own devices, with their own quiet hours and time zone, and says who it is from ("from Sam · Family"). It is on their Reminders screen too. Nothing is asked on a task that is yours or nobody's, or if you can only look at the list; there the reminder simply goes with the task: yours until someone has it, theirs once the task is given to them, and back to you if it is taken back. To keep one yours whoever has the task, choose **Me** on a task that is someone else's.
- **It follows the task.** Give the task to someone else and the reminders made for the person who had it go to the person who has it now. If you take the task yourself they are yours; if nobody has it they come to you, so none is lost. A reminder you pinned to yourself with **Me** stays yours whoever has the task.
- **What each person sees.** The task's details mark a reminder you made for someone "→ Isha" and one pinned to you "Only you" (said only when the task is someone else's; nothing is tagged on your own or an unassigned task). The person it is for sees it "from Sam" and can move it to a time that suits them, mark it seen, snooze it or remove it; they cannot change who it is for or how it repeats. You see the new time, and "seen".
- **Reminders you already have.** The first time the server starts on this version it points each reminder that is still to fire (it repeats, follows a due date, or is in the future) on an open task given to someone else at that person, as if you had chosen them. They are told on their own devices, it says who it is from, and it follows the task from then on. One-off reminders that have already gone off, removed ones, ones on finished tasks, and ones you made on your own or an unassigned task are left alone; to keep a reminder yours on someone else's task, edit it and choose **Me**. A phone still on the previous version treats a reminder made for someone else as the setter's own until it updates.

## [1.34.0] — 2026-12-22 — Files on tasks

- **Attach files to a task.** A task's details have an **Attachments** section: add any file (up to 25 MB, five to a task), take a photo on a phone, or paste or drag a file onto the open task on a computer. Photos over 2560 pixels are made smaller when added (the original is not kept). A 📎 on the task's row shows it has files. Files you add with no signal wait on the device and upload when it is back.
- **A picture viewer.** Tapping a picture opens it with zoom, pan and a **Turn** button. The turn is saved and is the same for everyone on the list. PDFs open in the browser's viewer; other files download. Rename and remove are there too, with **Undo**.
- **Share to ToDone (Android).** Share a screenshot or file from any app and choose a new task or a task that is already there. Installed copies of the app need to be updated (or reinstalled) once for ToDone to appear in the share sheet. On an iPhone, use **Add file** in the app; the iPhone share sheet cannot send files to a web app.
- **History.** A task's History says who attached or removed a file, and its name.
- **Who can do what.** Viewers only look. Helpers add, rename and remove only their own files. Editors and owners manage all of them. Moving, copying or tidying a task keeps its files; emptying the Trash removes the stored files.
- **Opened files work offline.** They are kept on the device for 24 hours after you last open them (200 MB at most) and wiped when you sign out.
- **Scripts and the command line.** `todone attach`, `files`, `fetch` and `detach`, and four new API calls, do the same. The Users page shows how many files each person has added and how much room they take.
- **For people who run a server.** Files live in `ATTACHMENTS_DIR` (the `files` volume in Docker Compose, a volume claim in Kubernetes); `ATTACHMENT_MAX_MB`, `ATTACHMENT_MAX_PER_TASK` and `ATTACHMENTS=off` change or switch it off. Back that folder up with the database. Without a usable folder the feature is simply off. See the self-hosting guide.

## [1.33.0] — 2026-12-21 — Repeating tasks can end

- **A repeating task can now end.** A repeat used to go on for ever, so "every day for the next 3 days" meant remembering to delete the task afterwards. A repeating task now has an **Until** date in its details (pick it in the calendar; **Never ends** clears it). Ticking it when its next date would fall after that day finishes the task for good, and the day itself still counts. A count such as "for 3 weeks" is the same thing: pick the date it ends. On its last turn the list row says "last one" and the message says it will not repeat again; on every other turn nothing changes. Turning the repeat off removes the end date, and moving the task to another list keeps it. The API reads and writes it as `repeatUntil`. Tasks that already repeat have no end date and carry on as before.
- **A repeating task's checkbox no longer stays ticked.** Ticking a repeating task moves it to its next date and leaves it open, but the box stayed ticked on screen, so it looked finished while the list still said "1 left". The box now clears, and the message says when the next one is due.
- **Sign-in and saving say what actually went wrong.** A refused sign-in or save used to show a generic message; it now says the reason, such as too many attempts or a server problem, with a link back to sign in.

## [1.32.7] — 2026-12-21 — Three fixes to the accounts ToDone keeps itself

For servers that keep their own accounts (`AUTH_MODE=local`); nothing changes for servers that sign in through an identity provider.

- **Passwords are measured in characters, not bytes.** The 10 to 200 character limits were applied to bytes, so four Chinese characters counted as long enough, and a long passphrase in Greek, Cyrillic or Chinese was refused well before 200 characters. Ten characters is now ten characters in any language, and a long passphrase in any script works for setting a password, signing in, and typing the current one. Passwords already set are unaffected.
- **A blocked person no longer gets a sign-in link.** A blocked person could not use one anyway, so asking for it only led to an "expired link" page that looked like a fault, and the Users page still offered the button. The button is hidden for blocked people, the server says to unblock them first, and blocking someone now cancels any link given out earlier, so an old link does not start working again when they are unblocked (send a new one).
- **A taken `ADMIN_USER` no longer makes the server restart for ever.** When a server that used an identity provider is switched to local accounts, `ADMIN_USER` (or the default name `admin`) can already belong to someone who signed in through the provider. The server used to stop on every start with "that username is taken". It now stays up, and says in its log to set `ADMIN_USER` to a different name; that person is not made an admin.

## [1.32.6] — 2026-12-21 — Checks that catch more before a release

Nothing changes in the server or the web app.

- **The test tools were updated for a security advisory.** A newly published weakness in a library used only to run the web tests (`jsdom`, through `parse5`) made the security check fail. It is not part of ToDone itself, and the shipped server and app were never affected; the library is now on a fixed version.
- **More of the release checks run before anything is pushed.** The vulnerability checks, the previous release's web app against the new server, an upgrade from the previous release's data, and a run with the tests in random order can now all be run locally (`./check.sh --ci-like`), so problems show up before a release is tagged rather than after. See docs/TESTING.md.

## [1.32.5] — 2026-12-21 — A repeat can no longer run off the end of the calendar

- **A repeat can no longer run off the end of the calendar.** A task due 9999-12-31 that repeated daily was given the next due date "10000-01-01", which nothing could read. The repeat now simply ends. Found by the new fuzz tests, which feed the date, repeat and voice parsers arbitrary text.

Everything else in this release is how ToDone is tested, and changes nothing for people using it. Each release is now checked against the data of older installs (backed up, restored and upgraded), against the previous release's web app talking to the new server, with fuzzing, with the tests in random order, with the scripts and workflows linted, and with the sign-in code mutation-tested every week; see docs/TESTING.md. Running the tests in random order also fixed two tests that only passed because of the one before them.

## [1.32.4] — 2026-12-21 — Not released

Tagged, but its automated checks failed on two of the new test jobs, so nothing was published for it (no image, no apps). Everything in it is in 1.32.5.

## [1.32.3] — 2026-12-21 — Proof of where the image and apps came from

Nothing changes in the server or the web app.

- **Each release's image and APKs come with a signed build record.** The Docker image carries its build provenance and a list of what is inside it (an SBOM), and GitHub holds a signed attestation for the image and for each APK: `gh attestation verify oci://ghcr.io/andiapps-dev/todone:<version> --repo andiapps-dev/todone`.
- **A steadier test suite.** Tests that run against a real server no longer share test users, which made a few of them fail now and then.

## [1.32.2] — 2026-12-20 — Android and Wear OS apps on each release

Nothing changes in the server or the web app.

- **The phone and watch apps are built and attached to every release.** Each release page has `todone-<version>.apk` and `todone-wear-<version>.apk` with a `SHA256SUMS` file, built from the tagged source with their unit tests run first. They are signed with the project's key, so one release installs over the one before; an APK you build yourself has its own key and cannot update them.

## [1.32.1] — 2026-12-20 — Security fixes, and a page called Users

- **The page is now called Users** (it was People & use), so it is not confused with the People sheet that shows who a list is shared with.
- **The sign-in groups are settings.** With `AUTH_MODE=oidc`, `ACCESS_GROUP` and `ADMIN_GROUP` name the groups whose members may sign in and administer. The defaults are now `todone` and `todone-admin` (they were our own `App-ToDone` names, which our deployment now sets explicitly). The self-hosting guide describes signing in through an OIDC provider, and the docs no longer name a particular directory.
- **Blocking cannot leave a server without an admin.** With local accounts, blocking the last administrator who is not blocked is refused, even when two admins block each other at the same moment.
- **Built with Go 1.27.5.** Six security fixes in Go's own web server and JSON code (`net/http`, `mime/multipart`, `encoding/json`) reach ToDone; the minimum Go version is now 1.27.5, so a build can no longer pick up the old one.
- **The "not allowed" sign-in message** no longer names a particular identity provider.
- **Dependency update.** `golang.org/x/crypto` is now 0.62.0. The 13 security notices GitHub raised against it are all in its SSH code, which ToDone does not use (it only uses the password-hashing part), but the notices are cleared.

## [1.32.0] — 2026-12-20 — A simpler first start, and a tidier People page

The first two are for servers using `AUTH_MODE=local`; blocking works everywhere.

- **Sign in the first time without digging in the logs.** `./setup.sh` now makes a password for the first administrator and prints it, along with the username (`admin`). It is also in `.env`, and only used the first time the server starts.
- **Run it without cloning.** The README and self-hosting guide now fetch the three files you need (the compose file, `.env.example` and `setup.sh`), since the app itself is the published image.
- **Users: change a person's name, and block or unblock them.** An admin can change the name shown for anyone with a local account (up to 60 characters; empty goes back to the username). Block signs someone out everywhere and stops them signing in, and keeps their lists; Unblock lets them back. You cannot block yourself.
- **Users is tidier.** Each person's buttons now sit along the bottom of their card, in matching columns.

## [1.31.5] — 2026-12-20 — The first version with the new screenshots

Nothing changes in the app. Release plumbing only.

- **1.31.4 did not build its image** because one of its test tools was not formatted the way GitHub's checks require. That is fixed, and the same check now runs before a release, so this version carries everything 1.31.4 described.

## [1.31.4] — 2026-12-20 — New screenshots

Nothing changes in the app. Documentation only.

- **The README screenshots show made-up data.** There are new light, dark, category, shared-list, reminder and desktop views, and `./docshots.sh <dir>` makes them again. Example names in the tests and tools are neutral.

## [1.31.3] — 2026-12-20 — Sturdier sign-in for servers with their own accounts

For servers using `AUTH_MODE=local`. Nothing changes for servers that sign in through an identity provider, except where noted.

- **Guessing passwords is harder, and locking someone out is too.** Sign-in tries are now counted before the password is checked, so a burst sent all at once can no longer slip past the limit, and only a few passwords are checked at a time so a flood cannot use up the server's memory. The limit is 8 tries for one name from one place, with a ceiling of 40 for the name from anywhere. A person who signed in properly from a place in the last 30 days is not held by the ceiling, so strangers guessing at an account cannot lock its owner out from home. The server warns in its log if it sees `X-Forwarded-For` while `TRUST_PROXY` is off.
- **A new password ends everything the old one made.** Changing or resetting a password now also ends the person's access keys and connection codes (the key history says why), not just their sessions. You will need to reconnect the Android app and the browser extension afterwards.
- **Open signup does not publish the list of accounts.** With `ALLOW_SIGNUP=true`, sharing a list finds a person only when you type their whole username.
- **Password fields in Settings** are big enough to tap on a phone.

## [1.31.2] — 2026-12-20 — The Docker image gets published

Nothing changes in the app. Release plumbing only.

- **The Docker image can now be published.** One browser test that fails now and then on GitHub's slow shared machines is retried up to twice there, so one slow page no longer blocks the release build. It is the first version whose image is published to `ghcr.io/andiapps-dev/todone`.
- **No more version-bump pull requests** from Dependabot on this repository. It is published from a private source, so those changes are made there; security alerts and security updates stay on.

## [1.31.1] — 2026-12-20 — The published repository builds

Found by the first run of the public repository's checks. Nothing changes for a server that is already running.

- **The Docker image can be built from the public repository.** The `Dockerfile` was left out of the published files, so `docker compose up` from a clone failed at the build step. It is there now.
- **Security fixes in a library the OpenID Connect sign-in uses** (go-jose, 3 reported denial-of-service problems in parsing sign-in tokens), updated to a fixed version. Servers using `AUTH_MODE=local` never ran that code.
- **Password fields in Settings are big enough to tap** on a phone (they were 28 pixels tall; the rest of the app uses 44).

## [1.31.0] — 2026-12-20 — Run your own ToDone: local accounts and one-command self-hosting

The first release published as open source (MIT). Nothing changes for an existing server: `AUTH_MODE` defaults to `oidc`, as before.

- **Accounts ToDone keeps itself.** Set `AUTH_MODE=local` and people sign in with a username and password instead of an identity provider. Passwords are stored with argon2id, 10 to 200 characters; sign-in is throttled per name and per address, and a wrong password, an unknown name and an account with no password yet all get the same answer.
- **First run.** With no admin yet, ToDone creates `ADMIN_USER` (default `admin`) with `ADMIN_PASSWORD`, or writes a one-time setup link to the log. Setup is offered again at every start until an admin has a password.
- **Adding people.** Admins add people on **People & use** and hand over a one-time link, valid for 7 days, to choose a password. The same button resets a forgotten one. `ALLOW_SIGNUP=true` lets strangers register as ordinary members. Admins can make or remove other admins; the last admin cannot be removed.
- **Password section in Settings** (local mode). Changing a password signs the person out everywhere else.
- **Self-hosting with docker compose.** `./setup.sh` writes a `.env` with a random database password, then `docker compose up -d` starts ToDone and its own Postgres, bound to `127.0.0.1:8110`. Web Push keys are made on first start and kept in the database (`VAPID_AUTO`). [docs/SELF-HOSTING.md](docs/SELF-HOSTING.md) has reverse-proxy examples (Caddy, nginx, Traefik), backup and upgrade.
- **Fixed in the browser's own forms:** the sign-in and link forms are no longer refused by Safari and Chrome (a `no-referrer` policy made them send `Origin: null`), and inputs no longer make iPhone Safari zoom in.
- **Documentation for a public repo:** README with screenshots, a user guide, install notes for the apps and extension, and a docs index.

## [1.30.1] — 2026-12-19 — The old icons are back, and an Inbox for everyone

- **Today, Upcoming, Important and Inbox look as they did before 1.30.** The emoji icons are back on the home tiles and in the desktop sidebar (with Search, Reminders, Settings and Help), and the tile layout is unchanged. The line icons from 1.30.0 are gone; **What's new** keeps its own sparkle icon.
- **Everyone has an Inbox.** It used to appear only after the first thing was saved to it. New accounts get one when they first sign in, and people who had none were given one once, at this update. If you delete your Inbox it stays deleted.
- **Install ToDone is the first thing on This device** in Settings.
- **The sidebar's Completed group** shows its count only while it is folded, like Shortcuts and the other groups.

## [1.30.0] — 2026-12-18 — Interface polish, and 10 access keys

- **Up to 10 access keys** (it was 5).
- **Install ToDone** moved to the **This device** tab, with the other things about this phone or computer.
- **Line icons instead of emoji** in the sidebar and on the home cards (Today, Upcoming, Important, Search, Reminders, Settings, Help), in colour. **What's new** has its own sparkle icon instead of the Important star.
- **"Press and hold…" hint is calmer.** It sits on one line with **Got it**, shows at most three times, and is not repeated inside a task.
- **Inside a task**, the list's name is a single quiet line and a very long task name is set smaller, so the page is not mostly header.
- **Task details**: **Move…**, **Task actions…** and the bin stay on screen while you scroll.
- **Date shortcuts** highlight one choice only (Tomorrow and This weekend no longer both light up on a Saturday).
- **Access keys on a phone**: Rename, Replace secret and Revoke sit under the key's details instead of squeezing them.
- **Selecting tasks**: the bar's buttons fit on a narrow phone (**Important** is now **Star**), and a long label is cut with … instead of overflowing.
- **Reminders that are due now** are shown in the accent colour; red stays for overdue.
- **Empty pages say more**: Trash no longer says "30 days" twice, Search suggests what to try, and Help starts with a short "Start here".
- **Very long names** (lists, tasks, links with no spaces) are checked on phone and desktop screenshots and by tests.

## [1.29.0] — 2026-12-18 — Tidier settings, and what's new

- **Settings are in tabs.** **You**, **This device** and **Apps** replace one long page. **Install ToDone** moved from the
  account menu into Settings (the **Apps** tab).
- **What's new.** The account menu has a **What's new** page that shows these release notes.
- **Administrators are confirmed automatically.** If it has been a while since you signed in, opening **People & use**
  re-checks your admin group through the sign-in service and brings you back, instead of asking you to sign out and in.

## [1.28.0] — 2026-12-18 — The API, in full

- **API keys can be limited to chosen lists.** When you make a key, choose "Only the lists I choose": it cannot see or
  change anything else. Keys can be renamed, and **Replace secret** gives a key a new secret and ends the old one at once.
- **More of the API.** Tasks across every list, a list's members, creating and editing categories, the Trash with restoring
  a task or list, and `todone trash` / `todone restore` for the command-line tool.
- **Safer retrying.** Using the same `Idempotency-Key` for a different request is now refused instead of answered with the
  first one's result. Every answer says how much allowance is left (`RateLimit-*`), and the API's compatibility promise
  is written down.
- **Keys follow their owner.** If the server is set to require signing in again after a number of days
  (`SESSION_MAX_DAYS`), a person's keys pause when they have been away that long, and work again when they sign in.

## [1.27.0] — 2026-12-17 — A picture of you, and an update that applies itself

- **Choose a picture for yourself.** In **Settings**, **Your picture** lets you pick a photo. It is cut to a circle and
  shown in the round button at the top right, on all your devices. Only you see it; shared lists still show initials.
  Without one, you still see your initial.
- **"People & use" stays in the menu for administrators.** If it has been a while since you signed in, the page asks
  you to sign in again instead of the item disappearing.
- **A new version applies itself.** When ToDone has been updated while it is open, the "ToDone has been updated" message
  says it is reloading and does so after a few seconds, instead of waiting for a tap. If you have words typed into a box,
  it waits until you have finished.

## [1.26.0] — 2026-12-16 — A task's history, and a tidier screen

- **See everything that happened to a task.** **History**, at the bottom of a task's details, lists who created,
  renamed, ticked, assigned, moved or deleted it and who changed its date or notes, with when and what it was before.
  It starts from this release: earlier changes were never kept. Reminders you add, change or remove are there too,
  seen only by you.
- **Subtasks and moves are included.** A task's History also shows subtasks added, ticked, deleted or moved in and out
  under it, and where the task itself was moved from and to.
- It comes from the server when you open it, so it needs a connection, and says so when there is none. It loads by
  itself when you're back.
- History is kept for a year, and goes when the task is emptied from the Trash.
- **Long task names have room on a phone.** The link button and **Category** sit under the name instead of squeezing
  it into a narrow column.
- **Every screen has search, reminders and the sync dot** at the top, in the same order.
- **On a computer, dialogs open in the middle** of the screen rather than rising from the bottom as on a phone.
- **"Today" moves on at midnight** when ToDone has been left open, without a reload.
- **Fixed:** rows squashed into each other in a long **Move…** list; long list names cut off without "…" in the
  sidebar; details showing through behind the ✕; the "Reminder set" message covering a button or a popup's title; a
  filter being blamed in **Recent activity** when nobody else had done anything.
- **Clearer words and buttons:** removing a person or a reminder shows a trash can; the typed-date preview's ✕ is now
  **Keep as typed**; the reminder popup says **‹ Back**; "Tomorrow 9 AM" is now **Tomorrow morning**.

## [1.25.0] — 2026-12-15 — Say when in more ways, and reminders in a popup

- **Say when in more ways.** Typing or dictating a task now understands **next week**, **next month**, **this weekend**,
  **in 3 months**, parts of the day (**tomorrow morning**, **Friday evening**, or **evening at 7**), **on the 1st**,
  dates with a year (**3 Dec 2027**), **every other Tuesday**, several weekdays without "every" (**Mon, Wed, Fri**) and
  a leading **remind me to…** (which is dropped from the title). The server works out the date, so typing, dictating
  and the phone all agree. When a phrase needs a guess (next week means the coming Monday, a morning with no time
  means 9:00 AM), the preview says what was assumed, and a dictated task gets a "To review" note. Short forms such as
  "tmrw" or "eow" are deliberately not understood, and things that only look like dates ("buy 2 may flowers", "first
  Monday of the month") are left as written. The Help page lists examples.
- **Reminders and dates open in a popup.** A task no longer grows a calendar inside itself. **+ Add reminder** opens a
  small popup with one-tap times (in 1 hour, this evening, tomorrow 9 AM, this weekend, next week, on the due day);
  **Pick date & time…** shows the calendar there, with 9, 12, 3 and 6 o'clock as one tap and **Other…** for anything
  else. **Remind me…** in the press-and-hold menu, changing a reminder, and **Pick date…** for a due date work the same
  way. The "in 5 minutes", "in 30 minutes", "in 1 day" and "in 1 week" shortcuts are gone.
- **Removing a reminder or a task's link is a trash can**, not an ✕, so it can't be mistaken for Close.

## [1.24.0] — 2026-12-15 — Pick dates and times the same way everywhere

- **ToDone has its own date and time picker.** The one your phone draws was hard to read on Android (the chosen day
  was dark, and you couldn't tell whether AM or PM was selected), so ToDone now shows its own calendar and time
  buttons, with the chosen day, hour, minute and AM/PM filled in solid. It is the same everywhere: due dates, reminders,
  the morning summary time and quiet hours. A 24-hour clock gets 24-hour buttons, a time that has already passed is
  refused, and nothing is saved until you press the button, which says exactly what it will set.
- **Easier reminders.** One-tap times (in 1 hour, this evening, tomorrow 9 AM), "On the due day" is greyed out with the
  reason when a task has no due date, and tapping a reminder changes it. Adding or changing one says what was set, with
  Undo, and the same time is never added twice to one task. **Remind me…** is also in a task's press-and-hold menu.
  The picker scrolls itself into view instead of opening below the screen.
- **Easier to press on a phone.** Check circles, the › and star on a task, the sync dot, the account button, small
  buttons and text links now have at least a 44-pixel area to tap, without changing how they look.
- **A slimmer install banner**, and the "press and hold a task" tip goes away for good once you have opened a task's
  quick actions.
- **Lists screen and sidebar.** Inbox is now last. Shortcuts and Lists can be folded, and the sidebar's COMPLETED
  section really collapses. Pressing **/** reliably puts the cursor in the search box.
- **Fixed:** the red used for overdue dates was just below the contrast accessibility asks for, and Today's overdue
  rows could not be matched by a voice command that says what they show (for example "Yesterday").
- Behind the scenes: the browser tests now also run as Android Chrome and desktop Chrome, and check tap sizes.

## [1.23.0] — 2026-12-12 — Easier category colours and ordering

- **Pick a category's colour from a popup.** Tap the dot beside a category to open a small panel of the same colours
  lists use, instead of cycling through them one tap at a time.
- **Reorder categories by dragging.** Each category has a ⠿ handle to drag it (or use the Up and Down arrow keys on
  it), replacing the little up and down buttons.
- **"No category" can go anywhere.** It is now a row you can drag among your categories, so it can sit above, between
  or below them, even when a list has only one category. Where it sits is your own choice and doesn't change it for
  anyone else on the list.
- **Easier to use on a phone.** The drag handles are larger and darker, the colour popup is a tidy 3×3 grid that opens
  upward when it would run off the screen, and "No category" is labelled so it's clear what it is. The sheet's
  introduction is shorter.
- **Gentler Delete.** The button says just "Delete", and how many tasks a category holds is shown beside its name.

## [1.22.0] — 2026-12-11 — Reminders that keep asking until it's done

- **Reminders keep asking until the task is done.** If a reminder goes out and you don't tick the task off, ToDone
  sends it again an hour later, and up to 3 more times (never for more than a day). The repeat replaces the earlier
  notification and makes a sound again, so it doesn't pile up. It stops the moment you tick the task off, press Done
  or Snooze on the notification, or acknowledge the reminder in the app. Quiet hours hold a repeat until they end.
- **On by default, and yours to change.** Settings → Your day has **Keep reminding me until it's done**, with a choice of
  every 30 minutes, 1, 2 or 4 hours. It only repeats reminders that go out from now on; nothing already sent is
  repeated.
- A repeating reminder (daily, weekly…) repeats about the occurrence that just went out; the next day's occurrence
  starts its own set of repeats.

## [1.21.2] — 2026-12-10 — Database blips no longer drop queued changes

- **Fixed:** if the database hiccupped at the wrong moment while your phone was syncing, the server could tell the
  phone a change was "refused", and the phone would throw that change away. Now the sync simply fails and the phone
  tries again, so nothing you typed is lost.
- Behind the scenes: test coverage is up to 96% for both the server and the web app.

## [1.21.1] — 2026-12-10 — Category chip fix and #tag suggestions

- **Typing `#` suggests your categories.** In the add box, `#` (or the start of a name after it) shows the matching
  categories above the box; tap one to finish the tag.
- **Fixed:** while showing "No category", filing the last uncategorised task left an empty list with nothing
  highlighted. It now goes back to showing everything.

## [1.21.0] — 2026-12-10 — Category chips, #tags and spoken categories

- **Show one category at a time.** A list with categories has a row of chips above it: **All**, **No category** (when
  something has none) and each category with how many tasks are left in it. Tap one to see only that category, tap it
  again (or **All**) to come back. A brand-new empty category shows as a chip with 0, so you can see it exists. While
  a category is shown, what you add goes into it, and dragging to reorder is off (it would only reorder part of the list).
  The choice is for this visit only.
- **`#category` in the add box.** Type `read the plan #look at later` and the task is added as "read the plan" in that
  category; the box says "Goes in “Look at later”" as you type. The name has to match one of the list's categories
  exactly (case and spaces don't matter); anything else, like `#5`, stays in the title.
- **Say the category.** "Add the bike plan to look at later" files it in your Inbox under that category. A list or task
  of that name still wins; a close-but-not-exact name is used but flagged for review, and one that matches nothing
  goes to review as before.
- The task's Category picker says "Category" instead of repeating the task's title.

## [1.20.1] — 2026-12-10 — Save to a category

- **The Inbox is a card at the top**, beside Today, Upcoming and Important (and first in the sidebar on a wide screen),
  with how many tasks are left in it. It opens your Inbox and is no longer repeated among your lists. The card is
  shown when you have a list you own named Inbox; two by two on a phone, four across on a wider screen.
- **Saving a link can file it in a category.** The Chrome extension (now 1.2.0: update it as usual) has a **Category**
  choice under "Save to" when the list has categories. It starts in **Look at later** the first time, then wherever
  you last saved to that list; "No category" is remembered too. Saving straight to your default list uses the same
  choice and says which category it went into. The phone's share sheet files what you share in the list's **Look at
  later** category when it has one. This was missing after the Inbox change, which made Look at later a category.
- **Voice no longer brings back "Needs review".** When voice isn't sure about something, its "Review: …" note now goes
  in your **Inbox** under **To review** (made if missing), instead of re-creating the list that the Inbox change
  folded away. A "Needs review" list you still have (for example one shared with someone) is still used. Spoken
  messages, Help and the apps say "Inbox · To review".
- For apps and scripts using the capture API: `GET /api/capture/targets` now lists each list's categories, and
  `POST /api/capture` takes an optional `categoryId` (a category of that list). One that is gone or belongs to
  another list is ignored and the link is still saved; the reply says which category it went into.

## [1.20.0] — 2026-12-09 — Categories

- **Categories:** a list can have its own named, coloured categories (Produce, Dairy, ...). Give a task one from
  its hold menu (**Category…**), the grey **Category** button on a task that has none, or the **Category** button
  while picking several. The list then shows a section per category, with what has none first; tap a heading to
  collapse it. **Group by category** in the ⋯ menu turns that off for you (each task then shows its category as a
  label); **Categories…** manages them (rename, recolour, delete, add). Up to 30 per list; each list has its own.
- **Categories can be reordered** in the Categories sheet (▲▼ on each); the sections follow that order.
- A task's details have a **Category** field too, and **Select all** skips what is hidden in a collapsed section.
- Moving a task to another list keeps its category only if that list has one of the same name, and says so when
  it does not. Duplicating a list copies its categories. Deleting a category leaves its tasks with none, and
  Undo puts it back with them. Helpers and viewers cannot change categories.
- **One Inbox:** when the server starts on this version it folds everyone's own **Look at later** and **Needs review**
  lists (not shared with anyone) into their **Inbox** (made if missing), once, for everybody. Their tasks keep their
  subtasks and reminders and get the category **Look at later** or **To review**; Inbox's own tasks are left as they
  are, and the emptied lists go to the Trash. Every Inbox gets those two categories. If saved links (the Chrome
  extension and the phone's share sheet) went to one of those lists, they now go to the Inbox. It does not depend on
  any device, and every device downloads everything again the first time it opens after the update.
- Lists without categories look exactly as before. Older apps ignore categories. Nothing existing is changed.

## [1.19.0] — 2026-12-01 — Keep on top

- **Keep on top:** hold any open task or subtask above the others in its list, several at once, for everyone who
  shares it. Drag to order them; new tasks go below. An icon marks them.
- **The list's ⋯ menu and the account menu have icons,** the same ones each action has elsewhere.

## [1.18.3] — 2026-12-01 — Easier to read, and tested in Safari

- **Easier to read in light mode:** the green and the grey are a shade darker, including on the sign-in page and in
  the browser extension.
- **The list's ⋯ menu works properly with screen readers:** "Sort" and "List options" open as menu items.
- **Voice control can press "Date", "Not important" and "ToDone"** by the words on them.
- Releases are now also tested in Safari's engine, with automatic accessibility checks.

## [1.18.2] — 2026-11-30 — Select tasks in the list menu

- **"Select several" is now "Select tasks", and it is in the list's ⋯ menu too,** not only on a single task.
- **"Select all" picks only what is showing.** In a list with done tasks hidden, it used to pick those as well.
- **The x key no longer ticks a task that still has open subtasks** on a list page, matching the other pages.
- **"Uncheck all" under a finished task reopens it** and the tasks above it.

## [1.18.1] — 2026-11-30 — Parents finish when nothing is left under them

- **A task is now finished when you delete or move away its last open subtask,** or use "Check all" under it. Before,
  it stayed open with a full ring that could not be ticked. The message says so, and Undo reverses both.
- **A task that is open with everything under it done has a checkbox,** so tasks already stuck this way can be ticked.

## [1.18.0] — 2026-11-30 — Small gaps closed

- **ToDone says when it can't save on your device,** and the installed app asks the browser not to clear its copy.
- **The Trash keeps things its full 30 days** even when the deleting device's clock is wrong.
- **Signing out also removes sentences still waiting to be sent,** and warns you about them first.
- **The Tab key stays inside an open panel.**
- **A damaged copy on a device can be reset** from the error screen, instead of only reloading.
- Tidying: bad addresses answer "not found", unknown time zones and absurdly long values are refused.

## [1.17.0] — 2026-11-30 — Access that ends, nothing lost without saying

- **Changes that can't be saved are shown to you** instead of vanishing: what you were doing, why, and your text to
  copy. They stay until you dismiss them.
- **If you use the app, you stay signed in.** The once-a-year sign-in is gone; a sign-in not used for 60 days ends.
- **A connection code that isn't used for 90 days stops working** (browser extension, phone and watch apps).
- **A runaway app or a stolen password can't flood the server,** and a flood of sign-in attempts no longer stops
  anyone else signing in. "Busy, try later" never throws away what you typed or said.
- **Built with Go 1.27.4,** which fixes known weaknesses in the web server part of Go's own library.

## [1.16.1] — 2026-11-29 — Reminders and two windows, made dependable

- **A reminder with an impossible time can no longer stop everyone's reminders.** The server and the app refuse such
  times, and one already stored is skipped. A problem with reminders no longer stops the daily summary.
- **Notifications are no longer dropped by a short outage.** A send that fails is tried again, further apart each time
  (at most every 15 minutes), until it gets through or the reminder is a week old (a day for a repeating one).
- **Using two windows or tabs no longer loses changes.** Each shows what the other saved, and what either added offline
  is sent.
- **Monitoring can tell when reminders stop**, through a new readiness check (`/readyz`).

## [1.16.0] — 2026-11-26 — Move starts where you are

- **Move starts where the task is.** It opens on the list the task is in, scrolled to it, with the task and its current
  parent marked: tap the new home. "Top of this list" stays above, one tap away, and the other lists are under "Change
  list". Moving several picked tasks uses the same screen, and asks which list only when they come from more than one.
- **Moving a task to the top** now also works for one already at the top level: it goes first.
- **The Move box is wider on a computer.** It was as narrow as the menu it opened from.
- **Deleting a task says the same thing everywhere:** its name, and how many subtasks went with it.
- **A task's menu shows a date of your own on its button,** as the details do, instead of just "Pick date…".
- **The dev copy shows on every screen:** a thin red line across the top, however far you scroll, and a red status bar
  where the phone allows it. The real one is unchanged.

## [1.15.0] — 2026-11-26 — One task row everywhere

- **Tasks look the same everywhere.** Today, Upcoming, Important, Search and Reminders show the same row as a list:
  the ring for subtasks, labels and the star, with the list it is in underneath.
- **Reminders are tasks.** Tick them to finish them (with Undo) instead of a "Done" button. A task with open subtasks
  shows its ring, so it cannot be finished by accident.
- **Pick any date** from the press-and-hold menu, when changing several tasks, and when rescheduling overdue ones.
- **Select several** on Today, Upcoming, Important and Search, not only in a list.
- **Easier to get around.** Search and the bell are on more pages. On a computer the side bar also has Search,
  Reminders, Settings and Help.
- **On a computer,** details open beside Today, Search and the other pages instead of jumping to the list; close them
  with ✕ or Escape. The task menu opens next to the row, and the list's keyboard shortcuts work on Today, Upcoming,
  Important and Search.
- **Small things:** multi-select says "Important" instead of "Star"; a one-time tip about pressing and holding on touch
  screens; tapping the sync dot says what it means.

## [1.14.0] — 2026-11-25 — Sort follows you, and a quieter watch

- **How you sort a list now follows you** to all your devices. Others on a shared list keep their own, and "My order"
  (dragging) is still shared by everyone. Sorts you had already chosen carry over; if two of your devices differed, the
  first to update wins.
- **The watch app closes itself** a moment after adding: sooner for a plain add, a little longer when it wants you to
  check Needs review or has only saved it. It stays open when nothing was added, so you can try again.
- **Fixed: a long shortcut pushed the others off the screen.** The cards on the home page now sit side by side at the
  same width, and long names wrap.
- **No sound switch on the watch.** "Sound off" sat under "Add task" and read like an answer. The watch only buzzes.

## [1.13.0] — 2026-11-25 — Hear how it went, shortcuts, and finishing lists

- **Hear and feel how a voice add went.** Added, check Needs review, saved to send later and not added each have their
  own mark, buzz and sound, on the watch, the phone voice app and the web mic. Web sounds can be switched off in
  Settings; the watch's sound is off until you switch it on. The watch also buzzes for the first time: the app never had
  permission to. The watch and phone apps need updating.
- **Shortcuts.** Press and hold a task and choose "Pin as shortcut": it appears on the home screen, and at the left on a
  computer, with how much is left. Yours alone, and on all your devices.
- **Finished with a list?** When everything is ticked it offers "Start again" or "Archive list". On a computer, finished
  lists now fold away under "Completed" at the left, as they do on the home page.
- **Duplicate a list** from its "⋯" menu: the same things, unticked, without dates, reminders or who they were given to.
- **Fixed: "Done" on a reminder notification ticked only that one task.** A repeating task was finished instead of
  moving to its next date, subtasks stayed open and a parent was not finished. It now does what ticking in the app does.
  Repeating tasks already finished this way stay finished: untick them to bring them back.
- **Fixed: on a computer, details panels stacked up.** Clicking through tasks left each one to be closed in turn; the one
  panel now shows the task last clicked.

## [1.12.0] — 2026-11-25 — Quicker editing, and choose where new tasks go

- **Choose where new tasks go: top or bottom.** They go on top unless you change it, with the button in the add box
  where the "＋" was; the round button's arrow follows. The choice is yours for each list: it covers that list's subtasks
  too, is the same on all your devices, and doesn't change anyone else's on a shared list. What you type, paste, add with
  "Add several…" or say (watch, phone or the mic) follows it, and a spoken confirmation says "to the bottom of …".
  Imports, moves, shared links and "Needs review" notes always go on top, and the button is not shown while a list is
  sorted. This also ends a mismatch: typed subtasks used to go to the bottom while spoken ones went to the top. Nothing
  already in your lists is reordered.
- **Every task has a "›".** It opens the task's page, and on a task with nothing under it yet the cursor is already in
  the add box, ready for the first subtask. The "Subtasks" row in the details now shows only when there are some.
- **Editing a task takes one tap.** Tapping a task with nothing under it opens its details, from its list and from
  Today, Search and Reminders alike; on a phone the cursor is already in its name. A task with subtasks still opens its
  page.
- **A long task name is shown whole in the details**, wrapping onto more lines instead of running off the end.
- **Task actions are where you look for them.** On a task's page the "⋯" menu now lists them directly (done,
  important, move, duplicate, delete), then its subtasks, with the list's own items under "List options". In the
  details, "More…" is now "Task actions…" and no longer offers to open the details you are in.
- **Connected apps stand out in Settings**: their own section with what they are for and a button to set one up.
- **Fixed: tapping a reminder takes you to the task.** It opened only the list the task was in. Reminders already sent
  keep the old link.
- **Fixed: the add box could vanish off the screen on an iPhone** until the app was closed. It is now lifted above the
  keyboard only while something is being typed, and never by more than a keyboard could take.

## [1.11.0] — 2026-11-25 — Help, recent activity across lists, and a tidier app

- **There is a Help page**, in the account menu: short directions for adding tasks (typed and by voice, with examples),
  working with tasks, sharing a list and what each role can do, Today and Me, reminders, saving links, and the keyboard
  shortcuts. Topics open one at a time.
- **Recent activity now covers all your lists, and is easier to read.** It is in the account menu for every list, and
  as before in a list's menu for that one; it is now a page rather than a pop-up. It is grouped by day and starts with
  what everyone else did. A Filters button narrows it by who, which list, what kind of change and when, and a box
  filters by task name. Three or more alike in a row ("Kim added 8 tasks") fold into one line that opens when tapped.
  It now also says when a task was given to someone, and ticking a repeating task reads as completed rather than as a
  date change. It is still not a full history: it shows the latest change to each part of a task.
- **A list's name is no longer cut off on a phone.** It has its own line, full width, under the buttons, and wraps
  onto more lines if it needs to. Inside a task it is small, and the task's name is the heading.
- **A tidy-up of the screens.**
  - The list menu shows "Sort" as one item that opens its choices.
  - The account menu is shorter: "Save links & connect apps" is reached from Settings, and "Sync now" is under
    Settings, This device.
  - Settings says when this device will not receive the notifications switched on above.
  - Tick boxes use the app's colour, the connection code name box looks like a box, the connect page is shorter, and
    an empty page no longer says "0 tasks" as well.
  - On a computer, "ToDone" is no longer shown a second time beside the sidebar.

## [1.10.0] — 2026-11-24 — A Settings screen, and Me means only yours

- **"Me" now shows only what is yours.** On Today, Upcoming, Important and inside a shared list, it shows tasks
  assigned to you, plus everything on lists only you use (those cannot be assigned, and nobody else could be doing
  them). Before, it also showed every unassigned task on shared lists, including other people's. If a chore is really
  someone's, assign it to them; unassigned ones show under Everyone.
  - The Everyone / Me choice now appears on every shared list, and on those pages whenever something is not yours.
  - A task added inside a shared list while Me or a person's name is showing is assigned to you or to them, so it does
    not disappear as you add it (this does not apply to tasks added by voice).
  - The Today, Upcoming and Important counts on the home page and sidebar follow Me, so they match their pages. The
    numbers on each list still count the whole list.
  - The morning summary follows the same rule, so an unassigned task on a shared list is no longer in anyone's
    summary, its owner's included.
  - Dragging to reorder is off while only some of a list is showing, where it could put a task in the wrong place.
  - Nothing that acts on many tasks reaches ones that are not showing. While filtered, Clear done removes only the
    finished tasks that are yours (or the picked person's) and its count says how many; Select all picks only those;
    Check all, Uncheck all and Move done to bottom are offered with Everyone only; changing what is showing ends a
    selection. Before, Clear done under Me could delete other people's finished tasks.
- **There is a Settings screen**, opened from the account menu. It gathers what was in three places:
  - **Your day**: notifications on or off, the morning summary and the time it is sent (7:00 unless you change it, and
    each person has their own), quiet hours, snooze length and your time zone.
  - **This device**: turning notifications on here, sending a test, and the messages about activity on shared lists.
  - **Appearance**: Automatic, Light or Dark.
  - **Saving into ToDone**: which list shared things go to.

  The account menu is shorter for it: Appearance and Notifications gave way to Settings. The morning summary time is not
  new, but it was easy to miss at the bottom of the Notifications screen. "Save links & connect apps" still makes the
  connection codes. Old links to Notifications open Settings.

## [1.9.0] — 2026-11-24 — Links into other apps, simpler task details, and the Helper role

- **An open page now says so, loudly, when it is not the same build as the server.** A page that stays open keeps running
  the code it loaded with, so after ToDone is updated an old page could keep saving things the old way to a server that
  expects the new way (this is probably what made an item appear twice on one screen while another person edited it,
  until the page was refreshed). Now every reply from the server says which build answered, and a page that is not that build
  shows a message in the middle of the screen that cannot be dismissed ("ToDone has been updated … Reload now"), with
  everything behind it switched off. It stops sending changes at once, the server also refuses writes from a page that
  says it is a different build, and what was done on the page is kept and sent after the reload. If reloading does not
  help (the browser keeps serving old files), it offers to clear them, which touches no lists. It works between two
  builds of the same number too, which is what a rebuild for dev is.
- **A person is named the same way everywhere.** A task given to you showed "You" on your screen and your name on
  everyone else's, and the Assigned-to list said "Me". It now shows your name (and "Dana (you)" in the Assigned-to
  list, as the People list already did). Sentences that speak to you ("You added…") are unchanged.
- **A list's menu no longer offers "List appearance…" to anyone but its owner.** Only the owner can change a list's
  colour and icon, so for everyone else it opened a page that said they could not. Pin, Archive, Sort and Copy stay,
  since those are each person's own.
- **A new role for shared lists: Helper.** Between Editor and Viewer. A helper works on the tasks that are
  already there, and nothing else: they can **tick and untick** them (repeating ones too), **be given tasks and give
  them to anyone on the list**, **set due dates** and **edit notes**. They cannot add, delete, rename, move, reorder,
  star, link or repeat anything, and cannot save a link into the list. Choose it in People, next to the person; it says
  what each role means as you choose. The helper's screen simply has no add bar, drag handles or stars, a shorter menu
  and details with only what they can change, and the list says "helper · shared by …". It also answers "I can't
  assign a task to someone who only has view access": make them a helper, who can be given tasks and finish them.
  The server enforces it however a request is made, and a role change reaches the person's screen by itself. **Deploy the
  server and the web app together** (the database gets a new migration).
- **A task's link can be a link into another app**, not only a web page: `nn://note/69d90b5a50197fd9aac516dd` opens
  that note in Notesnook, and Obsidian, Notion, Slack and the like work the same way. It shows as the app's name
  ("Notesnook") instead of a site, and opens in place. Links that could run code or read files (`javascript:` in any
  form, `file:`, `data:`, `intent:`, Windows `ms-` handlers and the like) are refused, since lists are shared.
  **Deploy the server and the web app together**: an older server would turn such a link away when the phone syncs it.
- **No Add button on "Add a link".** Enter (or Go on the phone keyboard) saves it, pasting a link saves it at once, and
  so does leaving the box with a link in it; text that is not a link says so.
- **The details no longer list or add a task's subtasks.** They are already on the task's own page, and the list showed
  them twice on a wide screen and sat below all the reminder options on a phone; an add field in the details hid all
  but the subtask being added. The details now have one row, "Subtasks · 2 of 8 done", that goes to that page (hidden
  when you are already on it). Subtasks are added with the add bar on that page. **Check all** moved there too: it is
  now in the menu of the task's own page, next to Uncheck all.
- **"Pick date…" works on a desktop browser.** The date field lies invisibly over the chip, and in desktop Chrome a
  click on it only selected part of the field instead of opening the calendar. The click now opens the calendar.
- **Repeat on a task is one dropdown**, not a row you open to find a dropdown. Once it repeats, "every N" and the weekdays
  sit right under it.
- **"Custom…" no longer looks switched off.** It and "Pick date…" were drawn dashed and dim; they now look like the
  other choices, and "Custom…" shows it is open.
- **On a wide screen, going into a task with no subtasks shows its details beside the page**, since the page would
  otherwise be empty. It works from the list and from Today, Search and a reminder alike. Closing them leaves the page
  as it is, and phones are unchanged.
- **Stats & storage shows the real size of the offline app files.** It used to show the browser's own figure, which in
  a long-used browser could be 15.7 MB for an app that is under half a megabyte (the browser keeps counting space from
  older versions of the app after their caches are deleted). The tile now adds up what is actually stored, and a short
  note explains when the browser's figure is much larger.

## [1.8.5] — 2026-11-23 — Open a task from any view the way the list does

- **Tapping a task in Today, Upcoming, Important, Reminders or Search now takes you to the task**, the same page you
  get from tapping it in its list (its subtasks, with Details one tap away), instead of opening the details sheet.
  Back returns to the view you came from.

## [1.8.4] — 2026-11-23 — The due-day time is easy to find

- **The reminder time for "On the due day" is now easy to find.** Tapping *On the due day…* opens a time row right
  under the chips (starting at your morning summary time); pick 7 PM and tap Add. In 1.8.3 it was hidden inside
  *Custom…*, where nobody would look.

## [1.8.3] — 2026-11-23 — Pick the time for a reminder on the due day

- **Choose the time for a reminder on the due day.** *Custom…* now has a "Due day at" row with a time and an Add
  button, so a reminder can be "the due day at 7 PM" instead of only your morning summary time. On a weekly task it
  gives a weekly reminder, because the date moves each time the task is ticked. The quick *On the due day* chip still uses
  the morning time.

## [1.8.2] — 2026-11-23 — Reminders on the due day, and a clearer task sheet

- **Due date, repeat and reminders redone on the task sheet.** Nothing is folded away any more: *Due*, one *Repeat* row
  and *Reminders* are all on view. Reminders show with a count and a few quick times (*In 1 hour*, *This evening*,
  *Tomorrow 9 AM*), *Custom…* opens the time field, and *More options* holds the rest. Adding a reminder says what was
  set, with Undo. The two things that were both called "Repeat" are now *Repeat* (the task) and *Repeat this reminder*.
- **Remind me on the due day.** A new reminder that follows the task's due date at your morning summary time. Change
  the date and it moves; clear the date and it waits ("waiting for a due date") instead of firing on the old day; tick
  a repeating task and it goes to the next date. Needs a due date to start from.
- **Ticking a repeating task now says when its reminders moved** ("Done. Next: Mon, Nov 30 · reminder moved").
- **Fixed: dropdowns were white on a dark theme** (Repeat, Assigned to, Time zone). **Fixed: on a narrow phone the
  reminder time field showed no text**; it now wraps under its label. **Fixed:** a reminder carried to the next date
  was stored with milliseconds, unlike every other reminder time.
- Repeat is off until the task has a due date, and says "Needs a date" instead of quietly choosing today.

## [1.8.1] — 2026-11-23 — Repeating tasks take their reminders with them

- **Fixed: a repeating task's reminder still fired for the occurrence you had just finished.** Ticking "Take out
  garbage" moved its due date to next week, but a one-off 7 pm reminder stayed on today, so it showed as due and
  buzzed the phone that evening. Ticking now carries your one-off reminders on by the same number of days as the due
  date, at the same clock time; Undo puts them back. A reminder that itself repeats keeps its own schedule.

## [1.8.0] — 2026-11-23 — Today with Done, and who a task is for

- **Done is now a section of Today** instead of its own page: *Today*, *Overdue*, then *Done* (collapsed, with a
  count; open it to see what you ticked off since midnight). The Done today card and sidebar entry are gone; an old
  `#/done` link opens Today.
- **Everyone / Me on Today, Upcoming, Important and shared lists**: a small pill beside the task count. Tasks given to
  someone else show who; *Me* hides them (your own and unassigned ones stay). One other person gets a segment of their own; with two or more a *People*
  segment picks one person's tasks (tap their name to clear), and with three or more each person gets a coloured
  initial, shown beside their name on the rows and in the People menu (two letters if two people share one). It only appears when something on the page is
  someone else's. Everyone / Me is remembered per device; a chosen person is not. Shared lists get it too, replacing
  *Only my tasks* in the list menu. An overdue task with a reminder today is no longer listed twice.
- **The move picker shows where the task is now** (its parent, greyed out) instead of hiding it, with tighter rows.
- **Account menu**: Sync now and Export my data are grouped as actions, apart from Trash and Stats.
- **The sidebar no longer has a New list link**; new lists are made on the home page.

## [1.7.0] — 2026-11-23 — Done today, Move to top, and clearer menus

- **Done today** (home card and sidebar): what you have ticked off since midnight, newest first, with the list and the
  time; on a shared list it says who did each, and *Just me* narrows it to yours. A repeating task done today shows
  with ↻ since it is open again for next time. Unticking a task there reopens it. It only shows; nothing in it
  deletes or clears anything.
- **Move to top** in a task's actions (press and hold, or right-click): first among its siblings, with Undo. Offered
  when the list is in *My order* and the task is not already first.
- **Menus are grouped and say what they act on.** Inside a task, the "⋯" menu now has *This task* (**Task
  actions…**: move, duplicate, delete the task you are in), *Subtasks of the task* (add several, import, hide /
  uncheck / **clear done** for that level) and *Whole list*, so it is clear what each does. The task actions, the list
  menu and the account menu put related items together with a rule between groups, and the account menu keeps Sign
  out apart at the end. *Import a checklist here…* is shortened to *Import here…*.

## [1.6.1] — 2026-11-23 — one Move for everything

- **One Move for everything.** *Move…* (on a task, its details and the selection bar) asks for a list, with the one
  you are in marked *(this list)*, and then for the place: the top, or under any task there. Moving to the list you
  are in is how you move tasks up a level, under another task, or to the top level, so it works on several at once
  (*Select all* first to take a whole level). It replaces *Move under…* and *Move to another list…*.
- Fixed leftover "four levels" wording now that tasks go ten deep.

## [1.6.0] — 2026-11-23 — ten levels of tasks, and import where you are

- **Tasks can nest ten levels deep** (it was four). Zoom keeps a deep plan readable, since each task's subtasks are the
  page, and the move pickers cap how far they indent so titles never run off a phone. The reminder and daily digest
  queries now check every task above a reminder for a deletion, however deep. Older copies of the web app cannot
  show tasks below level four, so reload the app on each device before building deep.
- **Import a checklist works where you are.** Inside a task, the list menu offers *Import a checklist here…*, and the
  outline goes under that task (after what is already there) instead of at the top of the list. It uses only the
  levels still free below that task, and anything deeper is folded as usual. Undo removes it.

## [1.5.1] — 2026-11-23 — moving tasks to a place in another list, Select all

- **Move to another list now lets you choose where it lands.** After picking the list you can put the task at the top
  of it or under any task already there (for example into a *CapitalEdge* task in *Tech Consulting*). A subtask can be
  moved to another list too, not only tasks at the top of a list, and so can several picked tasks at once.
- **Select all** in the selection bar picks every task on the same level, so a whole list's top level can be moved in
  one go.

## [1.5.0] — 2026-11-23 — a Trash, an admin page, copy list, and fixes

- **A Trash.** Deleting a task, clearing done tasks, deleting several at once, or deleting a list now puts it in the
  Trash (account menu → *Trash*) for 30 days, with who deleted it, how long it has left and a **Restore** button (with
  Undo). On a shared list anyone who can edit it sees what anyone deleted from it; a deleted list is the owner's to
  bring back. A task comes back with everything under it, and reopens a finished task above it if what returns is
  still open. After 30 days the server empties it for good: the title, notes and the rest are removed everywhere (a
  bare "deleted" mark stays, so a phone that was offline for a month cannot bring it back), and each device clears its
  own copy too. What the app itself takes away (moving a task, the Undo of an import) never shows up in the Trash, and
  nothing deleted before this release is in it.
- **People & use** (account menu, administrators only): who uses the app, newest activity first, with when they were
  last here, whether notifications can reach them (a device and the switch on), what they use it on (Android ·
  Chrome, iPhone · Safari…), lists they own, connected apps and when they joined. Read-only, about use only: nothing
  from inside anyone's lists. "Last used" is accurate to about an hour.
- **Copy list** (list menu) puts the list on the clipboard as plain text: its name, then what is still to do, a
  little indented for each level. Done tasks are left out unless something under them is still open.
- **The reorder handle is always there** while a list is in its own order; no more *Reorder tasks* mode. It is
  hidden in sorted views, while done tasks are hidden, with one task, and while picking several. Press and hold
  still opens a task's actions.
- **A list's title shows its icon.** In *List appearance* the chosen colour has a tick and a
  strong outline, and there are about 90 icons instead of 16.
- **New list** in the sidebar puts the cursor in the add box, and **Trash** is at the bottom of the sidebar with how many things are in it.
- **Fixed: moving a task from its details page left the app frozen.** The details and the actions menu are stacked, and
  closing both together left the page's scrolling locked. The details also close now if the task they show was moved
  or deleted.
- **Fixed: moving something open under a finished task left that task finished.** It is reopened, and the finished
  tasks above it, and Undo finishes them again.
- **Fixed: swiping back out of a task threw the list to the top.** Going into a task still starts at its top; coming
  back lands where you were.

## [1.4.0] — 2026-11-22 — every task is a page, a home button, and keyboard navigation

- **Every task is a page.** Tapping a task that has nothing under it used to open its details while tapping one with
  subtasks went into it. Now every task goes into its own page: its subtasks (if it has any), an add bar ready for the
  first one, and its details behind the **Details** button (or ⋯ → *Open details*, or `e`). Adding the first subtask is
  one tap, and the same tap does the same thing on every row.
- **A home button** is in the top bar of every screen except the lists themselves, and goes straight there from
  anywhere, however deep you are (‹ still steps up one level at a time).
- **Keyboard.** Move between tasks with ↑ ↓ (or `j` `k`), Home and End; → goes into a task and ← or Backspace goes up;
  `x` ticks, `s` stars, `e` opens the details, `m` opens its menu, Delete deletes (with Undo), and Shift+↑/↓ moves the
  task, which also gives the drag handles a keyboard equivalent. Esc backs out one step: a sheet, a menu or picking
  several close first, otherwise it goes up a level. After a key press the focus goes where you would look next (the
  row you came out of, the first task, or the add bar), and a sheet gives it back to what opened it. Screen readers are
  told what a key did that does not show elsewhere. The Lists screen's cards work with the arrow keys too, and `?`
  lists every key.
- **Signing in no longer hangs on “Loading…” when another window of ToDone is open.** Signing out deletes the device's
  local copy of your data, and a second open window kept that from finishing, so the next load waited behind it for
  ever. A window now lets go of its copy when another one deletes it and starts over; and if the local database still
  cannot be opened within 10 seconds the app says so and tells you to close the other ToDone windows, instead of
  showing “Loading…” for good.
- **A browser console warning is gone** (the share target in the web manifest now names how it is encoded).

## [1.3.0] — 2026-11-22 — zoom into nested tasks, progress rings, finished tasks stay in place, new tasks on top, and a cleaner layout

- **Nested tasks: go into a task, one level at a time.** Tasks no longer open in place with a tint and a rail per
  level, which blurred together once several branches were open and gave you nothing to focus on. A task that has
  things under it now shows how much is done across every level and a ›; tapping it takes you *into* it. The page
  becomes that task: a trail back up (“All tasks › Party › Day of”), its title with a **Details** button, a progress bar
  (“3 of 6 done, counting every level”) and only its own subtasks, with the add bar adding under it (“Add under
  ‘Day of’”). Tapping a task with nothing under it opens its details as before. Back goes up one level, and a reload,
  a link, or reopening the app puts you back on the level you were on. Opening a nested task from search, a reminder
  or a notification lands on the level it is in, so closing its details leaves it in view. The list menu loses
  *Show all subtasks / Hide all subtasks* (nothing expands any more) and *Import a checklist* is offered only at the top
  of a list. Rows at every level now show the star, since a level has the whole width. Nothing about the data changed.
- **A progress ring instead of a checkbox on a task with subtasks still to do.** The ring shows how much of everything
  under the task is done (“3/9”, with the arc growing), and tapping it goes into the task, so a task like that is
  finished by finishing what is under it and can no longer be ticked by accident. It finishes by itself when the last
  subtask is done; to finish it early on purpose use ⋯ → *Mark done*. A task that is already done is an ordinary checked
  box again, so tapping it still reopens it.

- **Finished tasks stay where you ticked them.** There is no separate Done section any more, and no setting for how
  done tasks show: a ticked task stays in its place, struck through, and unticking it is one tap there. Tidying up is
  explicit, under **Done tasks** in the list menu, and acts on the level you are looking at: **Hide done** (only on
  this device, remembered for that list, and it says how many are hidden with a *Show* link), **Move done to the
  bottom** (when a done task has an open one after it; Undo puts them back), **Uncheck all** and **Clear done**. When
  everything at a level is done it says “All done”. The two done options in *List appearance* are gone, which leaves
  color and icon; lists keep the old fields untouched and the app ignores them. Nothing changed on the server.

- **New tasks go to the top of a list.** Typing a task, saying one, adding several, importing a checklist, or moving a
  task in from another list puts it at the top (several together keep the order you gave them), so the newest thing is
  always in view and shared links, which already landed at the top, no longer differ from typed tasks. Subtasks are
  different: a task added under another goes to the bottom, since subtasks are steps and keep the order you entered
  them in. There is no setting for this; it depends on the level, not on the list. Sorted lists (A to Z, due date) are
  unaffected, and your existing lists keep their order.
- **Tasks whose subtasks were all done before 1.2.0 are finished now.** Before 1.2.0 finishing the last subtask left
  its parent open, so some parents still showed a full progress ring but were not finished. A one-time repair when the
  server next starts finishes every such task (not repeating ones, which move to their next date instead, and not
  deleted ones), working up through the levels, in every list at once. It is recorded as a change by the server rather
  than by a person, so nobody gets a “someone finished a task” message about it.
- **A tidier right-hand side of each row.** The star now has its own column and the › that goes into a task sits at
  the far right, on every row, so they line up whether a task is open, done, a plain task or has subtasks (done tasks
  used to lose the star and pull the › out of line). A done task with subtasks no longer carries a second “☑ 2/2”
  line, so rows are all the same height.
- **Layout and consistency polish across the app.**
  - The list menu no longer runs behind the add bar: it stops above it and scrolls.
  - The microphone moved from the top bar into the add bar, beside the send button, which gives titles room (“Weekend
    plans” no longer breaks onto two lines on a phone).
  - **Select several** is a two-row bar with a word under every icon (Done, Date, Star, Move, Delete), drawn icons
    instead of emoji, menus that open upwards and stay on screen, and no stars on the rows while you pick.
  - Quick actions use one set of drawn icons in one column, including *Open details*.
  - The Notifications screen lines every preference up the same way (what it does, then a quieter line about it) and
    styles its time and choice boxes like the rest of the app.
  - A task's details show the last two tasks above it in the trail, with earlier ones folded into “…”, on one line.
  - The Connect page's headings no longer clash with its numbered steps.
- **Upcoming says which day of the week.** The day headings read “Friday Nov 27” instead of just “Nov 27” (Tomorrow
  keeps its name). Dates on task rows and chips are unchanged.
- The list menu's *Done tasks* items now read as one group: *Hide done* / *Show done*, *Move done to bottom*, *Uncheck
  all*, *Clear done*.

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
