---
slug: todone
order: 10
name: "ToDone"
title: "ToDone: self-hosted family to-do app with reminders | andiApps"
description: "An open source to-do app for a household, run on your own server: shared lists, subtasks, push reminders, offline use. One Docker Compose setup."
heading: "ToDone: a self-hosted to-do app for your household"
lead: "Shared lists, subtasks as deep as you like, reminders that arrive on your phone, and everything keeps working with no signal. You run it yourself."
card: "A to-do app for a household that you run yourself. Shared lists, subtasks as deep as you like, reminders that arrive on your phone, and everything keeps working with no signal."
kind: "Family · Productivity"
color: violet
tags: ["Go", "Svelte", "PostgreSQL", "PWA", "Docker", "Self-Hosted"]
command: "docker compose up -d"
os: "Linux (Docker), any modern browser"
category: ProductivityApplication
badge: New
featured: true
docker: true
desktop:
  file: desktop.png
  alt: "ToDone in dark mode on a desktop: lists in a sidebar beside the open list"
phone:
  file: phone.png
  alt: "ToDone on a phone, the Today view in dark mode"
---
## What you get

- **Lists that nest.** Subtasks up to ten levels deep, with progress counted across every level.
- **Plain-words adding.** Type or say "Call mom tomorrow at 9am" or "Bins every Tuesday" and see the date, time and repeat before it is saved.
- **Family sharing.** Share a list as editor, helper or viewer, assign tasks to people and see changes live.
- **Push reminders.** Got it and Snooze buttons, a morning summary, quiet hours and time zones.
- **Offline first.** Changes are stored on the device and merged when you are back online.
- **Files, history and Trash.** Attach photos and documents, see who changed what, restore what was deleted.
- **Connects to other things.** A Chrome extension, the Android share sheet, a REST API and a command-line tool for scripts and Home Assistant.
- **Your data.** No outside account and no tracking. It is one Postgres database you can back up.

## Install with Docker Compose

```
mkdir todone && cd todone
base=https://raw.githubusercontent.com/andiapps-dev/todone/main
curl -fsSLO $base/docker-compose.yml -O $base/.env.example -O $base/setup.sh
chmod +x setup.sh
./setup.sh                 # writes .env with random passwords and prints the admin sign-in
docker compose up -d
```

Open `http://localhost:8110` and sign in as `admin` with the password that `setup.sh` printed.

Phones can only install the app and receive reminders over HTTPS, so for real use put a reverse proxy such as Caddy, nginx or Traefik in front of it. The [self-hosting guide](https://github.com/andiapps-dev/todone/blob/main/docs/SELF-HOSTING.md) has the configs, backups and upgrades.

## Common questions

**Is there an iPhone or Android app?** It is a web app you add to your Home Screen on iPhone or Android, or install on a computer.

**Can I use my own sign-in?** Yes. It keeps its own accounts by default and also supports an OpenID Connect provider.

Free and open source under the MIT license.
