#!/usr/bin/env bash
# The vulnerability checks GitHub's Security workflow runs, so a new advisory shows up here before a push instead of
# failing CI afterwards (they depend on today's advisory list, not only on our code): ./audit.sh
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
echo "▸ govulncheck (Go: only vulnerabilities the code can reach)"
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
echo "▸ npm audit: web"
./web.sh npm audit --audit-level=high
echo "▸ npm audit: web-safari"
WEB_SRC="$PWD/web-safari" ./web.sh npm audit --audit-level=high
echo "audit clean"
