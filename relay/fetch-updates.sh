#!/usr/bin/env bash
# Copies the client's update files from the latest GitHub release into
# public/v1/updates/, which the Worker serves as static assets (see
# wrangler.jsonc). The relay workflow runs this before every deploy, so the
# Worker always serves the same release GitHub marks latest.
#
# Only the files a client updates from: the manifest, its signature, the
# packs and the per-platform server zips. The full downloads stay on GitHub
# (they're also over the 25 MiB a static asset may be).
#
#   GH_TOKEN=... relay/fetch-updates.sh [OWNER/REPO]
set -euo pipefail

repo=${1:-${GITHUB_REPOSITORY:-geoffnin/hotel-bellweather}}
out="$(dirname "$0")/public/v1/updates"
rm -rf "$out"
mkdir -p "$out"

# The release GitHub marks latest (REST only: no GraphQL from gh here).
if ! release=$(gh api "repos/$repo/releases/latest"); then
  echo "No latest release in $repo; deploying without updates"
  exit 0
fi
tag=$(jq -r .tag_name <<<"$release")
jq -r '.assets[] | select(.name | test("^(manifest\\.textproto(\\.sig)?|.*\\.pck|server-.*\\.zip)$")) | "\(.id) \(.name)"' <<<"$release" |
  while read -r id name; do
    gh api -H "Accept: application/octet-stream" "repos/$repo/releases/assets/$id" > "$out/$name"
  done
for f in manifest.textproto manifest.textproto.sig; do
  if [ ! -s "$out/$f" ]; then
    echo "::error::$tag has no $f" >&2
    exit 1
  fi
done
# The same check a client makes, so a broken copy fails the deploy instead.
key="$(dirname "$0")/../client/boot/update_key.pub"
openssl dgst -sha256 -verify "$key" -signature "$out/manifest.textproto.sig" "$out/manifest.textproto"
echo "Serving updates from $tag:"
ls -l "$out"
