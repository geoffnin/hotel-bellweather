#!/usr/bin/env bash
# Builds the world editor desktop app for this computer into bin/editor-app/:
# the UI with npm, then cmd/world-editor-app with Go, which embeds the UI.
# Needs Node and Go here (not Docker: the app is native). On Linux it also
# needs the GTK 4 and WebKitGTK 6 development packages; on macOS the Xcode
# command line tools.
set -euo pipefail
cd "$(dirname "$0")/.."

(cd editor && npm ci && npm run build)

out=bin/editor-app
rm -rf "$out"
mkdir -p "$out"
app=cmd/world-editor-app
name="Bellweather World Editor"

case "$(go env GOOS)" in
windows)
  # windowsgui: no console window behind the editor.
  (cd "$app" && go build -trimpath -ldflags "-s -w -H windowsgui" -o "../../$out/world-editor.exe" .)
  ;;
darwin)
  # A minimal .app bundle, so it opens from Finder without a terminal.
  bundle="$out/$name.app/Contents"
  mkdir -p "$bundle/MacOS"
  (cd "$app" && go build -trimpath -ldflags "-s -w" -o "../../$bundle/MacOS/world-editor" .)
  cat >"$bundle/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>$name</string>
  <key>CFBundleDisplayName</key><string>$name</string>
  <key>CFBundleIdentifier</key><string>com.hotelbellweather.world-editor</string>
  <key>CFBundleExecutable</key><string>world-editor</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
  # Ad hoc signing; unsigned bundles on Apple silicon are refused.
  codesign --force --deep --sign - "$out/$name.app"
  # Zipped here because workflow artifacts drop the executable bit.
  (cd "$out" && ditto -c -k --keepParent "$name.app" world-editor-macos.zip)
  ;;
*)
  (cd "$app" && go build -trimpath -ldflags "-s -w" -o "../../$out/world-editor" .)
  tar -C "$out" -czf "$out/world-editor-linux.tar.gz" world-editor
  ;;
esac
echo "Built $out"
