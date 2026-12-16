#!/usr/bin/env bash
set -euo pipefail

cd client
perl -pi -e "s/^config\/version=.*/config\/version=\"${VERSION}\"/" project.godot
grep -q "config/version=\"${VERSION}\"" project.godot
"$GODOT" --headless --import
mkdir -p "$RUNNER_TEMP/build"
if [ "$RUNNER_OS" = macOS ]; then
  "$GODOT" --headless --export-release macOS "$RUNNER_TEMP/export.zip"
  ditto -x -k "$RUNNER_TEMP/export.zip" "$RUNNER_TEMP/build"
  apps=("$RUNNER_TEMP"/build/*.app)
  app=${apps[0]}
  [[ -d "$app" ]]
  {
    echo "APP=$app"
    echo "SERVER_DIR=$app/Contents/Resources/server"
    echo "CLIENT=$app/Contents/MacOS/$(basename "$app" .app)"
  } >> "$GITHUB_ENV"
else
  "$GODOT" --headless --export-release Windows "$RUNNER_TEMP/build/hotel-bellweather.exe"
  {
    echo "SERVER_DIR=$RUNNER_TEMP/build/server"
    echo "CLIENT=$RUNNER_TEMP/build/hotel-bellweather.console.exe"
  } >> "$GITHUB_ENV"
fi
