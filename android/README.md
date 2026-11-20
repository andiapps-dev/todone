#!/usr/bin/env bash
set -euo pipefail

# Installs the already-built watch APK over Wi-Fi debugging and maps a double press of the Action button to it. Pair the watch once first
# with ./pair.sh (Settings > Developer options > Wireless debugging on the watch).
#
# Usage: ./install-wear.sh <watch-ip>:<port> [release|debug]   (default: release)

cd "$(dirname "${BASH_SOURCE[0]}")"

IMAGE="todone-android-build"
WATCH_ADDR="${1:-}"
VARIANT="${2:-release}"
APK="wear/build/outputs/apk/$VARIANT/wear-$VARIANT.apk"

if [[ "$VARIANT" != "release" && "$VARIANT" != "debug" ]]; then
  echo "Variant must be release or debug (got '$VARIANT')" >&2
  exit 1
fi
if [[ ! -f "$APK" ]]; then
  echo "$APK not found - run ./build.sh $VARIANT first" >&2
  exit 1
fi
if [[ -z "$WATCH_ADDR" ]]; then
  echo "Usage: ./install-wear.sh <watch-ip>:<port> [release|debug]" >&2
  exit 1
fi

PACKAGE="com.andiapps.todonevoice"
SERVICE="$PACKAGE/$PACKAGE.wear.ActionButtonService"
# The Action button has ONE setting for every gesture (the service is told which one: double press = event 5),
# so this takes over the button from any other app mapped there (health-tracker's single press).
KEY="setting_action_button_press"

sudo docker run --rm --network host \
  -v "$PWD":/workspace \
  -w /workspace \
  -e HOME=/workspace \
  "$IMAGE" \
  bash -c "
    set -euo pipefail
    adb connect '$WATCH_ADDR'
    adb -s '$WATCH_ADDR' install -r $APK
    echo 'Allowing the app to open itself from the background...'
    adb -s '$WATCH_ADDR' shell appops set $PACKAGE SYSTEM_ALERT_WINDOW allow
    echo 'Action button settings on this watch (before):'
    adb -s '$WATCH_ADDR' shell settings list global | grep -i action_button || true
    echo 'Mapping double press to ToDone...'
    adb -s '$WATCH_ADDR' shell settings put global '$KEY' '$SERVICE'
    echo 'Now:'
    adb -s '$WATCH_ADDR' shell settings get global '$KEY'
    adb -s '$WATCH_ADDR' shell appops get $PACKAGE SYSTEM_ALERT_WINDOW
  "
