#!/usr/bin/env bash
# Builds the PWA, starts a throwaway Postgres and the real server serving it,
# and drives the app in headless Chrome (see e2e/main.go).
#
#   ./e2e.sh
#
# Needs sudo docker (override DOCKER=docker), Go, and /usr/bin/google-chrome.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

DOCKER=${DOCKER:-sudo docker}
PG_PORT=${PG_PORT:-25435}
API_PORT=${API_PORT:-8198}
NAME=todone-e2e-pg-$$
TMP=$(mktemp -d)
SERVER_PID=""

cleanup() {
  [ -n "${E2E_LOG:-}" ] && tail -30 "$TMP/server.log" >&2 || true
  [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null || true
  $DOCKER rm -f "$NAME" >/dev/null 2>&1 || true
  rm -rf "$TMP"
}
trap cleanup EXIT
. ./sweep.sh
sweep todone-e2e-pg # any left by a run that was killed

[ -n "${E2E_SKIP_BUILD:-}" ] || ./web.sh npm run build >/dev/null # check.sh has built it already

$DOCKER run -d --name "$NAME" -e POSTGRES_PASSWORD=todone-test-only -e POSTGRES_DB=todone_test \
  -p "127.0.0.1:${PG_PORT}:5432" --tmpfs /var/lib/postgresql/data postgres:16-alpine >/dev/null
for _ in $(seq 1 60); do
  $DOCKER exec "$NAME" psql -U postgres -d todone_test -tAc 'select 1' >/dev/null 2>&1 && break
  sleep 1
done

export PGHOST=127.0.0.1 PGPORT="$PG_PORT" PGUSER=postgres PGPASSWORD=todone-test-only PGDATABASE=todone_test PGSSLMODE=disable
go build -o "$TMP/testserver" ./cmd/testserver
"$TMP/testserver" -port "$API_PORT" -users sam,kim,lee -app static/app -pages static > "$TMP/ready.json" 2> "$TMP/server.log" &
SERVER_PID=$!
for _ in $(seq 1 50); do [ -s "$TMP/ready.json" ] && break; sleep 0.2; done
[ -s "$TMP/ready.json" ] || { echo "server did not start:"; cat "$TMP/server.log"; exit 1; }

export E2E_BASE="http://127.0.0.1:${API_PORT}"
E2E_TOKEN=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["users"]["sam"]["token"])' "$TMP/ready.json")
export E2E_TOKEN
E2E_TOKEN_KIM=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["users"]["kim"]["token"])' "$TMP/ready.json")
export E2E_TOKEN_KIM
E2E_TOKEN_LEE=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["users"]["lee"]["token"])' "$TMP/ready.json")
export E2E_TOKEN_LEE
(cd e2e && go run . 2>&1 | grep -v "could not unmarshal")
