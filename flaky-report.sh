#!/usr/bin/env bash
# Lists the tests that failed and then passed on a retry, from Playwright's logs: ./flaky-report.sh coverage/safari/*.log
# A retry that rescues a test hides a real problem (an order dependence, a missed wait, a slow page), and nothing else
# says so, so this makes it loud: a section in the output, a warning annotation on GitHub, and a job summary.
# Exits 0 either way; the point is to be seen. Writes the list to coverage/flaky.txt.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")" || exit
mkdir -p coverage
: > coverage/flaky.txt
for log in "$@"; do
  [ -f "$log" ] || continue
  # After a line like "  2 flaky", Playwright lists each one as "    [profile] › file:line › name".
  awk '/^ +[0-9]+ flaky *$/ {on=1; next} on && /^ +\[/ {sub(/^ +/, ""); sub(/ [─-]+$/, ""); print; next} on {on=0}' "$log" >>coverage/flaky.txt
done
n=$(wc -l <coverage/flaky.txt | tr -d ' ')
[ "$n" -gt 0 ] || { echo "no test needed a retry"; exit 0; }
echo
echo "FLAKY: $n test(s) failed and then passed on a retry. They are not green, they are unexplained:"
sed 's/^/  /' coverage/flaky.txt
if [ -n "${GITHUB_ACTIONS:-}" ]; then
  while IFS= read -r line; do echo "::warning title=Flaky test::$line passed only on a retry"; done <coverage/flaky.txt
fi
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  { echo "### Flaky tests ($n)"; echo; echo "Each failed, then passed on a retry:"; echo; sed 's/^/- /' coverage/flaky.txt; } >>"$GITHUB_STEP_SUMMARY"
fi
