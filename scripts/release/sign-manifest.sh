#!/usr/bin/env bash
set -euo pipefail

if [ -z "$CLIENT_UPDATE_SIGNING_KEY" ]; then
  echo "::error::The CLIENT_UPDATE_SIGNING_KEY secret is not set; run scripts/client-update-key.sh"
  exit 1
fi
git fetch --force origin "refs/tags/$TAG:refs/tags/$TAG"
git tag -l --format='%(contents)' "$TAG" | sed '/^-----BEGIN PGP/,$d' > "$RUNNER_TEMP/notes.txt"
servers=()
for zip in "$RUNNER_TEMP"/builds/server-*.zip; do
  name=$(basename "$zip" .zip)
  servers+=(-server "${name#server-}=$zip")
done
mkdir -p "$RUNNER_TEMP/dist"
go run ./cmd/client-release -build "$VERSION" -engine "$ENGINE" -frozen "$FROZEN" \
  -notes "$RUNNER_TEMP/notes.txt" -out "$RUNNER_TEMP/dist" "${servers[@]}" \
  "$RUNNER_TEMP/builds/fonts.pck" "$RUNNER_TEMP/builds/app.pck"
# The signature must check out against the key clients have.
openssl dgst -sha256 -verify client/boot/update_key.pub \
  -signature "$RUNNER_TEMP/dist/manifest.textproto.sig" "$RUNNER_TEMP/dist/manifest.textproto"
for os in linux-x86_64 macos windows-x86_64; do
  cp "$RUNNER_TEMP/builds/hotel-bellweather-$os.zip" "$RUNNER_TEMP/dist/hotel-bellweather-$VERSION-$os.zip"
done
ls -l "$RUNNER_TEMP/dist"
