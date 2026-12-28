# Client updates

The desktop client updates itself in place. Players download it once; after
that each release reaches them as a few small files that the client fetches
when it starts, checks and loads. A release that changes only code is about
130 KB; one that also changes the fonts adds about 2.5 MB. The executable
(the Godot engine, about 73 MB) is only downloaded again for an engine
upgrade.

![Downloading an update](../client/docs/screenshots/51-update-downloading.png)

## How it works

Godot can load **resource packs** (`.pck` files) over the content built into
the executable: a file in a pack replaces the file at the same `res://` path.
A release exports the client as two packs, `fonts.pck` and `app.pck`
(everything else), and a manifest that names them.

1. **At start**, `client/boot/updater.gd`, the first autoload, reads
   `user://updates/state.textproto` and loads the downloaded build's packs
   before any other script or scene loads. It never uses the network.
2. **The first screen** (`client/src/update/update_screen.gd`) fetches
   `manifest.textproto` and its signature, checks the signature, and if the
   build is newer, downloads the packs it doesn't already have, checks each
   one's SHA-256, records the build and restarts. Nothing is lost by
   restarting at this point, so a newer build always installs. It looks
   like a terminal running a package manager (`bells update`): `==>` steps,
   the outdated packages (each pack, named without its hash, and the
   server) with old and new build, a bar of `#`s per download, then the
   release notes. Before the game starts it types `clear` at a fresh prompt
   and empties the screen, then types `bells start`: the game's terminal
   carries on from that line with its banner (the running build) and login.
3. **The main screen** calls `Updater.confirm()` once it's up. A build that
   fails to get there twice is dropped, and the client goes back to the build
   before it (or to the one in the executable).

The client caps what it will download: 256 KB for the manifest, 4 KB for the
signature, and each pack's signed `size`, so a bad server can't fill the disk.
The state file is written to `state.textproto.new` and renamed into place (or,
where rename can't replace a file, the old one is first moved to `.old`, which
is read if a save stopped half way), so
a crash mid-save keeps the old state; if the save fails, the update isn't
installed and no old packs are removed.

The manifest also lists the **game server** the client runs on the
player's computer (`LocalServer`), one zip per platform with the server and
`worlds/` inside. The update screen downloads the zip for its platform with
the packs, checks its SHA-256, and unpacks it under `user://updates/servers/`;
`installed.textproto` there records which build runs which server, so a
client that falls back to its previous build also runs that build's server.
A client with no downloaded server for its build runs the one in its
download. The dialogue model isn't in the zip: it rarely changes, so it stays
in the download.

Pack names carry their content hash (`app-c61b429cfb0e.pck`), so a pack that
didn't change between releases is never downloaded twice. The files are
described by `proto/bellweather/client/v1/updates.proto`.

Downloads live in the player's user data folder (`%APPDATA%\Godot\app_userdata\Hotel Bellweather`
on Windows, `~/Library/Application Support/Godot/app_userdata/Hotel Bellweather`
on a Mac, `~/.local/share/godot/app_userdata/Hotel Bellweather` on Linux),
never inside the app, so updating needs no admin rights and doesn't touch a
Mac app's signature. Deleting the `updates` folder there returns the client
to the build in its executable.

## What an update can change

Anything under `client/` that is exported, apart from the frozen part below:
scripts, scenes, shaders, fonts, styles, new panels, new `class_name`
classes, and changes to the existing autoloads' scripts.

These need a new download:

- **The frozen part**: `client/boot/` (the updater, its text-format reader
  and the public key). It loads before any pack, so a pack can't replace it.
  Bump `FROZEN_VERSION` in `client/boot/updater.gd` whenever anything in
  `client/boot/` changes. Each manifest carries the release's value, and a
  client whose executable has a different one is sent to the download page
  instead of installing packs that expect other boot code. The release
  workflow fails if `client/boot/` changed since the last `desktop/v*` tag
  but `FROZEN_VERSION` didn't.
- **The engine**: packs only load on the Godot version they were exported
  with. When `GODOT_VERSION` in `client/Dockerfile` changes, the update
  screen tells players to download the new client and links to the releases.
