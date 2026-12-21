#!/bin/sh
# Writes .env with a random database password and a random password for the first administrator, and prints that password. Safe to run again: it never overwrites an existing .env.
#   ./setup.sh [address]      address is what people will type, e.g. https://todone.example.org (default http://localhost:8110)
set -eu
cd "$(dirname "$0")"
if [ -e .env ]; then
  echo ".env already exists; leaving it alone."
  exit 0
fi
pw=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')
admin_pw=$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')
base=${1:-http://localhost:8110}
sed -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$pw|" -e "s|^BASE_URL=.*|BASE_URL=$base|" \
    -e "s|^ADMIN_PASSWORD=.*|ADMIN_PASSWORD=$admin_pw|" .env.example > .env
chmod 600 .env
case "$base" in
  https://*) sed -i.bak -e "s|^TRUST_PROXY=.*|TRUST_PROXY=true|" .env && rm -f .env.bak ;;
esac
echo "Wrote .env. Next:  docker compose up -d"
echo
echo "Then open $base and sign in:"
echo "    username  admin"
echo "    password  $admin_pw"
echo "(The password is also in .env, and is only used the first time the server starts. Change it under Settings.)"
