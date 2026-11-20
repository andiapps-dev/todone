#!/usr/bin/env bash
set -euo pipefail

# Installs the already-built watch APK over Wi-Fi debugging. Pair the watch once first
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

sudo docker run --rm --network host \
  -v "$PWD":/workspace \
  -w /workspace \
  -e HOME=/workspace \
  "$IMAGE" \
  bash -c "adb connect '$WATCH_ADDR' && adb -s '$WATCH_ADDR' install -r $APK"
