#!/usr/bin/env bash
set -euo pipefail

# Compare with the exact PR base. Buf needs the schema and its module config,
# and can read them without cloning a checkout owned by another user.
base=$(mktemp -d)
git archive "$BASE_SHA" buf.yaml proto | tar -x -C "$base"
docker compose run --rm -T -v "$base:/base:ro" dev buf breaking --against /base
