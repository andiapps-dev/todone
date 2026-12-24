#!/usr/bin/env bash
# All of a release's checks, side by side: coverage (every server and web test, with the floors), the type check, the
# browser suite, shellcheck/actionlint and a short fuzz. The rest of what CI runs (previous-release client, upgrade, random
# order) needs release tags or a long time, and runs there. It takes about as long as the slowest of the three.
#
#   ./check.sh             what a release needs, in about five minutes
#   ./check.sh --ci-like   also what only CI ran before: the last release's web app against this server (skew.sh), an upgrade
#                          from it (upgrade.sh), one random-order run (shuffle.sh) and the documented compose setup (compose.sh).
#                          The first three need release tags: TAGS_REPO is a
#                          repository that has them (default: this one); the newest tag there is the 'last release'.
#
# Each step's output is in coverage/check-<step>.log. Exits 1 if any step fails.
# Needs what the steps need: sudo docker (override with DOCKER=docker), Go and /usr/bin/google-chrome.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")" || exit

DOCKER=${DOCKER:-sudo docker}
$DOCKER version >/dev/null || exit 1 # if sudo wants a password, it asks once, before anything runs in the background

# Done first, alone. node_modules is restored once if a Docker build removed it (three containers installing it at once would
# trample each other). The web app is built once, and not rebuilt while the others run: the Go server compiles it in.
echo "building the web app ..."
./web.sh true && ./web.sh npm run build >/dev/null || {
  echo "the web app did not build"
  exit 1
}

mkdir -p coverage
export COVERAGE_HEADROOM="${COVERAGE_HEADROOM:-0.1}" # see need() in coverage.sh: a pass here must mean a pass on GitHub
rm -f coverage/check-*.rc
# Ctrl-C (or a kill) stops all of them, and each script then removes its own database. Each step gets a process group of
# its own (set -m): without that, background steps ignore Ctrl-C altogether. They are signalled once, then waited for,
# as a second signal would kill the removing.
set -m
groups=()
stop() {
  trap '' INT TERM
  echo "stopping ..."
  for g in "${groups[@]}"; do kill -TERM -- "-$g" 2>/dev/null; done
  wait 2>/dev/null # quietly: the shell would otherwise list each step it ended
  exit 130
}
trap stop INT TERM

step() {
  local name=$1
  shift
  (
    began=$SECONDS
    "$@" >"coverage/check-$name.log" 2>&1
    echo "$? $((SECONDS - began))" >"coverage/check-$name.rc"
  ) </dev/null &
  groups+=($!)
}

began=$SECONDS
echo "running coverage, the type check, the browser suite, lint, a short fuzz and the vulnerability audit ..."
step format sh -c 'test -z "$(gofmt -l .)" || { gofmt -l .; exit 1; }'
step coverage ./coverage.sh
step types ./web.sh npm run check
step browser env E2E_SKIP_BUILD=1 ./e2e.sh
step lint ./lint.sh
step fuzz ./fuzz.sh 5
step audit ./audit.sh
wait

failed=0
for name in format coverage types browser lint fuzz audit; do
  rc=1 took="?"
  [ -f "coverage/check-$name.rc" ] && read -r rc took <"coverage/check-$name.rc"
  if [ "$rc" = 0 ]; then
    echo "  ok      $name (${took}s)"
  else
    failed=1
    echo "  FAILED  $name (${took}s), last lines of coverage/check-$name.log:"
    tail -n 25 "coverage/check-$name.log" | sed 's/^/          /'
  fi
done
grep -E "total:|Total:" coverage/check-coverage.log
echo "took $((SECONDS - began))s"
if [ "${1:-}" = "--ci-like" ]; then
  # After the parallel steps: these start servers on the same ports as the web tests.
  repo="${TAGS_REPO:-.}"
  last="$(git -C "$repo" tag --list 'v*' --sort=-v:refname | head -1)"
  if [ -z "$last" ]; then
    echo "  SKIPPED skew, upgrade: no release tag in $repo"
  else
    for check in "skew.sh $last $repo" "upgrade.sh $last $repo" "shuffle.sh" "compose.sh"; do
      if ./${check} >"coverage/check-${check%% *}.log" 2>&1; then
        echo "  ok      ${check%% *} (against $last)"
      else
        failed=1
        echo "  FAILED  ${check%% *}, last lines of coverage/check-${check%% *}.log:"
        tail -n 25 "coverage/check-${check%% *}.log" | sed 's/^/          /'
      fi
    done
  fi
fi
# Last, so it is what is read: the verdict on all three (each suite's log has a RESULT line of its own).
if [ "$failed" = 0 ]; then echo "RESULT: all checks passed"; else echo "RESULT: CHECKS FAILED (see FAILED above)"; fi
exit $failed
