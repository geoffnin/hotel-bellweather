# Hotel Bellweather client

The desktop client, a Godot 4.7 project. For now it is a placeholder scene
that shows the game's name; it does not talk to the server yet.

## Build

```sh
make godot
```

This runs `client/Dockerfile`, which downloads Godot 4.7.2 and its Linux export
templates (checked against their published SHA-512 sums), exports the project
headlessly to `client/build/linux/hotel-bellweather.x86_64`, and checks that
the build starts. Only Docker is needed. CI runs the same build in
`.github/workflows/godot.yml` for changes under `client/`.

To move to a newer Godot, change `GODOT_VERSION` and the two SHA-512 values in
`client/Dockerfile`. Check that Godot AI supports that version first.

## Edit

Open `client/project.godot` in Godot 4.7.2 or a later 4.7 release.

## Godot AI

[Godot AI](https://github.com/hi-godot/godot-ai) (MIT) is installed in
`addons/godot_ai/` and enabled. It is an MCP server that lets Claude Code and
other MCP clients drive the open Godot editor: build scenes, edit nodes and
scripts, run the game, and read its logs.

The add-on is v4.5.3, the signed `godot-ai-v4-plugin.zip` from its GitHub
release. Its manifest signature and every file hash were checked before it was
committed.

To connect Claude Code:

1. Install [uv](https://docs.astral.sh/uv/getting-started/installation/), which
   runs the add-on's Python server.
2. Open the project in the Godot editor. The **Godot AI** dock appears.
3. In the dock, press **Configure** next to Claude Code, then approve the
   server once in `claude`.

Update the add-on with the dock's **Update** button, never by copying a new
release over `addons/godot_ai/`, and commit the result. Its staging folder,
`addons/.godot_ai_update/`, is ignored.

The add-on is editor tooling only. It turns itself off in headless runs, and
the export leaves out `addons/godot_ai/` and its `_mcp_game_helper` autoload.
It sends anonymous usage telemetry; set `GODOT_AI_DISABLE_TELEMETRY=true` or
turn it off in the editor to opt out.
