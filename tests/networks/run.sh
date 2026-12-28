#!/bin/sh
# Plays one game between two clients on separate networks through the relay
# (see compose.yaml). Run from the repository root after
# `docker build --target bin --output bin .`, or use `make e2e-networks`.
# SKIP_BUILD=1 uses the images already built.
set -eu
cd "$(dirname "$0")"
compose() { docker compose -f compose.yaml "$@"; }
cleanup() { compose down --volumes --remove-orphans > /dev/null 2>&1 || true; }
trap cleanup EXIT
rm -rf out && mkdir -p out
if [ "${SKIP_BUILD:-}" != 1 ]; then
  compose build
fi
compose up -d --wait relay
compose up -d host
# The homes really are apart: the guest's network knows the relay, and
# neither the host nor anything beyond.
compose run --rm --no-deps --entrypoint sh guest -c \
  'getent hosts relay > /dev/null && ! getent hosts host && ! getent hosts github.com' \
  || { echo "the guest's network isn't isolated" >&2; exit 1; }
status=0
compose run --rm --no-deps guest || status=$?
host=$(docker wait "$(compose ps -aq host)")
compose logs relay host > out/logs.txt 2>&1 || true
if [ "$status" != 0 ] || [ "$host" != 0 ]; then
  echo "guest exited $status, host $host; see tests/networks/out/logs.txt" >&2
  exit 1
fi
echo "host and guest heard each other through the relay; screenshots in tests/networks/out/"
