#!/usr/bin/env bash
# Measures test coverage for the Go server and the web client and prints one report.
#
#   ./coverage.sh            measure both, print the summary, fail if below the floor
#   ./coverage.sh go         server only
#   ./coverage.sh web        web client only
#
# Output (git-ignored):
#   coverage/summary.txt     the report below
#   coverage/go.html         click-through server coverage, uncovered lines in red
#   coverage/go-uncovered.txt  every uncovered block, file:line, for working through
#   web/coverage/index.html  click-through web coverage
#
# FLOORS: coverage.min holds the lowest acceptable numbers. It is a ratchet: when coverage
# rises, raise the numbers in that file in the same commit, so it can never quietly fall back.
#
# What is counted. Go: every package except the dev tools and test harness (cmd/*, main.go,
# internal/sim, internal/vectors), merged across all test binaries, so a line covered by the
# API tests counts for the store package too. Web: src/**/*.ts and *.svelte from the unit tests.
# The browser suite (./e2e.sh) drives the Svelte screens but is not instrumented, so screens
# show as uncovered here even though the end-to-end flows exercise them.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
what=${1:-all}
mkdir -p coverage

go_report() {
  ./test.sh -coverprofile=coverage/go.raw -coverpkg=./... ./... >coverage/go-test.log 2>&1 || { tail -30 coverage/go-test.log; echo "Go tests failed"; exit 1; }
  # Merge duplicate blocks from the per-package test binaries (a block counts as covered if any
  # binary ran it), drop the dev tools and harness, and write a clean profile.
  { head -1 coverage/go.raw
    awk 'NR>1 { k=$1" "$2; c[k]+=$3 } END { for (k in c) print k" "c[k] }' coverage/go.raw \
      | grep -vE '^todone-web-api/(cmd/|main\.go|internal/sim/|internal/vectors/)' | sort
  } >coverage/go.out
  go tool cover -html=coverage/go.out -o coverage/go.html
  # file:start.col,end.col stmts count  ->  uncovered blocks as file:line
  awk 'NR>1 && $3==0 { split($1,a,":"); split(a[2],b,","); split(b[1],c,"."); sub(/^todone-web-api\//,"",a[1]); print a[1]":"c[1] }' coverage/go.out | sort -t: -k1,1 -k2,2n >coverage/go-uncovered.txt
  awk 'NR>1 { split($1,a,":"); p=a[1]; sub(/\/[^\/]*$/,"",p); sub(/^todone-web-api\/?/,"",p); if(p=="")p="(root)"
             st[p]+=$2; if($3>0) cv[p]+=$2; ts+=$2; if($3>0) tc+=$2 }
       END { for (p in st) printf "  %-26s %5.1f%%  (%d of %d statements)\n", p, 100*cv[p]/st[p], cv[p], st[p]
             printf "TOTAL %.2f\n", 100*tc/ts }' coverage/go.out | sort
}

web_report() {
  ./test-web.sh --coverage >coverage/web-test.log 2>&1 || { tail -30 coverage/web-test.log; echo "web tests failed"; exit 1; }
  python3 - <<'PY'
import json
d = json.load(open('web/coverage/coverage-summary.json'))
rows = {}
for f, v in d.items():
    if f == 'total': continue
    k = f.split('/src/', 1)[1]
    k = k.rsplit('/', 1)[0] if '/' in k else '(src)'
    r = rows.setdefault(k, [0, 0, 0, 0])
    r[0] += v['statements']['covered']; r[1] += v['statements']['total']
    r[2] += v['branches']['covered'];   r[3] += v['branches']['total']
for k in sorted(rows):
    c, t, bc, bt = rows[k]
    print(f"  {k:<26} {100*c/max(t,1):5.1f}%  ({c} of {t} statements, branches {100*bc/max(bt,1):.0f}%)")
t = d['total']
print(f"TOTAL {t['statements']['pct']:.2f}  branches {t['branches']['pct']:.1f}")
PY
}

floor() { grep -E "^$1=" coverage.min | cut -d= -f2; }
# What a total must beat: the floor in coverage.min, plus COVERAGE_HEADROOM points. CI uses the floor alone (the total is
# compared to two decimals: an earlier version rounded to one, so 95.95 to 95.99 passed here as "96.0" and failed on GitHub,
# where the same tests land a few hundredths lower, a few paths depending on the machine). check.sh asks for 0.1 more, so
# a tree that passes there passes on GitHub.
need() { awk -v f="$(floor "$1")" -v h="${COVERAGE_HEADROOM:-0}" 'BEGIN{print f+h}'; }

out=coverage/summary.txt
{
  echo "ToDone test coverage - $(date -u +%Y-%m-%d)"
  if [ "$what" = all ] || [ "$what" = go ]; then
    echo; echo "Server (Go), statements:"
    go_out=$(go_report); echo "$go_out" | grep -v '^TOTAL'
    gt=$(echo "$go_out" | awk '/^TOTAL/{print $2}')
    echo "  ----"; echo "  Server total: ${gt}%   (floor $(floor GO)%)"
    awk -v a="$gt" -v b="$(need GO)" 'BEGIN{exit !(a+0 < b+0)}' && { echo "  BELOW THE FLOOR (needs $(need GO)%)"; echo 1 >coverage/.fail; } || true
  fi
  if [ "$what" = all ] || [ "$what" = web ]; then
    echo; echo "Web client (unit tests), statements:"
    web_out=$(web_report); echo "$web_out" | grep -v '^TOTAL'
    wt=$(echo "$web_out" | awk '/^TOTAL/{print $2}')
    echo "  ----"; echo "  Web total: ${wt}%   (floor $(floor WEB)%)"
    awk -v a="$wt" -v b="$(need WEB)" 'BEGIN{exit !(a+0 < b+0)}' && { echo "  BELOW THE FLOOR (needs $(need WEB)%)"; echo 1 >coverage/.fail; } || true
  fi
} | tee "$out"
if [ -f coverage/.fail ]; then rm coverage/.fail; exit 1; fi
