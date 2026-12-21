# shellcheck shell=bash
# Sourced by the test scripts. Each starts a throwaway database named for its own process and removes it on the way out,
# but a script that is killed outright (or whose terminal goes) never gets there. So before starting one, remove any of
# its kind whose script is no longer running.
#
#   sweep todone-test-pg
sweep() {
  local name
  for name in $($DOCKER ps -a --filter "name=^$1-[0-9]+$" --format '{{.Names}}' 2>/dev/null); do
    [ -d "/proc/${name##*-}" ] || $DOCKER rm -f "$name" >/dev/null 2>&1 || true
  done
}
