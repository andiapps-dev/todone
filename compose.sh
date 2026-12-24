#!/usr/bin/env bash
# CI's "the compose setup starts" step, run here: a clean copy of the committed tree, set up the documented way
# (./setup.sh, docker compose), the server answers /readyz, the admin password signs in and a wrong one does not. The
# commands are read from .github/workflows/ci.yml so the two cannot drift. amd64 only (CI also builds arm64 under
# emulation, which is too slow to repeat here; the Dockerfile has no per-architecture lines).
#
#   ./compose.sh                 (DOCKER=docker where no sudo is needed)
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
DOCKER="${DOCKER:-sudo -n docker}"
tmp="$(mktemp -d)"
cleanup() { (cd "$tmp" && $DOCKER compose down -v >/dev/null 2>&1) || true; sudo -n rm -rf "$tmp" 2>/dev/null || rm -rf "$tmp"; }
trap cleanup EXIT
git archive HEAD . | tar -x -C "$tmp"
# the published tree names a few files differently (Dockerfile.selfhost is published as Dockerfile)
while read -r from to; do
  case "$from" in ''|'#'*) continue ;; esac
  [ -f "$tmp/$from" ] && mv "$tmp/$from" "$tmp/$to"
done < ../todone-web-api-scripts/rename.txt
python3 - "$tmp/.github/workflows/ci.yml" >"$tmp/.compose-step.sh" <<'PY'
import sys, yaml
steps = yaml.safe_load(open(sys.argv[1]))["jobs"]["docker"]["steps"]
print("set -euo pipefail")
print(next(s["run"] for s in steps if s.get("name", "").startswith("Start the documented way")))
PY
# CI's runner calls it "docker"; here that may need sudo.
sed -i "s/\bdocker compose\b/$DOCKER compose/g; s/compose build\b/compose build --pull/" "$tmp/.compose-step.sh" # --pull: CI starts from fresh base images, a stale local one is not a failure of the tree
cd "$tmp"
bash .compose-step.sh
echo "compose setup starts and signs in"
