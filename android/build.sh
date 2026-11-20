#!/usr/bin/env bash
set -euo pipefail

# Builds the phone and watch APKs in Docker.
#
# Usage: ./build.sh [release|debug] [extra gradle args]
#   release (default) - shrunk, not debuggable; what you install day to day
#   debug             - unshrunk, debuggable; for development
# Both are signed with the same key (android/.android/debug.keystore).

cd "$(dirname "${BASH_SOURCE[0]}")"

IMAGE="todone-android-build"

VARIANT="release"
if [[ "${1:-}" == "release" || "${1:-}" == "debug" ]]; then
  VARIANT="$1"
  shift
fi
TASK="assemble$(tr '[:lower:]' '[:upper:]' <<< "${VARIANT:0:1}")${VARIANT:1}"

sudo docker build -t "$IMAGE" .

sudo docker run --rm \
  --user "$(id -u):$(id -g)" \
  -v "$PWD":/workspace \
  -w /workspace \
  -e HOME=/workspace \
  -e GRADLE_USER_HOME=/workspace/.gradle-home \
  "$IMAGE" \
  ./gradlew --no-daemon "$TASK" "$@"

echo
# Path plus size, human readable (du -h reports allocated size rounded up,
# which is close enough to eyeball how big each APK is).
for apk in "app/build/outputs/apk/$VARIANT/app-$VARIANT.apk" "wear/build/outputs/apk/$VARIANT/wear-$VARIANT.apk"; do
  case "$apk" in app/*) label="Phone APK:" ;; *) label="Wear APK: " ;; esac
  printf '%s %s (%s)\n' "$label" "$apk" "$(du -h "$apk" | cut -f1)"
done
