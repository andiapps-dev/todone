#!/usr/bin/env bash
# Proves that a real installation of an OLDER release survives the trip to this tree: its data is made by that release's
# own server and tests, dumped and restored the way docs/SELF-HOSTING.md says (pg_dump, psql), and then served by THIS
# tree's server, which has to apply the newer migrations over it. Everyone's sync data must come back unchanged and the
# old sign-in sessions must still work.
#
#   ./upgrade.sh v1.30.0                    the release tag, in this repository
#   ./upgrade.sh v1.30.0 /path/to/repo      the tag is in another repository whose root is the app (the published history)
#
# What it cannot show: data shapes the old tests never create, or a production database's size and age.
# Needs sudo docker (DOCKER=docker where no sudo is needed) and Go.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
TAG="${1:?usage: $0 <release tag> [repository]}"
REPO="${2:-$PWD}"
DOCKER=${DOCKER:-sudo -n docker}
PG_PORT=${PG_PORT:-25435}
API_PORT=${API_PORT:-8198}

git -C "$REPO" rev-parse -q --verify "refs/tags/$TAG^{commit}" >/dev/null || { echo "no tag $TAG in $REPO" >&2; exit 1; }
TREE="$(git -C "$REPO" ls-tree -r --name-only "$TAG")"
PREFIX="$(grep -m1 -E '(^|/)web/package\.json$' <<<"$TREE" | sed 's#web/package\.json$##')"
STRIP=0; [ -z "$PREFIX" ] || STRIP="$(tr -cd / <<<"$PREFIX" | wc -c)"

NAME=todone-upgrade-pg-$$
TMP="$(mktemp -d)"
SERVER_PID=""
cleanup() {
  [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null || true
  # shellcheck disable=SC2086
  $DOCKER rm -f "$NAME" >/dev/null 2>&1 || true
  rm -rf "$TMP"
}
trap cleanup EXIT
. ./sweep.sh
sweep todone-upgrade-pg

echo "▸ extracting $TAG and building its server"
mkdir "$TMP/old"
git -C "$REPO" archive "$TAG" ${PREFIX:+"$PREFIX"} | tar -x -C "$TMP/old" --strip-components="$STRIP"
USERS="$(git -C "$REPO" show "$TAG:${PREFIX}test-web.sh" | grep -o -- '-users [^ ]*' | head -1 | cut -d' ' -f2 | tr -d '"')"
USERS="${USERS%% *}"
# Newer releases write the list as ${TEST_USERS:-sam,kim,...}: the list is the default after ":-".
case "$USERS" in *':-'*) USERS="${USERS#*:-}"; USERS="${USERS%%\}*}" ;; esac
(cd "$TMP/old" && go build -o "$TMP/old-testserver" ./cmd/testserver)
go build -o "$TMP/new-testserver" ./cmd/testserver

$DOCKER run -d --name "$NAME" -e POSTGRES_PASSWORD=todone-test-only -e POSTGRES_DB=todone_test \
  -p "127.0.0.1:${PG_PORT}:5432" --tmpfs /var/lib/postgresql/data postgres:16-alpine >/dev/null
for _ in $(seq 1 60); do
  $DOCKER exec "$NAME" psql -U postgres -d todone_test -tAc 'select 1' >/dev/null 2>&1 && break
  sleep 1
done
export PGHOST=127.0.0.1 PGPORT="$PG_PORT" PGUSER=postgres PGPASSWORD=todone-test-only PGSSLMODE=disable
export PGDATABASE=todone_test

start() { # start <binary> <users> <ready file>: run a test server, wait for it
  "$1" -port "$API_PORT" -users "$2" >"$3" 2>"$3.log" &
  SERVER_PID=$!
  for _ in $(seq 1 100); do [ -s "$3" ] && return 0; sleep 0.2; done
  echo "server did not start:"; cat "$3.log"; exit 1
}
stop() { kill "$SERVER_PID"; wait "$SERVER_PID" 2>/dev/null || true; SERVER_PID=""; }
pulls() { # pulls <ready file> <out dir>: everything each person can see, as their own session sees it
  mkdir -p "$2"
  python3 - "$1" "$2" "http://127.0.0.1:$API_PORT" <<'PY'
import json, sys, urllib.request
ready, out, base = sys.argv[1:4]
for name, s in json.load(open(ready))["users"].items():
    req = urllib.request.Request(base + "/api/sync/pull", data=json.dumps({"cursors": {}}).encode(),
        headers={"Cookie": "todone_session=" + s["token"], "Origin": base, "Content-Type": "application/json"})
    with urllib.request.urlopen(req) as r:
        open(f"{out}/{name}.json", "w").write(r.read().decode())
PY
}

