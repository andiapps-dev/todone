#!/usr/bin/env bash
# Mutation testing for the server's Go code: makes small deliberate breakages of a source file and reports which
# ones no test noticed (see docs/TESTING.md).
#
#   ./mutate.sh internal/merge/merge.go        one file (a few minutes at most; keep it to one file)
#   ./mutate.sh internal/recur/duedate.go
#
# SAFETY: the tool rewrites source files in place, so this script NEVER runs it on your checkout. It copies the Go
# module to a throwaway directory, mutates and tests the copy, and deletes it. Afterwards it checks that your real
# tree is byte-for-byte what it was before, and fails loudly if not. Mutated code therefore cannot be committed.
#
# Only code that needs no database is practical today (internal/merge, recur, when, hlc, fracindex, voice).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
[ $# -eq 1 ] || { echo "usage: $0 internal/<package>/<file>.go" >&2; exit 2; }
target=$1
case "$target" in internal/*.go) ;; *) echo "give a path like internal/merge/merge.go" >&2; exit 2 ;; esac
case "$target" in *_test.go) echo "mutate the code, not its tests" >&2; exit 2 ;; esac
[ -f "$target" ] || { echo "no such file: $target" >&2; exit 2; }

tools=${TODONE_TOOLS:-$HOME/.cache/todone-tools}
mkdir -p "$tools"
if [ ! -x "$tools/go-mutesting" ]; then
  echo "installing go-mutesting into $tools ..."
  GOBIN="$tools" go install github.com/avito-tech/go-mutesting/cmd/go-mutesting@latest
fi

# What the real tree looks like now: every tracked change and every untracked file, by content.
fingerprint() {
  { git status --porcelain=v1 -uall -- . ; git diff HEAD -- . ; git ls-files -o --exclude-standard -z -- . | xargs -0 -r sha256sum; } | sha256sum
}
before=$(fingerprint)

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# web/testdata is needed: internal/vectors compares what the Go code generates with it, which kills most mutants.
rsync -a --include web/ --include 'web/testdata/***' --exclude 'web/*' --exclude .git --exclude android --exclude e2e --exclude coverage --exclude static ./ "$work/"

# MUTATE_LOG=/some/file keeps the full output (with the diff of every mutant) instead of only the summary.
log=${MUTATE_LOG:-/dev/null}
# MUTATE_EXEC=<script in this folder> replaces the default per-mutant command (mutate-auth.sh uses it to run database tests).
exec_args=()
[ -z "${MUTATE_EXEC:-}" ] || exec_args=(--exec "$work/$MUTATE_EXEC")
(cd "$work" && "$tools/go-mutesting" --verbose --exec-timeout="${MUTATE_TIMEOUT:-60}" "${exec_args[@]}" "$target" 2>&1 | tee "$log" | tail -n 5) || true

after=$(fingerprint)
if [ "$before" != "$after" ]; then
  echo "FAIL: your working tree changed while mutating. Do NOT commit; inspect with 'git status' and 'git diff'." >&2
  exit 1
fi
echo "your working tree is untouched."
