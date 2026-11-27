#!/usr/bin/env bash
# Runs the whole ToDone test suite, including the Postgres-backed store tests
# and the multi-user simulation, against a throwaway Postgres in Docker.
#
#   ./test.sh                         everything
#   SIM_SEEDS=300 ./test.sh           soak the simulation with more seeds
#   ./test.sh -run TestSimulation -v  extra args go to `go test`
#   SIM_SEED=17 ./test.sh -run TestReplay -v    replay one failing seed
#
# The database is created fresh (in memory) and removed on exit. This host
# needs sudo for docker; override with DOCKER=docker if yours does not.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

DOCKER=${DOCKER:-sudo docker}
PORT=${PORT:-25432}
NAME=todone-test-pg-$$
IMAGE=${PG_IMAGE:-postgres:16-alpine}

cleanup() { $DOCKER rm -f "$NAME" >/dev/null 2>&1 || true; }
trap cleanup EXIT
. ./sweep.sh
sweep todone-test-pg # any left by a run that was killed

$DOCKER run -d --name "$NAME" \
  -e POSTGRES_PASSWORD=todone-test-only -e POSTGRES_DB=todone_test \
  -p "127.0.0.1:${PORT}:5432" --tmpfs /var/lib/postgresql/data \
  "$IMAGE" >/dev/null

# The image restarts the server once while initialising, so "pg_isready" alone
# is not enough: wait until a real query succeeds.
for _ in $(seq 1 60); do
  $DOCKER exec "$NAME" psql -U postgres -d todone_test -tAc 'select 1' >/dev/null 2>&1 && break
  sleep 1
done

export PGHOST=127.0.0.1 PGPORT="$PORT" PGUSER=postgres PGPASSWORD=todone-test-only \
       PGDATABASE=todone_test PGSSLMODE=disable

if [ "$#" -eq 0 ]; then set -- ./...; fi
go test -count=1 "$@"
