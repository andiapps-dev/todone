#!/usr/bin/env bash
# Runs each fuzz target for a while: ./fuzz.sh [seconds per target, default 20]
# The targets feed arbitrary text to the parsers people type or dictate into (dates, repeats, voice). Anything they
# find is saved under testdata/fuzz/ in that package and from then on runs as an ordinary test, so commit it.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
secs="${1:-20}"
grep -rl --include='fuzz_test.go' 'func Fuzz' internal | sort | while read -r file; do
	pkg="./$(dirname "$file")"
	for target in $(grep -o '^func Fuzz[A-Za-z0-9_]*' "$file" | cut -d' ' -f2); do
		echo "▸ $pkg $target (${secs}s)"
		go test "$pkg" -run '^$' -fuzz "^${target}\$" -fuzztime "${secs}s"
	done
done
