# ToDone

A to-do app for a household, that you run yourself. Shared lists, subtasks as deep as you like, reminders that arrive on
your phone, and everything keeps working with no signal. One `docker compose up` and you own it.

<p align="center">
  <img src="docs/screenshots/light-home.png" width="16%" alt="Home: Today, Upcoming and Important, then your lists with colours, icons and progress">
  <img src="docs/screenshots/light-categories.png" width="16%" alt="A list split into colour-coded categories: Produce, Dairy, Bakery, Pantry">
  <img src="docs/screenshots/light-today.png" width="16%" alt="Today: what is due, which list and category it is in, and who it is assigned to">
  <img src="docs/screenshots/light-shared.png" width="16%" alt="A list shared with another person, with jobs assigned and a repeating task">
  <img src="docs/screenshots/light-task.png" width="16%" alt="A task: category, assignee, due date chips, repeat, reminders and notes">
  <img src="docs/screenshots/light-reminders.png" width="16%" alt="Reminders with Got it, 10 min, 1 hour and Tomorrow buttons">
</p>

Dark mode follows your phone's setting:

<p align="center">
  <img src="docs/screenshots/dark-home.png" width="22%" alt="Home in dark mode">
  <img src="docs/screenshots/dark-categories.png" width="22%" alt="A list with categories in dark mode">
  <img src="docs/screenshots/dark-today.png" width="22%" alt="Today in dark mode">
  <img src="docs/screenshots/dark-nested.png" width="22%" alt="Subtasks, a level down, in dark mode">
</p>

On a wide screen the lists sit in a sidebar beside the open one:

<p align="center">
  <img src="docs/screenshots/desktop-light.png" width="48%" alt="Desktop, light: sidebar of lists beside a list split into categories">
  <img src="docs/screenshots/desktop-dark.png" width="48%" alt="Desktop, dark: a shared list with assigned jobs">
</p>

It is a web app you install on your phone's Home Screen (iPhone and Android) or computer. The screenshots are of the real app with made-up data
(`./docshots.sh <dir>` makes them again).

## What you get

- **Lists that nest.** Tasks have subtasks up to ten levels deep, with progress counted across every level. Star,
  pin, colour, drag to reorder, press and hold for quick actions, select several at once, and Undo for nearly everything.
- **Plain-words adding.** Type or say "Call mom tomorrow at 9am" or "Bins every Tuesday" and see the date, time and repeat
  it understood before it is saved. It never guesses silently: anything unclear lands in your Inbox to review.
- **Today, Upcoming, Important.** What is overdue (one tap to reschedule), what is due, and the next seven days. Repeating
  tasks that move to their next date when ticked.
- **Share with your family.** Give a list to someone as editor, helper or viewer. Assign tasks to people, filter by
  *Me* or by person, and see live changes without refreshing. Everyone has their own Inbox.
- **Reminders that find you.** Push notifications with working *Got it* and *Snooze* buttons, a morning summary, quiet hours
  and time zones, and an in-app Reminders view. On a shared list a reminder goes with the task to whoever is given it.
- **Files on tasks.** Attach photos and documents (up to 25 MB, five to a task) from the details, the camera, paste and drop, or the Android share sheet. Pictures open in a viewer, files work offline once opened, and the History says who added what.
- **Works offline.** Everything is stored on the device and merged when you are back. Two people changing different
  things never collide; if they change the same thing, the loser goes to a conflict inbox. Nothing is lost silently.
- **History and a Trash.** See who changed what and when, and bring back what was deleted.
- **Connect things.** A Chrome extension and the Android share sheet save links as tasks; access keys and a documented
  [REST API](docs/API.md) (with an OpenAPI file and a command-line tool) let scripts and Home Assistant read and add tasks.
- **Yours.** No account with anyone, no tracking, light and dark themes, and your data is one Postgres database you can back up.

The complete list is in [docs/FEATURES.md](docs/FEATURES.md).

