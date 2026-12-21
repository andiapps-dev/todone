#!/bin/sh
# Writes .env with a random database password. Safe to run again: it never overwrites an existing .env.
#   ./setup.sh [address]      address is what people will type, e.g. https://todone.example.org (default http://localhost:8110)
set -eu
cd "$(dirname "$0")"
if [ -e .env ]; then
  echo ".env already exists; leaving it alone."
  exit 0
fi
pw=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')
base=${1:-http://localhost:8110}
sed -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$pw|" -e "s|^BASE_URL=.*|BASE_URL=$base|" .env.example > .env
chmod 600 .env
case "$base" in
  https://*) sed -i.bak -e "s|^TRUST_PROXY=.*|TRUST_PROXY=true|" .env && rm -f .env.bak ;;
esac
echo "Wrote .env. Next:  docker compose up -d    "
echo "Then open $base and follow the setup link printed by:  docker compose logs app"
