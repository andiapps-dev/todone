#!/usr/bin/env bash
# Runs front-end tooling (node/npm) in a throwaway container, so nothing is
# installed on this machine and everyone gets the same Node.
#
#   ./web.sh npm ci            install exactly what package-lock.json says
#   ./web.sh npm test          unit tests
#   ./web.sh npm run build     build the PWA into static/app/
#   ./web.sh npm run dev       dev server on :5173
#
# Docker needs sudo on this host; override with DOCKER=docker.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
DOCKER=${DOCKER:-sudo docker}
IMAGE=${NODE_IMAGE:-node:22-alpine}
CACHE="$HOME/.cache/todone-npm"
# WEB_SRC is the web folder to work on; skew.sh points it at an older release's.
WEB_SRC="${WEB_SRC:-$PWD/web}"
mkdir -p "$CACHE" static/app
EXTRA=()
[ -n "${WEB_NETWORK:-}" ] && EXTRA+=(--network "$WEB_NETWORK")
[ -t 1 ] && EXTRA+=(-t)
# Only the dev server needs its port; asking for it every time stopped two of these running at once.
[[ "$*" == "npm run dev"* ]] && EXTRA+=(-p 5173:5173)
run() {
  $DOCKER run --rm "${EXTRA[@]}" \
    -u "$(id -u):$(id -g)" -e HOME=/tmp -e npm_config_cache=/npmcache -e CI=1 \
    -e OUT_DIR=/out -e TODONE_API="${TODONE_API:-}" -e TODONE_TEST_BASE="${TODONE_TEST_BASE:-}" -e TODONE_TEST_USERS="${TODONE_TEST_USERS:-}" \
    -v "$WEB_SRC:/work" -v "$PWD/static/app:/out" -v "$CACHE:/npmcache" \
    -w /work "$IMAGE" "$@"
}

# A Docker build deletes node_modules to keep its context small, so
# restore it on demand rather than failing with "vite: not found".
if [ ! -d "$WEB_SRC/node_modules" ] && ! { [ "${1:-}" = npm ] && { [ "${2:-}" = ci ] || [ "${2:-}" = install ]; }; }; then
  run npm ci --prefer-offline --no-audit --no-fund >/dev/null
fi
run "$@"
