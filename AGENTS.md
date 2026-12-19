# Agent instructions

Hotel Bellweather is a multiplayer text adventure: a Go server (`cmd/`, `internal/`), a Godot client (`client/`), a world editor (`editor/`, `internal/editor`) and world data (`worlds/`). See [README.md](README.md) for the architecture and [docs/authoring-worlds.md](docs/authoring-worlds.md) for the world format.

## Writing prose

[docs/review-guidelines.md](docs/review-guidelines.md) is the standard for all text that players read: descriptions, action messages, world-stream effects and NPC dialogue. Follow it when you write or change world text, and use its checklist when you review a change to `worlds/`.

## Conventions

- Every configuration or data file on disk is text protobuf (`.textproto`) with a schema under `proto/`. Don't add YAML, JSON or ad hoc formats.
- Builds and tests run in Docker through `make` (each target in the Makefile has a `##` description). Run `make test`, `make lint` and `make check WORLD=worlds/hotel` before you push.
- After editing `worlds/hotel/world.textproto` by hand, keep its field order the same as the world editor writes it. `TestSaveRewritesTheFileByteForByte` fails otherwise.

## Screenshots of the UI

Take screenshots whenever you change what the client or the editor shows, look at them yourself, and put them in the PR so reviewers, people or bots, can see the change without running it. Commit them under `client/docs/screenshots/` or `editor/docs/screenshots/` and link them from the PR description as `https://github.com/geoffnin/hotel-bellweather/blob/<commit>/<path>?raw=true`, so the link keeps working after the branch moves on.

### Editor

The editor is a web page, so any headless Chromium can capture it. Build the UI and serve a copy of the world, so nothing you click changes `worlds/`:

```sh
(cd editor && npm ci && npm run build)        # the Go server embeds editor/dist
rm -rf /tmp/wcopy && cp -r worlds/hotel /tmp/wcopy
go run ./cmd/world-editor -world /tmp/wcopy -addr 127.0.0.1:4100 &
node editor/scripts/screenshots.mjs --out /tmp/editor-shots          # one PNG per workspace
node editor/scripts/screenshots.mjs --only Story,Dialogue --scale 2  # sharper, for people
```

The script needs Playwright with Chromium (`npm i --no-save playwright && npx playwright install chromium` in a scratch directory, with `NODE_PATH` set to its `node_modules`). Rebuild the UI and restart the server after every UI change: the server serves the build it started with. To capture a particular state (a selected beat, a typed phrase), write a short Playwright script that clicks there first; `editor/scripts/screenshots.mjs` is a starting point. Use `--scale 1` for images you only check yourself.

### Client

The Godot client draws with OpenGL, so it needs a display: on Linux, run it under Xvfb (`apt install xvfb`). Use the same Godot as `client/Dockerfile` (4.7.2), import the project once, and point it at a server built from this checkout with the worlds beside it:

```sh
curl -fsSLO https://github.com/godotengine/godot/releases/download/4.7.2-stable/Godot_v4.7.2-stable_linux.x86_64.zip
unzip Godot_v4.7.2-stable_linux.x86_64.zip -d /tmp/godot
GODOT=/tmp/godot/Godot_v4.7.2-stable_linux.x86_64
mkdir -p /tmp/bells/server && go build -o /tmp/bells/server/bellweather-server ./cmd/server
rm -rf /tmp/bells/server/worlds && cp -r worlds /tmp/bells/server/worlds
timeout 300 $GODOT --headless --path client --import < /dev/null
BELLWEATHER_SERVER=/tmp/bells/server/bellweather-server timeout 300 \
  xvfb-run -a -s "-screen 0 1280x800x24" $GODOT --path client \
  --rendering-driver opengl3 --audio-driver Dummy \
  --script res://tools/screenshot.gd -- /tmp/client-shots tour < /dev/null
```

Always give Godot `< /dev/null` and a timeout: a script error otherwise waits forever at the debugger prompt. `client/tools/screenshot.gd` plays a scripted session; its header and the "Screenshots" section of `client/README.md` list the scenarios (`tour`, `small`, `menu`, `title`, `worlds`, `host`/`guest` and more). `client/tools/update_screenshots.gd` captures the update screen. For a new screen, add a scenario to `screenshot.gd` rather than a one-off script.
