#!/usr/bin/env bash
set -euo pipefail

fail() { echo "::error::$1"; exit 1; }
[[ "$RUN_NAME" =~ ^[A-Za-z0-9_-]+$ ]] || fail "run must be a file name like quick"
file="playtest/runs/$RUN_NAME.textproto"
[[ -f "$file" ]] || fail "$file doesn't exist"
# Zero means "use the run file's value" to the command, so a typed
# 0 is rejected here: only a blank input keeps the run file's value.
positive='^([1-9][0-9]*(\.[0-9]+)?|0\.[0-9]*[1-9][0-9]*)$'
args=()
if [[ -n "$GROUP_COUNT" ]]; then [[ "$GROUP_COUNT" =~ ^[1-9][0-9]*$ ]] || fail "groups must be a whole number above 0"; args+=(-groups "$GROUP_COUNT"); fi
if [[ -n "$BUDGET" ]]; then [[ "$BUDGET" =~ $positive ]] || fail "budget must be a number above 0"; args+=(-budget "$BUDGET"); fi
if [[ -n "$SPEED" ]]; then [[ "$SPEED" =~ $positive ]] || fail "speed must be a number above 0"; args+=(-speed "$SPEED"); fi
if [[ -n "$SEED" ]]; then [[ "$SEED" =~ ^[0-9]+$ ]] || fail "seed must be a whole number"; args+=(-seed "$SEED"); fi
{
  echo "RUN=$file"
  echo "ARGS=${args[*]}"
} >> "$GITHUB_ENV"
