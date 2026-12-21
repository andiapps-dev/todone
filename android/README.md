# ToDone for Android and Wear OS

Two apps that add a task by voice. Say "Add milk to groceries" to your phone or tap the watch's Action button, and the
task lands in ToDone. Both share the package `com.andiapps.todonevoice` and talk to your server through an
[access key](../docs/API.md), the same as the browser extension.

The main app does not need them: ToDone itself is a web app you [install from the browser](../docs/APPS.md). These
add voice, the Android share sheet ("Share → ToDone") and a watch tile.

## Building

Each [GitHub release](https://github.com/andiapps-dev/todone/releases) has the phone and watch APKs (`todone-<version>.apk`, `todone-wear-<version>.apk`, with a `SHA256SUMS` file). They are signed with the project's key, so a later release installs over an earlier one. There is no store listing. To build your own, the only requirement is Docker.

```
./build.sh            # release build: the phone APK and the watch APK
./build.sh debug      # debuggable build, for development
```

The APKs are under `app/build/outputs/apk/<variant>/` and `wear/build/outputs/apk/<variant>/`. Both variants are signed with
a debug key that Gradle creates in `android/.android/`, so an APK you build is for your own devices and cannot update the one from a release (or the other way round): pick one source for a device. Keep that folder if you
want later builds to install over earlier ones. Android refuses an update signed by a different key.

## Installing

Turn on **Developer options → Wireless debugging** on the phone, then:

```
./pair.sh                          # once per phone, with the pairing address and code it shows
./install.sh 192.168.1.50:37123    # the connect address from the same screen
./install-wear.sh 192.168.1.51:38001   # the watch, and maps a double press of its Action button to ToDone
```

These scripts run `adb` inside the build image, so no Android tools are needed on your machine.

## Setting up

In ToDone open **Settings → Connected apps → Manage integrations**, create an access key with **Read and write**, then
enter the server address and the key in the app.