- **Project settings that apply at start**: adding an autoload, the window
  defaults, the renderer, the app's name and icon. A new global node can be
  created by an existing autoload instead; most window settings can be set
  from code.

## Releasing

Once, to set up signing (see below), then for each release:

```sh
git tag -a desktop/v0.4.2 -m "- Inventory panel beside the room pane
- Call the lift from any floor"
git push origin desktop/v0.4.2
```

The tag's message becomes the release notes and the "What's new" lines on
the update screen. `client-release.yml` builds on three of GitHub's free
runners: Linux exports its build and the packs (the `release` stage of
`client/Dockerfile`), and a Mac and a Windows runner export theirs with the
same Godot release. Each build carries a server built for it and is started
there once to check it runs. A last job writes and signs the manifest with
`cmd/client-release`, naming the packs and the servers for `linux-x86_64`,
`windows-x86_64`, `macos-arm64` and `macos-x86_64`, and publishes a GitHub
Release marked latest with a download for each system. A pull request that
changes the workflow or the export presets runs the builds without
publishing.
The release then redeploys the relay Worker (`relay.yml`, started by the
release's run finishing), which copies the latest release's update files
(manifest, signature, packs and server zips, not the full downloads) and
serves them at `https://bellweather-relay.geoff-nin.workers.dev/v1/updates/`.

Clients ask the Worker first and the GitHub release
(`releases/latest/download/manifest.textproto`) only if the Worker can't be
reached or its copy doesn't check out; both addresses are `MANIFEST_URLS` in
`client/src/update/update_client.gd`, so a pack can change them. Either way
the manifest must carry a good signature, so the Worker is trusted no more
than GitHub is. The Worker serves whichever release GitHub marks latest, so
no other release in this repository should be marked latest. If its
redeploy fails, the Worker keeps serving the release before and clients
don't see the new one until the Relay workflow is run again.

Build numbers are dot-separated numbers and must only go up.

### Opening the first download

The Mac and Windows builds aren't signed by Apple or Microsoft, so each
system asks once before the first run:

- **Mac:** unzip, move the app to Applications, and open it. macOS refuses
  it; open System Settings > Privacy & Security and click Open Anyway. Or in
  Terminal: `xattr -dr com.apple.quarantine /Applications/Bells.app`.
- **Windows:** run `hotel-bellweather.exe` (unzipping first is best, but it
  also plays when opened straight from the zip). If SmartScreen says
  it protected your PC, click More info, then Run anyway.

Updates after that arrive inside the client and don't ask again.

## Signing

A pack runs code, so the client only installs a manifest signed with the
private key that matches `client/boot/update_key.pub`. Until that file
exists, updates are off. To make the pair:

```sh
scripts/client-update-key.sh
```

It writes `client/boot/update_key.pub` (commit it), saves the private key to
`~/hotel-bellweather-update-key.pem`, and sets it as the
`CLIENT_UPDATE_SIGNING_KEY` repository secret. Keep a copy of the private
key somewhere safe: a client only trusts the key it was built with, so a new
key means everyone downloads the client again.

## Testing

- `make godot-test` covers the text-format reader, the updater's choices
  (fallback, damaged packs, other engines) and the update screen against a
  local HTTP server (good, unsigned, tampered and damaged updates).
- Run an exported build with `-- --no-update` to skip the check, or
  `-- --update-url=http://127.0.0.1:8000/manifest.textproto` to update from
  a local folder. To write one, set `CLIENT_UPDATE_SIGNING_KEY` to a test key
  whose public half the build carries and run `go run ./cmd/client-release
  -build ... -engine ... -frozen 1 -out DIR PACKS` (no `-unsigned`, which skips
  signing). `-unsigned` only suits checking that clients refuse unsigned updates.
- Updates are always off when running from the Godot editor.
- `tools/update_screenshots.gd` saves the update screen in each state.

## Later

- The game server will say which client build it wants and the lowest it
  accepts, in its welcome message, once the client talks to the real server.
  An update found mid-session will then offer to restart instead of
  restarting on its own.
- Windows and Mac builds: the packs are the same for every desktop platform;
  only the executable differs.
