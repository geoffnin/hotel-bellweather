#!/usr/bin/env bash
set -euo pipefail

if [ "$RUNNER_OS" = macOS ]; then
  ditto -c -k --keepParent "$APP" "$RUNNER_TEMP/out/hotel-bellweather-macos.zip"
else
  (cd "$RUNNER_TEMP/build" && 7z a -bd -tzip "$(cygpath -w "$RUNNER_TEMP/out/hotel-bellweather-windows-x86_64.zip")" . > /dev/null)
fi
ls -l "$RUNNER_TEMP/out"
