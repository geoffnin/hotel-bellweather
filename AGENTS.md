# Agent instructions

Hotel Bellweather is a multiplayer text adventure: a Go server (`cmd/`, `internal/`), a Godot client (`client/`), a world editor UI (`editor/`, waiting to be rebuilt on the engine core), a Cloudflare relay (`relay/`) and world data (`worlds/`). See [README.md](README.md) for the architecture, [docs/authoring-worlds.md](docs/authoring-worlds.md) for the world format and [components/README.md](components/README.md) for component packages and scripts.

The game is for the owner and about three friends. There are no other users and none are planned, so keep designs lean: no migration or transition plans, no tuning for scale, no compatibility shims for old data. The one exception is installed desktop clients, which update themselves; don't break what they already send the server (see the `-model` flag in [docs/decisions.md](docs/decisions.md)).

## How to work

1. **Read before you build.** Start with the docs for the area you touch, and search [docs/decisions.md](docs/decisions.md) for it. It records what the owner approved and rejected, and why. Don't reopen a settled decision without saying so.
2. **Build what was agreed, not something easier.** If the plan or spec turns out wrong or too hard in places, you may change course, but say so first in the PR under "Deviations", with the reason. A silent substitute is the worst outcome.
3. **Ask about choices that change the design.** A new component model, a protocol change, a new file format, deleting a feature or anything players would notice is the owner's call: offer two to four options with a recommendation, and keep working on the one you recommend. Small, reversible choices you make yourself and mention in the PR.
4. **Record decisions.** When the owner approves or picks something, add a dated entry to `docs/decisions.md` in the same PR ("Approved (owner's ask)", "Approved (owner's choice)", "Selected" for your own default, "Superseded by" when it replaces an older one).
5. **Delete what a change makes obsolete,** in the same PR or the next: old code paths, flags, tests, docs and screenshots. Don't leave a deprecated path running beside the new one.
6. **Keep the docs true.** If a change makes README.md, a doc under `docs/`, `components/README.md`, `client/README.md` or this file wrong, fix it in the same PR.

## Architecture rules

These come from the owner's decisions; reviews check them.

