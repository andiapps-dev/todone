#!/usr/bin/env bash
set -euo pipefail

# Installs the already-built APK (release by default) over Wi-Fi debugging. Run ./pair.sh
# once first if this phone has never been paired. Find the main connect
# IP:port under Settings > Developer options > Wireless debugging (it's
# shown there, distinct from the one-time pairing port).
#
# Usage: ./install.sh <phone-ip>:<port> [release|debug]   (default: release)

cd "$(dirname "${BASH_SOURCE[0]}")"

IMAGE="todone-android-build"
PHONE_ADDR="${1:-}"
VARIANT="${2:-release}"
APK="app/build/outputs/apk/$VARIANT/app-$VARIANT.apk"

if [[ "$VARIANT" != "release" && "$VARIANT" != "debug" ]]; then
  echo "Variant must be release or debug (got '$VARIANT')" >&2
  exit 1
fi
if [[ ! -f "$APK" ]]; then
  echo "$APK not found - run ./build.sh $VARIANT first" >&2
  exit 1
fi

if [[ -z "$PHONE_ADDR" ]]; then
  echo "Usage: ./install.sh <phone-ip>:<port> [release|debug]" >&2
  exit 1
fi

sudo docker run --rm --network host \
  -v "$PWD":/workspace \
  -w /workspace \
  -e HOME=/workspace \
  "$IMAGE" \
  bash -c "adb connect '$PHONE_ADDR' && adb -s '$PHONE_ADDR' install -r $APK"
  # -s "$PHONE_ADDR" disambiguates: Android's Wireless debugging mDNS
  # auto-discovery can register the same physical phone a second time
  # under an adb-tls-connect._tcp name alongside this explicit IP:port
  # connection, and adb refuses to pick one on its own ("more than one
  # device/emulator") without -s naming which transport to use.