echo "▸ filling a database with $TAG's own server and tests"
start "$TMP/old-testserver" "$USERS" "$TMP/old-ready.json"
FILES=()
while IFS= read -r f; do FILES+=("tests/${f#"$TMP/old/web/tests/"}"); done < <(grep -rl TODONE_TEST_BASE "$TMP/old/web/tests" | sort)
TODONE_TEST_USERS="$(python3 -c 'import json,sys; print(json.dumps(json.load(open(sys.argv[1]))["users"]))' "$TMP/old-ready.json")" \
  TODONE_TEST_BASE="http://127.0.0.1:$API_PORT" WEB_NETWORK=host WEB_SRC="$TMP/old/web" \
  ./web.sh npx vitest run "${FILES[@]}" >"$TMP/old-tests.log" 2>&1 || echo "  (some of $TAG's own tests failed; the data they made is still used. See skew.sh notes.)"
pulls "$TMP/old-ready.json" "$TMP/before"
stop

echo "▸ backing up and restoring as docs/SELF-HOSTING.md says"
$DOCKER exec "$NAME" pg_dump -U postgres todone_test >"$TMP/dump.sql"
$DOCKER exec "$NAME" psql -U postgres -tAc 'create database todone_restored_test' >/dev/null
$DOCKER exec -i "$NAME" psql -U postgres -v ON_ERROR_STOP=1 -q todone_restored_test <"$TMP/dump.sql" >/dev/null
before_n="$($DOCKER exec "$NAME" psql -U postgres -tAc 'select count(*) from schema_migrations' todone_restored_test)"

echo "▸ starting THIS tree's server on the restored database"
export PGDATABASE=todone_restored_test
start "$TMP/new-testserver" "$USERS" "$TMP/new-ready.json"
# The new server made its own sessions; ask with the OLD ones, which are in the restored data.
pulls "$TMP/old-ready.json" "$TMP/after"
stop
after_n="$($DOCKER exec "$NAME" psql -U postgres -tAc 'select count(*) from schema_migrations' todone_restored_test)"
want_n="$(find internal/store/migrations -name '*.sql' | wc -l)"

echo "▸ comparing"
python3 - "$TMP/before" "$TMP/after" "$before_n" "$after_n" "$want_n" <<'PY'
import json, os, sys
before, after = sys.argv[1], sys.argv[2]
b, a, w = int(sys.argv[3]), int(sys.argv[4]), int(sys.argv[5])
bad = []
def contained(old, new, path):
    # Everything the old server said must still be said, with the same value; a newer server may say more.
    if isinstance(old, dict):
        if not isinstance(new, dict): bad.append(path + ": was an object"); return
        for k, v in old.items():
            if k not in new: bad.append(f"{path}.{k}: gone")
            else: contained(v, new[k], f"{path}.{k}")
    elif isinstance(old, list):
        if not isinstance(new, list) or len(new) != len(old): bad.append(f"{path}: {len(old)} items became {len(new) if isinstance(new, list) else 'something else'}"); return
        for i, (x, y) in enumerate(zip(old, new)): contained(x, y, f"{path}[{i}]")
    elif old != new: bad.append(f"{path}: {old!r} became {new!r}")
total = 0
for f in sorted(os.listdir(before)):
    o = json.load(open(f"{before}/{f}")); n = json.load(open(f"{after}/{f}"))
    total += len(json.dumps(o))
    contained(o, n, f[:-5])
if total < 2000: bad.append(f"the old release made almost no data ({total} bytes), so this proves little")
if a != w: bad.append(f"{a} migrations recorded after the upgrade, {w} expected")
print(f"  {len(os.listdir(before))} people, {total} bytes of sync data, migrations {b} -> {a}")
if bad:
    print("FAILED:"); [print("  " + x) for x in bad[:30]]; sys.exit(1)
print("upgrade ok: restored data, old sessions and all sync data came through unchanged")
PY
