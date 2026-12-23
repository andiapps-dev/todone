#!/usr/bin/env bash
# Runs the web client's tests, including the ones that drive the real engine
# against the real Go API and a throwaway Postgres:
#
#   ./test-web.sh                      all web tests
#   ./test-web.sh -t "shares a list"   extra args go to vitest
#
# TEST_USERS (comma-separated) and WEB_SRC (a web folder) let skew.sh run an older release's tests against this server.
#
# Needs sudo docker (override with DOCKER=docker) and Go on this machine.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

DOCKER=${DOCKER:-sudo docker}
PG_PORT=${PG_PORT:-25434}
API_PORT=${API_PORT:-8199}
NAME=todone-web-test-pg-$$
TMP=$(mktemp -d)
SERVER_PID=""

cleanup() {
  [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null || true
  $DOCKER rm -f "$NAME" >/dev/null 2>&1 || true
  rm -rf "$TMP"
}
trap cleanup EXIT
. ./sweep.sh
sweep todone-web-test-pg # any left by a run that was killed

$DOCKER run -d --name "$NAME" -e POSTGRES_PASSWORD=todone-test-only -e POSTGRES_DB=todone_test \
  -p "127.0.0.1:${PG_PORT}:5432" --tmpfs /var/lib/postgresql/data postgres:16-alpine >/dev/null
for _ in $(seq 1 60); do
  $DOCKER exec "$NAME" psql -U postgres -d todone_test -tAc 'select 1' >/dev/null 2>&1 && break
  sleep 1
done

export PGHOST=127.0.0.1 PGPORT="$PG_PORT" PGUSER=postgres PGPASSWORD=todone-test-only PGDATABASE=todone_test PGSSLMODE=disable
go build -o "$TMP/testserver" ./cmd/testserver
# sam, kim and lee belong to engine.test.ts; the others are one file each (reminderdevices, helpersync, mejoin, unsaved, windows), so
# files can run in parallel without finding each other's lists.
"$TMP/testserver" -port "$API_PORT" -users "${TEST_USERS:-sam,kim,lee,rex,rita,ruth,nell,omar,opal,otto,mia,max,sol,sky,wes,ana,ben,cai,rhea,remy,rory}" > "$TMP/ready.json" 2> "$TMP/server.log" &
SERVER_PID=$!
for _ in $(seq 1 50); do [ -s "$TMP/ready.json" ] && break; sleep 0.2; done
[ -s "$TMP/ready.json" ] || { echo "test server did not start:"; cat "$TMP/server.log"; exit 1; }

export WEB_NETWORK=host
export TODONE_TEST_BASE="http://127.0.0.1:${API_PORT}"
export TODONE_TEST_USERS
TODONE_TEST_USERS=$(python3 -c 'import json,sys; print(json.dumps(json.load(open(sys.argv[1]))["users"]))' "$TMP/ready.json")
./web.sh npx vitest run "$@"
