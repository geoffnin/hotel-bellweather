#!/usr/bin/env bash
set -euo pipefail

base="https://github.com/godotengine/godot/releases/download/${ENGINE}-stable"
cd "$RUNNER_TEMP"
if [ "$RUNNER_OS" = macOS ]; then
  sum=$(sed -n 's/^ARG GODOT_MACOS_SHA512=//p' "$GITHUB_WORKSPACE/client/Dockerfile")
  editor="Godot_v${ENGINE}-stable_macos.universal.zip"
  templates="$HOME/Library/Application Support/Godot/export_templates/${ENGINE}.stable"
  sha512() { shasum -a 512 "$@"; }
else
  sum=$(sed -n 's/^ARG GODOT_WINDOWS_SHA512=//p' "$GITHUB_WORKSPACE/client/Dockerfile")
  editor="Godot_v${ENGINE}-stable_win64.exe.zip"
  templates="$(cygpath -u "$APPDATA")/Godot/export_templates/${ENGINE}.stable"
  sha512() { sha512sum "$@"; }
fi
tsum=$(sed -n 's/^ARG GODOT_TEMPLATES_SHA512=//p' "$GITHUB_WORKSPACE/client/Dockerfile")
curl -fsSL --retry 4 -o editor.zip "$base/$editor"
echo "$sum  editor.zip" | sha512 -c -
curl -fsSL --retry 4 -o templates.tpz "$base/Godot_v${ENGINE}-stable_export_templates.tpz"
echo "$tsum  templates.tpz" | sha512 -c -
mkdir -p "$templates"
if [ "$RUNNER_OS" = macOS ]; then
  unzip -q editor.zip
  godot="$RUNNER_TEMP/Godot.app/Contents/MacOS/Godot"
  unzip -q -j templates.tpz templates/version.txt templates/macos.zip -d "$templates"
else
  7z x -bd -y editor.zip > /dev/null
  godot="$RUNNER_TEMP/Godot_v${ENGINE}-stable_win64_console.exe"
  7z e -bd -y templates.tpz -o"$templates" templates/version.txt \
    templates/windows_release_x86_64.exe templates/windows_release_x86_64_console.exe \
    templates/windows_debug_x86_64.exe templates/windows_debug_x86_64_console.exe > /dev/null
fi
rm -f templates.tpz editor.zip
"$godot" --headless --version
echo "GODOT=$godot" >> "$GITHUB_ENV"
