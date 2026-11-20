# ToDone

A self-hosted, offline-first todo and grocery app for a family. Lists and tasks work with no connection and merge
when you are back; you can add things by typing, by voice from the web app, a phone or a watch, or by saving a
link from Chrome or the Android share sheet.

Current version: see [CHANGELOG.md](CHANGELOG.md) (one number for the server, web app, phone app and watch app;
it is shown in the web app's account menu, the phone app's home and Admin screens, and the watch app).

## What it does

**Lists and tasks**
- Lists with tasks and subtasks; pin, archive, colour and icon; finished-task views; Today and Important views.
- Several tasks at once, move a task to another list, clear done tasks or uncheck them all, quick due dates.
- Search across lists or within one, with filters; who changed or completed what, and recent activity.
- Light, dark or match-my-phone. Installs as an app on Android and iPhone.

**Working offline, with other people**
- Everything works offline and syncs later. Edits merge per field, so two people changing different things never
  collide; when they change the same thing the loser lands in a conflict inbox. Nothing is lost silently.
- Share a list with a family member as editor or viewer. Live updates arrive without a refresh.

**Reminders**
- Web push notifications with working *Done* and *Snooze* buttons.
- Repeats (weekdays, days of the month), quiet hours, acknowledge, and time zones (follow me, or stay on one).

**Adding by voice** (web app, phone app, watch)
- Say "Add milk, eggs and bread to groceries", or "…to shoprite groceries" to put them under the Shoprite task.
- Dates and reminders: "Add call mom on friday at 9 AM", "…tonight at 6 PM", "…in 2 hours".
- **It never guesses.** Anything it can't place, or isn't sure of, goes into a *Needs review* list with a note on
  what it heard and a reminder five minutes later.
- The web app has a microphone button and an *Add by voice* shortcut on the installed icon. The watch has no
  network: it hands the sentence to the phone over Bluetooth and the phone adds it, even with the app closed.
  With no connection the sentence waits on the device and is sent later (a resend never adds it twice).

**Saving links**
- A Chrome extension (installed from your own server, no web store) and the Android share sheet add a page as a
  task with its link. Connection codes are made in the web app's account menu.

**Administration and safety**
- Sign-in through Authelia (OIDC) limited to the `App-ToDone` and `App-ToDone-Admin` LDAP groups; admins can see
  people and revoke sessions. See [docs/SECURITY.md](docs/SECURITY.md).

## The pieces

| Piece | Where | What it is |
|---|---|---|
| Server | `main.go`, `internal/` | Go, Postgres. Sync API, sign-in, reminders and push, the sentence pipeline (`internal/voice`, `internal/when`, `internal/store/say.go`). Serves the web app. |
| Web app | `web/` | Svelte 5, Vite, TypeScript; a PWA with its own sync engine held to the Go merge code by shared test vectors. |
| Chrome extension | `web/public/extension/` | Saves the current page to a list. Served at `/extension.zip`. |
| Phone and watch apps | `android/` | Kotlin. Phone: say a task, open ToDone, Admin screen, the watch relay. Watch: opens listening, hands the sentence to the phone. See [android/README.md](android/README.md). |
| Kubernetes and Pangolin | `your deployment manifests`, the Pangolin blueprint | Deployment and external exposure, outside this folder. |

## Running and testing

```
./test.sh        # Go tests against a throwaway Postgres in Docker
./test-web.sh    # web unit tests
./e2e.sh         # drives the real app in headless Chrome (E2E_ONLY=voice for one section)
./build.sh       # builds and pushes the server image: only run it to deploy
```

Android is built only in Docker; see `android/README.md`. Deployment and database setup: [docs/DEPLOY.md](docs/DEPLOY.md).

## Documents

- [CHANGELOG.md](CHANGELOG.md): what changed between versions.
- [docs/REQUIREMENTS.md](docs/REQUIREMENTS.md), [docs/DESIGN.md](docs/DESIGN.md): what it is for and the decisions made.
- [docs/API.md](docs/API.md): the HTTP API, including the capture and say endpoints.
- [docs/SECURITY.md](docs/SECURITY.md): the security review and what is left to decide.
- [docs/WORDING.md](docs/WORDING.md): the one word for each thing in the apps.
- [docs/TESTING.md](docs/TESTING.md), [docs/DEPLOY.md](docs/DEPLOY.md).

## Releasing

Bump `internal/version/version.go`, `web/package.json`, both `android/*/build.gradle.kts` (`versionName` and
`versionCode`), and add the entry at the top of `CHANGELOG.md`. `go test ./internal/version` fails if they disagree.
