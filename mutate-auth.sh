#!/usr/bin/env bash
# Mutation testing of the sign-in code (internal/auth), the part where a missed bug is a security hole.
#
#   ./mutate-auth.sh                        every file in internal/auth (an hour or more)
#   ./mutate-auth.sh internal/auth/throttle.go
#
# Unlike mutate.sh alone, the tests that notice a mutant here need Postgres (the HTTP-level sign-in tests in
# internal/api), so this starts a throwaway database, like test.sh, and mutate.sh runs mutate-exec-auth.sh for each
# mutant. Writes survivors to coverage/mutation-auth.log. Never touches your checkout (see mutate.sh).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
DOCKER=${DOCKER:-sudo -n docker}
PORT=${PORT:-25436}
NAME=todone-mutate-pg-$$
cleanup() { $DOCKER rm -f "$NAME" >/dev/null 2>&1 || true; }
trap cleanup EXIT
. ./sweep.sh
sweep todone-mutate-pg
$DOCKER run -d --name "$NAME" -e POSTGRES_PASSWORD=todone-test-only -e POSTGRES_DB=todone_test \
  -p "127.0.0.1:${PORT}:5432" --tmpfs /var/lib/postgresql/data postgres:16-alpine >/dev/null
for _ in $(seq 1 60); do
  $DOCKER exec "$NAME" psql -U postgres -d todone_test -tAc 'select 1' >/dev/null 2>&1 && break
  sleep 1
done
export PGHOST=127.0.0.1 PGPORT="$PORT" PGUSER=postgres PGPASSWORD=todone-test-only PGDATABASE=todone_test PGSSLMODE=disable

if [ $# -gt 0 ]; then files=("$@"); else mapfile -t files < <(find internal/auth -name "*.go" ! -name "*_test.go" | sort); fi
mkdir -p coverage
: > coverage/mutation-auth.log
status=0
for f in "${files[@]}"; do
  echo "▸ $f"
  MUTATE_EXEC=mutate-exec-auth.sh MUTATE_TIMEOUT="${MUTATE_TIMEOUT:-120}" MUTATE_LOG="$PWD/coverage/mutation-auth-$(basename "$f").log" ./mutate.sh "$f" || status=1
  cat "coverage/mutation-auth-$(basename "$f").log" >> coverage/mutation-auth.log
done
exit $status
