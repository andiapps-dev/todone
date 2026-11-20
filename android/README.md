# ToDone Voice

Lives inside the server's directory but is left out of the server image: the shared build script
packs the whole project directory, so `BuildIgnore` in `Web/todone-web-api/docker-config.json` lists `android`.

Add ToDone tasks by voice from an Android phone and a Wear OS watch, using the device's own
speech recognizer. A personal, sideloaded app: not in any store. Everything builds and installs through Docker, like
`Web/health-tracker/android` (whose build setup this copies).

| | |
|---|---|
| **Phone app** (`app/`) | Settings (ToDone address, connection code, default list), a "Say a task" button, a second launcher icon "Add task by voice" that listens and adds in one tap |
| **Watch app** (`wear/`) | Opens listening immediately: say "Hey Google, open ToDone" (or press the app's button), say the task, it is added and the watch buzzes. Settings arrive from the phone through the Data Layer: nothing to type on a watch. |
| **Server side** | `POST /api/capture` with a personal connection code, no link needed (see `../docs/API.md`). |

Phone and watch use the **same application id** on purpose (the Data Layer only delivers
between apps with the same package; see health-tracker's wear module) and the same debug
signing key, which lives in `.android/` (gitignored, back it up: a different key forces an
uninstall).

## Build and install (all in Docker)

```
./build.sh debug                      # builds phone + watch APKs; add `testDebugUnitTest` to run the unit tests
./pair.sh <phone-ip>:<pairing-port> <code>      # once per device: Settings > Developer options > Wireless debugging
./install.sh <phone-ip>:<port> debug            # phone
./install-wear.sh <watch-ip>:<port> debug       # watch
```

There is no code shrinking in either variant for now.

## Set up

1. In ToDone (signed in) open the account menu → *Save links from Chrome* → make a
   connection code (name it "Phone and watch").
2. Open **ToDone Voice** on the phone, enter `https://todone.example.org` (or the address
   you use), the code, and the list to add to (default `Inbox`, made if missing; an
   existing list of that name is reused). Press **Save and send to watch**.
3. On the watch, open ToDone: it listens straight away. If it says to set up on the phone,
   press Save on the phone again.

The watch talks to ToDone itself, so it needs its own Wi-Fi/LTE (or the phone's Bluetooth
connection for internet) and the server reachable from there: expose it first (see
`../docs/DEPLOY.md`, Pangolin) unless the watch is on the home network.

## Tried and dropped: Gemini / AppFunctions

An earlier version also exposed an Android **AppFunction** so Gemini could add tasks. It worked when called
directly (`adb shell cmd app_function ...`), but real Gemini only calls a third-party app's functions through
Google's Connected Apps developer preview (Play Console app, uploaded bundle, tester accounts), nothing
documents watches hosting them, and Google's testing agent did not work out either. It was removed; it is in
the git history (see the commits around 2026-11-20) if that ever changes.

## What you can say, and what happens

The phone/watch only listens and sends the sentence; the server (`POST /api/capture/say`, see
`../docs/API.md`) works out what it means from your own lists and tasks:

- **"Add milk, eggs and bread to groceries"** puts three tasks at the top of the list *Groceries*.
- **"Add milk, eggs and bread to shoprite groceries"** puts three subtasks under the task *Shoprite* in *Groceries*.
- With no destination, it goes to the list in the app's settings (default *Inbox*). "Salt and pepper" stays one task;
  items split on commas, or on two "and"s.

**It does not guess.** If it cannot tell where something belongs, or more than one thing fits, or the match was only
close (a mis-heard word), it files the sentence in a **Needs review** list as a "Review: ..." task whose notes say what
it heard and what it did, with a reminder **5 minutes later**. Nothing is silently put in the wrong list, and no list is
invented from a mis-heard name.

**Offline.** If there is no connection (or the server is down) the sentence is kept on the phone or watch and sent in
the background as soon as it is online (WorkManager), and whenever the app is opened. Each sentence has its own id,
so a retry after a lost reply never adds it twice. An expired connection code keeps the sentences until you set a new one.

## What is not done yet

- Spoken due dates ("by Friday").
- Watch tile / Action-button shortcut (the health-tracker app has an `install-wear.sh` that
  maps the Galaxy Watch Action button; the same trick would work here).
- Storing the code encrypted (it is in the app's private preferences, and is copied to the watch
  through the Data Layer).
- Release build with shrinking, and a real launcher icon set.