## Quick start

You need Docker with Compose.

```sh
mkdir todone && cd todone
base=https://raw.githubusercontent.com/andiapps-dev/todone/main
curl -fsSLO $base/docker-compose.yml -O $base/.env.example -O $base/setup.sh
chmod +x setup.sh
./setup.sh                 # writes .env with random passwords and prints the admin sign-in
docker compose up -d
```

Open <http://localhost:8110> and sign in as `admin` with the password `setup.sh` printed (it is also in `.env`).
Add the rest of the family on **Users** in the account menu: each gets a one-time link to choose their own
password. You do not need to clone the repository to run ToDone; clone it to build from source or to contribute.

Phones can only install the app and receive reminders over HTTPS, so for real use put a reverse proxy (Caddy, nginx,
Traefik) in front of port 8110. [docs/SELF-HOSTING.md](docs/SELF-HOSTING.md) has the configs, settings, backup and upgrades.

## How it works

| Piece | Where | What it is |
|---|---|---|
| Server | `main.go`, `internal/` | Go and Postgres: the sync API, sign-in, reminders and push, the sentence parser. It serves the web app, so there is one container. |
| Web app | `web/` | Svelte 5 and TypeScript, installable (a PWA), with its own sync engine and an on-device database. |
| Browser extension | `web/public/extension/` | Saves the current page to a list. |
| Command line | `cmd/todone/` | Lists, adds and completes tasks over the API. |
| Android phone and watch | `android/` | Say a task to your phone or watch. See [android/README.md](android/README.md); built from source for now. |

Every change is a small edit that records which field of which task changed and when. Devices merge edits field by field
with a hybrid logical clock, so a phone that was offline for a week catches up cleanly, and the server is the same merge
code the app runs. A simulation test replays several people editing at once against the real server and database. The
design and its reasons are in [docs/DESIGN.md](docs/DESIGN.md).

**Sign-in.** The compose setup has ToDone keep its own accounts (`AUTH_MODE=local`: argon2id passwords, throttled guessing,
one-time links for new people and resets). If you already run an OpenID Connect provider, use `AUTH_MODE=oidc` instead. See
[docs/SECURITY.md](docs/SECURITY.md) for what is protected and what is deliberately not built (no email, no second factor yet).

## Documents

[docs/README.md](docs/README.md) (all of them, by what you are doing) · [docs/USER-GUIDE.md](docs/USER-GUIDE.md) · [docs/APPS.md](docs/APPS.md) ·
[docs/SELF-HOSTING.md](docs/SELF-HOSTING.md) · [docs/FEATURES.md](docs/FEATURES.md) · [docs/API.md](docs/API.md) ·
[docs/DESIGN.md](docs/DESIGN.md) · [docs/SECURITY.md](docs/SECURITY.md) · [docs/TESTING.md](docs/TESTING.md) ·
[docs/WORDING.md](docs/WORDING.md) · [CHANGELOG.md](CHANGELOG.md)

## Developing

The checks are scripts that start a throwaway Postgres in Docker; [CONTRIBUTING.md](CONTRIBUTING.md) lists them and the
rules (tests for every change, coverage floors that only go up). Node is not needed on your machine.

```sh
DOCKER=docker ./test.sh ./...    # server tests          DOCKER=docker ./test-web.sh   # web tests
DOCKER=docker ./coverage.sh      # both, with the floors  DOCKER=docker ./safari.sh     # WebKit and Chromium
```

## About this repository

ToDone began as a private project, and is published from it. This repository's history was rebuilt from release
snapshots: one commit and tag per release, from 0.1.0 in November 2026, carrying that release's changelog entry. The
original commit-by-commit history stays private because it names private hosts and devices. Releases before 1.0.0 are
matched to the nearest work by date, so those snapshots are approximate.

MIT licence, see [LICENSE](LICENSE) and [NOTICE](NOTICE) for bundled components.
