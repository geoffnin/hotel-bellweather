#!/usr/bin/env bash
set -euo pipefail

if [[ "$RUNNER_OS" == Linux ]]; then
  SERVER_DIR="$RUNNER_TEMP/release/linux/server"
fi
mkdir -p "$SERVER_DIR" "$RUNNER_TEMP/out" "$RUNNER_TEMP/thin"
build() { go build -trimpath -ldflags=-s -o "$@" ./cmd/server; }
if [ "$RUNNER_OS" = macOS ]; then
  # One server for both kinds of Mac in the app, like the client;
  # updates carry one per kind, as clients ask by architecture.
  for arch in arm64 amd64; do
    mkdir -p "$RUNNER_TEMP/thin/$arch"
    GOARCH=$arch build "$RUNNER_TEMP/thin/$arch/bellweather-server"
  done
  lipo -create -output "$SERVER_DIR/bellweather-server" \
    "$RUNNER_TEMP/thin/arm64/bellweather-server" "$RUNNER_TEMP/thin/amd64/bellweather-server"
  binary="$SERVER_DIR/bellweather-server"
else
  binary="$SERVER_DIR/bellweather-server"
  if [[ "$RUNNER_OS" == Windows ]]; then binary+=.exe; fi
  build "$binary"
fi
cp -r worlds "$SERVER_DIR/worlds"
scripts/fetch-model.sh "$SERVER_DIR/models/potion-base-8M"
"$binary" -worlds "$SERVER_DIR/worlds" -check
# It starts, says it's ready, and exits when its input closes.
"$binary" -worlds "$SERVER_DIR/worlds" -addr 127.0.0.1:0 -exit-with-stdin \
  -model "$SERVER_DIR/models/potion-base-8M" < /dev/null | grep '"type":"ready"' >/dev/null
# The update zips: the server and worlds, not the model.
if [ "$RUNNER_OS" = macOS ]; then
  for pair in arm64:arm64 amd64:x86_64; do
    arch=${pair%%:*} platform=macos-${pair##*:}
    cp -r worlds "$RUNNER_TEMP/thin/$arch/worlds"
    (cd "$RUNNER_TEMP/thin/$arch" && zip -q -r "$RUNNER_TEMP/out/server-$platform.zip" bellweather-server worlds)
  done
elif [[ "$RUNNER_OS" == Linux ]]; then
  (cd "$SERVER_DIR" && zip -q -r "$RUNNER_TEMP/out/server-linux-x86_64.zip" bellweather-server worlds)
  (cd "$RUNNER_TEMP/release/linux" && zip -q -r "$RUNNER_TEMP/out/hotel-bellweather-linux-x86_64.zip" .)
  cp "$RUNNER_TEMP/release/fonts.pck" "$RUNNER_TEMP/release/app.pck" "$RUNNER_TEMP/out/"
else
  (cd "$SERVER_DIR" && 7z a -bd -tzip "$(cygpath -w "$RUNNER_TEMP/out/server-windows-x86_64.zip")" bellweather-server.exe worlds > /dev/null)
fi
