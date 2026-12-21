#!/usr/bin/env bash
# Photographs the app's screens on a phone-sized browser with realistic data:
#
#   ./shots.sh /some/dir [light|dark]
#
# Builds the app, starts a throwaway Postgres and the real server, seeds data
# through the API, and writes PNGs. Needs sudo docker, Go and google-chrome.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
OUT=${1:?usage: shots.sh <output-dir> [light|dark]}
SCHEME=${2:-light}
DOCKER=${DOCKER:-sudo docker}
PG_PORT=${PG_PORT:-55437}
API_PORT=${API_PORT:-8197}
NAME=todone-shots-pg-$$
TMP=$(mktemp -d)
SERVER_PID=""
cleanup() { [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null || true; $DOCKER rm -f "$NAME" >/dev/null 2>&1 || true; rm -rf "$TMP"; }
trap cleanup EXIT

./web.sh npm run build >/dev/null
$DOCKER run -d --name "$NAME" -e POSTGRES_PASSWORD=todone-test-only -e POSTGRES_DB=todone_test -p "127.0.0.1:${PG_PORT}:5432" --tmpfs /var/lib/postgresql/data postgres:16-alpine >/dev/null
for _ in $(seq 1 60); do $DOCKER exec "$NAME" psql -U postgres -d todone_test -tAc 'select 1' >/dev/null 2>&1 && break; sleep 1; done
export PGHOST=127.0.0.1 PGPORT="$PG_PORT" PGUSER=postgres PGPASSWORD=todone-test-only PGDATABASE=todone_test PGSSLMODE=disable
go build -o "$TMP/testserver" ./cmd/testserver
"$TMP/testserver" -port "$API_PORT" -users sam,kim,olga,lee,vera -app static/app -pages static > "$TMP/ready.json" 2> "$TMP/server.log" &
SERVER_PID=$!
for _ in $(seq 1 50); do [ -s "$TMP/ready.json" ] && break; sleep 0.2; done
tok() { python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["users"][sys.argv[2]]["token"])' "$TMP/ready.json" "$1"; }
E2E_TOKEN="$(tok sam)"
E2E_TOKEN_KIM="$(tok kim)"
E2E_TOKEN_OLGA="$(tok olga)"
E2E_TOKEN_LEE="$(tok lee)"
E2E_TOKEN_VERA="$(tok vera)"
export E2E_BASE="http://127.0.0.1:${API_PORT}" E2E_TOKEN E2E_TOKEN_KIM E2E_TOKEN_OLGA E2E_TOKEN_LEE E2E_TOKEN_VERA
(cd e2e/shots && go run . "$OUT" "$SCHEME" 2>&1 | grep -v "could not unmarshal")