- **The server owns every fact and word about the game; the client only draws.** The server says what something is (text, styled runs, style names such as `room` or `chime.near`, map cells, the words in reach). The client decides how it looks (layout, colours per style name, fonts, animation). The client never parses game text, builds its own map, or keeps its own verb list. The server sends no colours, draw orders or other presentation.
- **Components are data, behaviour is TypeScript.** Component schemas are protobuf in a package's `schema.proto`; entity data is in `world.textproto`; every system is TypeScript in a package's `systems.ts`. Go's kernel (`internal/core`) gives no component a special meaning: `std` components such as `Room` or `Dark` are used only by `std` scripts and data, so a world can replace them.
- **Changes go through the four operations** (`move`, `attach`, `detach`, `set`), so every change raises its signal. Scripts keep no state of their own. The order of systems on a signal lives in `chains.textproto` (the standard one and a world's own; see "Chains" in [components/README.md](components/README.md)), never in the scripts.
- **Every configuration or data file on disk is text protobuf** (`.textproto`) with a schema under `proto/`. Don't add YAML, JSON or ad hoc formats. CLI flags are fine. The only exception is `relay/wrangler.jsonc`, because Cloudflare's tool reads nothing else.
- **Games live in memory.** There is no database, and a server restart ends every game. Players host games on their own computers; the relay only forwards connections.
- **Prefer the simple design** over performance work. Four players don't need caches, pooling or lock tuning, and these put rollback and ordering at risk.

## Testing

Builds and tests run in Docker through `make` (each target in the Makefile has a `##` description). Before you push, run what your change touches:

| Change | Run |
| --- | --- |
| Go code or component packages | `make test` and `make lint` |
| A world | `make check WORLD=worlds/<name>`, and `make test` (it plays every shipped world to its end) |
| `proto/` | `make proto`, then commit the regenerated code. CI also runs `buf breaking` against main: a breaking schema change is the owner's call, so ask first |
| The client | `make godot-test` |
| The editor UI | `make editor-test` |
| The relay | `make relay-test` |

Add tests with the feature, at the level that proves it:

- **Engine features** get a small test world under `internal/core/testdata/` (see `weather` and `lift`) and a Go test that plays it. A feature a world author would use also goes into the playground (`worlds/playground`), with a line in its README and a step in `playground_test.go`.
- **Changes to a shipped world** keep its walkthrough test (`internal/core/hotel_test.go`, `kings_road_test.go`) playing to the end. When you change a puzzle, update the walkthrough to the new way through.
- **Server behaviour across connections** (admission, sharing, isolation between parties) goes in `internal/admission` or the end-to-end suite in `tests/e2e`, which runs a real server against `tests/worlds/observatory`.
- **Client behaviour** goes in `client/tests/` (GUT). `component/test_real_server.gd` plays on a server built from the checkout; there is no fake server.

`TestScriptsTypeCheck` skips itself without `tsc` on the PATH. The dev container has it; outside Docker, install the TypeScript 7 native compiler pinned in the `Dockerfile` so the check really runs. If Docker isn't available to you, run the Go checks directly (`go test -race ./...`, `golangci-lint run`, `go run ./cmd/server -world worlds/<name> -check` for each world you changed) and say in the PR that you did. The client, editor and relay targets have their own toolchains (see their READMEs and Dockerfiles); if you can't run one, list it as not run under "Checks". Never `go build ./cmd/server` in the repository root: it leaves a `server` binary there.

Never skip, disable or loosen a test to get a green run. If a test is wrong, fix it and say why in the PR.

## Writing prose

[docs/review-guidelines.md](docs/review-guidelines.md) is the standard for all text that players read: descriptions, action messages, world-stream effects and NPC dialogue. Follow it when you write or change world text, and use its checklist when you review a change to `worlds/`.

Docs, PR descriptions, commit messages and code comments use plain English in full sentences: short sentences, the names the docs already use, no marketing words. Say what something does, not how good it is.

## Commits and pull requests

- **One goal per PR,** on its own branch from `main`. Follow-up work for the same goal can go in the same PR while it is open.
- **Commits:** a subject that says what changed, in sentence case with no prefix ("Chain scripts with next(), and dark rooms as a standard script"). The body says why and anything a reviewer can't see in the diff. A commit that answers review starts "Address review: ".
- **PR title:** what the change does for the game, in the same style as a commit subject.
- **PR description,** in this order, leaving out sections that don't apply:
  1. One short paragraph: what is new, for a player or a world author.
  2. **Deviations and choices to know about:** anything that differs from the agreed plan, spec or old behaviour, and choices you made alone. Put these first, so the owner sees them before the details.
  3. **What changed:** short bullets grouped by area (core, std, server, client, worlds, build, docs). Include a small code or textproto example when the change adds syntax.
  4. **Screenshots** of anything the client or editor shows differently (see below). If nothing visible changed, say "No screenshots: nothing the client draws changes."
  5. **Checks:** exactly what you ran and what passed, and what you couldn't run and why.
- **Reviews from bots** (CodeRabbit and others): judge each finding on its merits. Fix the ones that are right. For each one you don't take, reply on the PR with the reason.

## Screenshots of the UI

Take screenshots whenever you change what the client or the editor shows, look at them yourself, and put them in the PR so reviewers, people or bots, can see the change without running it. Commit them under `client/docs/screenshots/` or `editor/docs/screenshots/` and link them from the PR description as `https://github.com/geoffnin/hotel-bellweather/blob/<commit>/<path>?raw=true`, so the link keeps working after the branch moves on. A table of shots side by side, each with a short caption, reads best for before and after or for steps of a scenario.

### Editor

The editor is a web page, so any headless Chromium can capture it. Its old server went with the old engine, and the editor is waiting to be rebuilt on the core (see [docs/world-editor.md](docs/world-editor.md)); until it has a server again, `editor/scripts/screenshots.mjs` has nothing to capture. When it does, the script needs Playwright with Chromium (`npm i --no-save playwright && npx playwright install chromium` in a scratch directory, with `NODE_PATH` set to its `node_modules`); serve a copy of the world, so nothing you click changes `worlds/`, and use `--scale 1` for images you only check yourself.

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
