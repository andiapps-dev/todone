#!/usr/bin/env bash
# Runs an OLDER release's web client tests (the ones that drive its real sync engine) against THIS tree's server and a
# fresh database. Phones keep the web app they last loaded for a while after a release, so the server has to keep
# answering the previous client correctly; this is that promise as a test.
#
#   ./skew.sh v1.32.2                   the release tag, in this repository
#   ./skew.sh v1.32.2 /path/to/repo     the tag is in another repository whose root is the app (for example the published history)
#
# A failure means the previous release's client would break against this server: change the server to stay compatible,
# or (rarely, and on purpose) release the break in two steps, as docs say about migrations. Needs sudo docker and Go.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
TAG="${1:?usage: $0 <release tag> [repository]}"
REPO="${2:-$PWD}"

git -C "$REPO" rev-parse -q --verify "refs/tags/$TAG^{commit}" >/dev/null || { echo "no tag $TAG in $REPO" >&2; exit 1; }
# The old tree is read with git, wherever the app sits in that repository.
TREE="$(git -C "$REPO" ls-tree -r --name-only "$TAG")"
PREFIX="$(grep -m1 -E '(^|/)web/package\.json$' <<<"$TREE" | sed 's#web/package\.json$##')"
[ -n "$PREFIX" ] || [ "$(git -C "$REPO" ls-tree --name-only "$TAG" web/package.json)" = "web/package.json" ] || { echo "no web/package.json in $TAG" >&2; exit 1; }

OLD="$(mktemp -d)"
trap 'rm -rf "$OLD"' EXIT
STRIP=0; [ -z "$PREFIX" ] || STRIP="$(tr -cd / <<<"$PREFIX" | wc -c)"
git -C "$REPO" archive "$TAG" "${PREFIX}web" | tar -x -C "$OLD" --strip-components="$STRIP"
USERS="$(git -C "$REPO" show "$TAG:${PREFIX}test-web.sh" | grep -o -- '-users [^ ]*' | head -1 | cut -d' ' -f2 | tr -d '"')"
USERS="${USERS%% *}"
# Newer releases write the list as ${TEST_USERS:-sam,kim,...}: the list is the default after ":-".
case "$USERS" in *':-'*) USERS="${USERS#*:-}"; USERS="${USERS%%\}*}" ;; esac
FILES=()
while IFS= read -r f; do FILES+=("tests/${f#"$OLD/web/tests/"}"); done < <(grep -rl TODONE_TEST_BASE "$OLD/web/tests" | sort)
[ ${#FILES[@]} -gt 0 ] || { echo "no server-backed tests found in $TAG" >&2; exit 1; }
echo "▸ running $TAG's ${#FILES[@]} server-backed test files against this tree's server"
WEB_SRC="$OLD/web" TEST_USERS="$USERS" ./test-web.sh "${FILES[@]}"
