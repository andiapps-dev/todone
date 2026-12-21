#!/usr/bin/env bash
# The per-mutant command for mutate-auth.sh (go-mutesting calls it once per mutant; see mutate.sh).
# Puts the mutant in place, runs the sign-in tests of internal/auth AND the HTTP-level ones in internal/api that drive it
# (local accounts, OIDC, sessions, security), restores the file, and reports: exit 0 = a test noticed (killed),
# 1 = no test noticed (survived), 2 = the mutant did not compile (skipped).
: "${MUTATE_CHANGED:?}" "${MUTATE_ORIGINAL:?}"
diff_text="$(diff -u "$MUTATE_ORIGINAL" "$MUTATE_CHANGED")"
mv "$MUTATE_ORIGINAL" "$MUTATE_ORIGINAL.tmp"
cp "$MUTATE_CHANGED" "$MUTATE_ORIGINAL"
restore() { [ -f "$MUTATE_ORIGINAL.tmp" ] && mv "$MUTATE_ORIGINAL.tmp" "$MUTATE_ORIGINAL"; }
trap 'restore; exit 2' HUP INT TERM

names="$(cd internal && grep -h '^func Test' auth/*_test.go api/local_test.go api/localfixes_test.go api/oidc_test.go \
  api/oidc_failures_test.go api/security_test.go api/expiry_test.go | sed 's/^func \(Test[A-Za-z0-9_]*\).*/\1/' | paste -sd'|')"
out="$(go test -count=1 -failfast -timeout "${MUTATE_TIMEOUT:-120}s" -run "^($names)\$" ./internal/auth ./internal/api 2>&1)"
rc=$?
restore
if [ $rc -eq 0 ]; then echo "$diff_text"; exit 1; fi
if grep -q -E '\[build failed\]|\[setup failed\]' <<<"$out"; then exit 2; fi
exit 0
