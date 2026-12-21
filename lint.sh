#!/usr/bin/env bash
# Lints every script with shellcheck and actionlint on the workflows (which also shellchecks the `run:` blocks in them).
# Both run in containers, so nothing needs installing: ./lint.sh      (DOCKER=docker where no sudo is needed)
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
DOCKER="${DOCKER:-sudo -n docker}"
echo "▸ shellcheck"
# shellcheck disable=SC2086
$DOCKER run --rm -v "$PWD:/mnt:ro" -w /mnt koalaman/shellcheck-alpine:stable sh -c 'shellcheck -x -S warning $(find . -maxdepth 2 -name "*.sh" -type f)'
echo "▸ actionlint"
# shellcheck disable=SC2086
$DOCKER run --rm -v "$PWD:/mnt:ro" -w /mnt rhysd/actionlint:latest .github/workflows/*.yml
echo "lint clean"
