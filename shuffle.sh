#!/usr/bin/env bash
# Runs the tests in a random order, to find tests that only pass because of what ran before them.
#
#   ./shuffle.sh            a new random seed
#   ./shuffle.sh 4242       replay a seed that failed (the failing run prints it)
#
# Go: every package's tests (and the order of the tests inside it) are shuffled with `go test -shuffle`.
# Web: the files that need no server are shuffled test by test. The ones that drive the real server (they list
# TODONE_TEST_BASE) tell one story per file, so only the order of those files is shuffled, not the tests within them.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
seed="${1:-$(( (RANDOM << 15 | RANDOM) % 1000000000 + 1 ))}"
echo "▸ seed $seed (replay with: ./shuffle.sh $seed)"
status=0

echo "▸ Go"
./test.sh -shuffle="$seed" ./... || { echo "Go failed with seed $seed"; status=1; }

echo "▸ web, tests in files that need no server"
mapfile -t pure < <(cd web && grep -L TODONE_TEST_BASE -r tests --include='*.test.ts' | sort)
./test-web.sh --sequence.shuffle.files --sequence.shuffle.tests --sequence.seed="$seed" "${pure[@]}" || { echo "web (pure) failed with seed $seed"; status=1; }

echo "▸ web, files that drive the server (file order only)"
mapfile -t backed < <(cd web && grep -l TODONE_TEST_BASE -r tests --include='*.test.ts' | sort)
./test-web.sh --sequence.shuffle.files --sequence.seed="$seed" "${backed[@]}" || { echo "web (server) failed with seed $seed"; status=1; }
exit $status
