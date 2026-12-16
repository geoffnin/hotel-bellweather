#!/usr/bin/env bash
set -euo pipefail

engine=$(sed -n 's/^ARG GODOT_VERSION=//p' client/Dockerfile)
go_version=$(sed -n 's/^ARG GO_VERSION=//p' Dockerfile)
frozen=$(sed -n 's/^const FROZEN_VERSION := \([0-9][0-9]*\)$/\1/p' client/boot/updater.gd)
if [ -z "$frozen" ]; then
  echo "::error::Could not read FROZEN_VERSION from client/boot/updater.gd"
  exit 1
fi
[[ -n "$engine" && -n "$go_version" ]] || { echo "::error::Missing Go or Godot version"; exit 1; }
version=0.0.0
if [ "$RELEASE" = true ]; then
  version="${TAG#desktop/v}"
  if ! printf '%s' "$version" | grep -Eq '^[0-9]+(\.[0-9]+)*$'; then
    echo "::error::$TAG is not desktop/v followed by dot-separated numbers"
    exit 1
  fi
  if [ ! -s client/boot/update_key.pub ]; then
    echo "::error::client/boot/update_key.pub is missing; run scripts/client-update-key.sh"
    exit 1
  fi
  git fetch --force origin "refs/tags/$TAG:refs/tags/$TAG"
  # Packs can't change client/boot/, so a release that changes it
  # must bump FROZEN_VERSION: older clients then get a download link.
  previous=$(git tag -l 'desktop/v*' --sort=-creatordate --merged HEAD | grep -vxF "$TAG" | head -n 1 || true)
  if [ -n "$previous" ] && ! git diff --quiet "$previous" HEAD -- client/boot/; then
    old=$(git show "$previous:client/boot/updater.gd" | sed -n 's/^const FROZEN_VERSION := \([0-9][0-9]*\)$/\1/p')
    if [ "$old" = "$frozen" ]; then
      echo "::error::client/boot/ changed since $previous; bump FROZEN_VERSION in client/boot/updater.gd"
      exit 1
    fi
  fi
fi
{
  echo "version=$version"
  echo "engine=$engine"
  echo "frozen=$frozen"
  echo "go=$go_version"
} >> "$GITHUB_OUTPUT"
