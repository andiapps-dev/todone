#!/usr/bin/env bash
# Builds the PWA, starts a throwaway Postgres and the real server serving it, and runs the Playwright tests in
# web-safari/ against it in WebKit (Safari's engine). Playwright and its browser live in a container.
#
#   ./safari.sh                       both devices
#   ./safari.sh --project=iphone      extra args go to playwright test
#
# Needs sudo docker (override DOCKER=docker) and Go. The first run downloads the Playwright image (about 2 GB).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

DOCKER=${DOCKER:-sudo docker}
PG_PORT=${PG_PORT:-25436}
API_PORT=${API_PORT:-8197}
# The browser in the image must match the library, so the version comes from web-safari/package.json.
VERSION=$(python3 -c 'import json; print(json.load(open("web-safari/package.json"))["devDependencies"]["@playwright/test"])')
IMAGE=${PLAYWRIGHT_IMAGE:-mcr.microsoft.com/playwright:v${VERSION}-noble}
NAME=todone-safari-pg-$$
TMP=$(mktemp -d)
SERVER_PID=""

cleanup() {
  [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null || true
  $DOCKER rm -f "$NAME" >/dev/null 2>&1 || true
  rm -rf "$TMP"
}
trap cleanup EXIT
. ./sweep.sh
sweep todone-safari-pg # any left by a run that was killed

[ -n "${E2E_SKIP_BUILD:-}" ] || ./web.sh npm run build >/dev/null

$DOCKER run -d --name "$NAME" -e POSTGRES_PASSWORD=todone-test-only -e POSTGRES_DB=todone_test \
  -p "127.0.0.1:${PG_PORT}:5432" --tmpfs /var/lib/postgresql/data postgres:16-alpine >/dev/null
for _ in $(seq 1 60); do
  $DOCKER exec "$NAME" psql -U postgres -d todone_test -tAc 'select 1' >/dev/null 2>&1 && break
  sleep 1
done

export PGHOST=127.0.0.1 PGPORT="$PG_PORT" PGUSER=postgres PGPASSWORD=todone-test-only PGDATABASE=todone_test PGSSLMODE=disable
go build -o "$TMP/testserver" ./cmd/testserver
"$TMP/testserver" -port "$API_PORT" -users sam -app static/app -pages static > "$TMP/ready.json" 2> "$TMP/server.log" &
SERVER_PID=$!
for _ in $(seq 1 50); do [ -s "$TMP/ready.json" ] && break; sleep 0.2; done
[ -s "$TMP/ready.json" ] || { echo "server did not start:"; cat "$TMP/server.log"; exit 1; }
TODONE_USERS=$(python3 -c 'import json,sys; print(json.dumps(json.load(open(sys.argv[1]))["users"]))' "$TMP/ready.json")

CACHE="$HOME/.cache/todone-npm"
mkdir -p "$CACHE" web-safari/node_modules coverage/safari
run() {
  $DOCKER run --rm --network host --ipc host -u "$(id -u):$(id -g)" \
    -e HOME=/tmp -e npm_config_cache=/npmcache -e CI=1 -e REVIEW="${REVIEW:-}" -e TODONE_BASE="http://127.0.0.1:${API_PORT}" -e TODONE_USERS="$TODONE_USERS" \
    -v "$PWD/web-safari:/work" -v "$PWD/coverage/safari:/tmp/results" -v "$CACHE:/npmcache" -w /work "$IMAGE" "$@"
}
# Install again whenever the lock file is newer than what is installed.
[ web-safari/package-lock.json -ot web-safari/node_modules/.package-lock.json ] || run npm ci --no-audit --no-fund >/dev/null
run npx playwright test "$@"
