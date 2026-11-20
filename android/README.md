# ToDone Voice (spike)

Lives inside the server's directory but is left out of the server image: the shared build script
packs the whole project directory, so `Web/todone-web-api/.buildignore` lists `android`.

Add ToDone tasks by voice from an Android phone and a Wear OS watch, and let an AI
assistant (Gemini) add them through Android's **AppFunctions**. A personal, sideloaded
app: not in any store. Everything builds and installs through Docker, like
`Web/health-tracker/android` (whose build setup this copies).

| | |
|---|---|
| **Phone app** (`app/`) | Settings (ToDone address, connection code, default list), a "Say a task" button, a second launcher icon "Add task by voice" that listens and adds in one tap, and the **AppFunction** `addTask`. |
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

`debug` is used so the AppFunction can be tested with `adb`; there is no code shrinking in
either variant for now.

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

## Testing the AppFunction without Gemini

With the phone connected by `adb` (Android 16+), after saving settings in the app:

```
adb shell cmd app_function list-app-functions --package com.andiapps.todonevoice

adb shell "cmd app_function execute-app-function \
  --package com.andiapps.todonevoice \
  --function 'com.andiapps.todonevoice.BaseTodoneAppFunctionService#addTask' \
  --parameters '{\"title\": \"Buy milk\", \"listName\": \"Groceries\", \"dueDate\": \"2026-12-01\"}'"
```

The task should appear in ToDone within a moment. (Parameter names are the Kotlin names in
`TodoneAppFunctions.kt`; `dueDate` is an ISO date.) Google's open-source
[AppFunctions testing agent](https://github.com/android/appfunctions) can also call it.

## Calling it from Gemini: the gate

Per Google's docs (checked 2026-11-20), Gemini only calls a third-party app's functions through
the **Connected Apps developer preview**: apply for access, create a Play Console app
(developer account), upload an Android App Bundle to a test track, link it in the Google
Connected Console (icon, short description, three capabilities, example prompts, terms and
privacy URLs), and add your Google account as a tester. The docs describe no sideload-only route,
and say nothing about watches hosting AppFunctions or Gemini invoking them from one (the supported
platform is described as phones). Until then the AppFunction is exercised with `adb` only, and the
watch uses its own microphone button instead of Gemini.

## What is not done yet

- Spoken due dates ("by Friday"): the app sends the words as the title; only the AppFunction
  (where Gemini resolves the date) passes `dueDate`.
- Watch tile / Action-button shortcut (the health-tracker app has an `install-wear.sh` that
  maps the Galaxy Watch Action button; the same trick would work here).
- Storing the code encrypted (it is in the app's private preferences, and is copied to the watch
  through the Data Layer).
- Release build with shrinking, and a real launcher icon set.
