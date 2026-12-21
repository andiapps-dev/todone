#!/usr/bin/env bash
# Builds the PWA, starts a throwaway Postgres and the real server serving it, and runs the Playwright tests in
# web-safari/ against it in WebKit (Safari's engine). Playwright and its browser live in a container.
#
#   ./safari.sh                       every device profile, two at a time
#   SAFARI_JOBS=4 SAFARI_CPUS=8 ./safari.sh   faster, when nothing else needs the machine
#   ./safari.sh --project=iphone      extra args go to playwright test; naming a project runs only that, in the open
#
# SAFARI_JOBS is how many profiles run at once, and SAFARI_CPUS how many CPUs each one's browser may use. The defaults
# leave about half of an 8 CPU machine to everything else: four at once starved it.
# Each profile has a server and database of its own (they share nothing), prints into
# coverage/safari/<profile>.log, and that log is shown when it finishes. API_PORT is the first of the ports used.
#
# Needs sudo docker (override DOCKER=docker) and Go. The first run downloads the Playwright image (about 2 GB).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

DOCKER=${DOCKER:-sudo docker}
PG_PORT=${PG_PORT:-25436}
API_PORT=${API_PORT:-8197}
JOBS=${SAFARI_JOBS:-2}
CPUS=${SAFARI_CPUS:-2}
# The browser in the image must match the library, so the version comes from web-safari/package.json.
VERSION=$(python3 -c 'import json; print(json.load(open("web-safari/package.json"))["devDependencies"]["@playwright/test"])')
IMAGE=${PLAYWRIGHT_IMAGE:-mcr.microsoft.com/playwright:v${VERSION}-noble}
NAME=todone-safari-pg-$$
RUN_NAME=todone-safari-run-$$
TMP=$(mktemp -d)
SERVER_PIDS=()
CONTAINERS=("$NAME")

cleanup() {
  $DOCKER rm -f "${CONTAINERS[@]}" >/dev/null 2>&1 || true
  [ ${#SERVER_PIDS[@]} -eq 0 ] || kill "${SERVER_PIDS[@]}" 2>/dev/null || true
  rm -rf "$TMP"
}
trap cleanup EXIT
trap 'exit 130' INT TERM
. ./sweep.sh
sweep todone-safari-pg # any left by a run that was killed
sweep todone-safari-run-[a-z]+

# "" stands for one run of whatever the arguments ask for.
PROFILES=("")
case " $* " in
  *" --project"*) ;;
  *) mapfile -t PROFILES < <(grep -oP "\{ name: '\K[a-z]+(?=')" web-safari/playwright.config.ts) ;;
esac
[ ${#PROFILES[@]} -gt 0 ] || { echo "no projects found in web-safari/playwright.config.ts"; exit 1; }

[ -n "${E2E_SKIP_BUILD:-}" ] || ./web.sh npm run build >/dev/null

$DOCKER run -d --name "$NAME" -e POSTGRES_PASSWORD=todone-test-only -e POSTGRES_DB=todone_test \
  -p "127.0.0.1:${PG_PORT}:5432" --tmpfs /var/lib/postgresql/data postgres:16-alpine >/dev/null
# Asked over TCP: the server Postgres starts while setting itself up answers only on its socket, and then stops.
for _ in $(seq 1 60); do
  $DOCKER exec "$NAME" psql -h 127.0.0.1 -U postgres -d todone_test -tAc 'select 1' >/dev/null 2>&1 && break
  sleep 1
done

export PGHOST=127.0.0.1 PGPORT="$PG_PORT" PGUSER=postgres PGPASSWORD=todone-test-only PGSSLMODE=disable
go build -o "$TMP/testserver" ./cmd/testserver

USERS=()
for i in "${!PROFILES[@]}"; do
  db=todone_test
  if [ -n "${PROFILES[$i]}" ]; then
    db=todone_test_${PROFILES[$i]}
    $DOCKER exec "$NAME" psql -h 127.0.0.1 -U postgres -d todone_test -qc "create database $db" >/dev/null
  fi
  PGDATABASE=$db "$TMP/testserver" -port $((API_PORT + i * 10)) -users sam -local -app static/app -pages static > "$TMP/ready$i.json" 2> "$TMP/server$i.log" &
  SERVER_PIDS+=($!)
  for _ in $(seq 1 50); do [ -s "$TMP/ready$i.json" ] && break; sleep 0.2; done
  [ -s "$TMP/ready$i.json" ] || { echo "server did not start:"; cat "$TMP/server$i.log"; exit 1; }
  USERS+=("$(python3 -c 'import json,sys; print(json.dumps(json.load(open(sys.argv[1]))["users"]))' "$TMP/ready$i.json")")
done

CACHE="$HOME/.cache/todone-npm"
mkdir -p "$CACHE" web-safari/node_modules coverage/safari
# run <profile number> <container name> <command...>. Each profile has its own results folder, because Playwright
# empties the one it is given.
run() {
  local i=$1 name=$2 results="$PWD/coverage/safari/${PROFILES[$1]}"
  shift 2
  mkdir -p "$results"
  $DOCKER run --rm --init --name "$name" --cpus "$CPUS" --network host --ipc host -u "$(id -u):$(id -g)" \
    -e HOME=/tmp -e npm_config_cache=/npmcache -e CI=1 -e SAFARI_RETRIES="${SAFARI_RETRIES:-0}" -e REVIEW="${REVIEW:-}" -e TODONE_BASE="http://127.0.0.1:$((API_PORT + i * 10))" -e TODONE_USERS="${USERS[$i]}" \
    -v "$PWD/web-safari:/work" -v "$results:/tmp/results" -v "$CACHE:/npmcache" -w /work "$IMAGE" "$@"
}
# Install again whenever the lock file is newer than what is installed. Done once, before anything runs side by side.
CONTAINERS+=("$RUN_NAME-install")
[ web-safari/package-lock.json -ot web-safari/node_modules/.package-lock.json ] || run 0 "$RUN_NAME-install" npm ci --no-audit --no-fund >/dev/null

if [ -z "${PROFILES[0]}" ]; then
  CONTAINERS+=("$RUN_NAME-one")
  run 0 "$RUN_NAME-one" npx playwright test "$@"
  exit
fi

echo "running ${PROFILES[*]}, $JOBS at a time ..."
RUNNERS=()
for i in "${!PROFILES[@]}"; do
  p=${PROFILES[$i]}
  CONTAINERS+=("$RUN_NAME-$p")
  # The servers are jobs as well, so they are counted out.
  while [ "$(jobs -rp | wc -l)" -ge $((${#SERVER_PIDS[@]} + JOBS)) ]; do wait -n; done
  (
    rc=0 began=$SECONDS
    run "$i" "$RUN_NAME-$p" npx playwright test --project="$p" "$@" >"coverage/safari/$p.log" 2>&1 || rc=$?
    echo "$rc $((SECONDS - began))" >"$TMP/$p.rc"
  ) &
  RUNNERS+=($!)
done
wait "${RUNNERS[@]}" # not a bare wait: the test servers are background jobs too, and never end

failed=0
for p in "${PROFILES[@]}"; do
  rc=1 took="?"
  [ -f "$TMP/$p.rc" ] && read -r rc took <"$TMP/$p.rc"
  echo
  echo "== $p"
  cat "coverage/safari/$p.log"
  [ "$rc" = 0 ] || failed=1
  echo "== $p: $([ "$rc" = 0 ] && echo ok || echo FAILED) (${took}s)"
done
./flaky-report.sh coverage/safari/*.log
[ "$failed" = 0 ] || echo "SAFARI SPECS FAILED (see FAILED above)"
exit $failed
