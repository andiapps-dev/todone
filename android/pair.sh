#!/usr/bin/env bash
set -euo pipefail

# One-time wireless-debugging pairing - works the same for the phone or a
# paired Wear OS watch (Settings > Developer options > Wireless debugging >
# Pair device with pairing code on either device; tap the build number
# under Settings > About to unlock Developer options first if it's not
# there yet). Shows an IP:port (different from the main connect port used
# by install.sh/install-wear.sh) and a 6-digit code — pass both here.
#
# Usage: ./pair.sh <device-ip>:<pairing-port> <6-digit-code>

cd "$(dirname "${BASH_SOURCE[0]}")"

IMAGE="todone-android-build"
PAIR_ADDR="${1:-}"
CODE="${2:-}"

if [[ -z "$PAIR_ADDR" || -z "$CODE" ]]; then
  echo "Usage: ./pair.sh <phone-ip>:<pairing-port> <6-digit-code>" >&2
  exit 1
fi

sudo docker run --rm --network host \
  -v "$PWD":/workspace \
  -w /workspace \
  -e HOME=/workspace \
  "$IMAGE" \
  bash -c "adb pair '$PAIR_ADDR' '$CODE'"
