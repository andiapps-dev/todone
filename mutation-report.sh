#!/usr/bin/env bash
# Turns a go-mutesting log into a short markdown report: the score, and the diff of every mutant no test noticed.
# Exits 1 when any survived and is not listed in mutation-accepted.txt (one checksum per line, with a reason after it).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
log="${1:?usage: $0 <log> [file name]}"
what="${2:-internal/auth}"
killed=$(grep -c '^PASS ' "$log" || true)
survived=$(grep -c '^FAIL ' "$log" || true)
total=$((killed + survived))
echo "### Mutation testing of $what"
echo
if [ "$total" -eq 0 ]; then echo "No mutants were run."; exit 1; fi
echo "$killed of $total mutants were noticed by a test ($((100 * killed / total))%)."
unaccepted=0
while read -r sum; do
  if grep -q -s "^${sum}" mutation-accepted.txt 2>/dev/null; then continue; fi
  unaccepted=$((unaccepted + 1))
done < <(grep '^FAIL ' "$log" | sed -E 's/.*checksum ([0-9a-f]+).*/\1/')
echo "$survived survived, $unaccepted of them not yet read and accepted (mutation-accepted.txt)."
echo
echo '<details><summary>Survivors</summary>'
echo
echo '```diff'
awk '/^Mutate /{on=1; next} !on{next}
  /^(PASS|SKIP) /{buf=""; next}
  /^FAIL /{print buf $0; print ""; buf=""; next}
  /^-+$/{buf=""; next}
  {buf=buf $0 "\n"}' "$log" | head -300
echo '```'
echo '</details>'
[ "$unaccepted" -eq 0 ]
