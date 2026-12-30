# Hotel Bellweather client

The desktop client, a Godot 4.7 project: a text-first UI that reads as a
terminal but is built from ordinary Godot UI nodes. The left column has the
floor map and a room pane on top and the world stream below, growing up from
the bottom like a log. The right column is a terminal-style command pane.
Panes have no boxes: a title in the top row and single lines between them.

The world stream reads as a quiet log of what you perceive. A faint mark in
a left gutter shows the kind of thing that reached you (▸ a room, ❝ speech,
! an event, ♪ a sound), only where the kind changes, and never for
background like scenery. Each room you enter gets a beat of space and a
short note from the server: its name and who's there.
`look` gives the full description, with exits, in the command pane. It
implements the "MUD terminal client — Godot development plan" (milestones
0–7).

A release build (Linux, Windows or Mac; see docs/client-updates.md) carries
the real game server under `server/` (in `Contents/Resources/` of the Mac
app; inside the executable on Windows, unpacked to user data on first use,
so it plays even when started straight from its zip) and runs it on
your computer (`LocalServer`): the real game, with no internet and nothing
hosted. It listens on 127.0.0.1 only and closes with the client, even if the
client crashes. There is no offline stand-in: without a server the terminal
says how to get one, and `join CODE` still joins a friend's game through the
relay. Flags point the client at another server instead.

The server says everything about the game. Events arrive with their style
and styled runs (a room's name as a title, help headings), and it pushes the
map, room and vocab panes whenever they change. The client only draws them:
it never parses game text, builds a map from your moves, or keeps its own
list of command words.

To run the bundled server from the editor, build it and point
`BELLWEATHER_SERVER` at it, with the worlds beside it:

```sh
mkdir -p /tmp/bells/server && go build -o /tmp/bells/server/bellweather-server ./cmd/server
cp -r worlds /tmp/bells/server/
BELLWEATHER_SERVER=/tmp/bells/server/bellweather-server godot --path client
```

## Connect to a server

Pass flags after `--` (an exported build also takes them without it):

```sh
# A server somewhere else
godot --path client -- --server=example.com --name=Geoff
# A server on your machine (make server), and joining a friend's game
godot --path client -- --server=localhost:3000 --join=AB12CD34
```

| Flag | Does |
| --- | --- |
| `--server=HOST` | Connects to `wss://HOST/ws`. `localhost` and `127.0.0.1` (with a port) use plain `ws://`; a full `ws://` or `wss://` URL is used as is. `local` (the default) is the bundled server |
| `--name=NAME` | Fills in your name on the terminal's login line, up to 32 characters (default: the name you used last, else your computer user name) |
| `--join=CODE` | Skips the terminal and joins the game with that invite code once logged in; with the bundled server, it's a friend's online code |
| `--relay=URL` | The relay that joins friends to games hosted on their computers (default `DEFAULT_RELAY` in `launch_options.gd`; `none` turns online play off) |

Before the game starts you're in the car: the map is that one room, with no
exits, until the host types `start`.

The client opens on a pretend terminal. Log in with your name (letters,
digits, spaces, `-` and `'`; Enter accepts the one filled in), and the
client connects. The server's worlds are then programs in your home
directory:

| Type | Does |
| --- | --- |
| `ls` or `list` | Lists the worlds |
| `run WORLD` or `start WORLD` | Starts a new game of that world (by id, name or number; `./WORLD` or just `WORLD` work too) |
| `join CODE` | Joins a friend's game with their eight-character invite code (through the relay, when you play on the bundled server) |
| `help`, `whoami`, `clear`, `logout` | What they say; `logout` goes back to the login line |

Up and Down walk the history, Tab completes a command or world, Esc clears
the line. The window keeps a 16:10 shape: resizing
scales the whole screen (with bars at the sides or top if the window's
shape differs), so the terminal and panes look the same at any size. The
name you used is remembered for next time.

![Terminal](docs/screenshots/title/title-shell.png)

### Playing with friends online

Online play goes through the relay in `DEFAULT_RELAY`
(`src/core/launch_options.gd`): `https://bellweather-relay.geoff-nin.workers.dev`.
To test another relay, both players pass `--relay=URL` (such as
`http://127.0.0.1:8787` from `wrangler dev`); `--relay=none` turns online
play off, and then `share` says online play isn't set up.

With the bundled server, a game runs on your own computer. To let friends
in, type `share` in the game: you get an online code, and a friend types
`join CODE` on their title screen. Their client reaches your game through
the relay (see [relay/README.md](../relay/README.md)); nobody opens a port.
The game stays online while it's open on your computer. A code nobody is
hosting puts the friend back on their own terminal.

![Host shares](docs/screenshots/online/online-host-together.png)
![Guest joined](docs/screenshots/online/online-guest-joined.png)

You can still type `create` or `join CODE` at the prompt if you're logged in without a game. After logging in, type `create` to start a game (you get an invite code to
share) or `join CODE` to join one, then the host types `start`. If the server
can't be reached or the connection drops, the client says so once and keeps
trying every few seconds (the status bar shows `offline`); after a drop it
resumes your seat, or logs in again if the server restarted.

The server doesn't send map, room or vocabulary messages yet, so the client
builds them from the game view each reply carries (`NetServer`): the room
pane lists exits, other players here and items; tab completion knows exits,
items and players; and the map shows the rooms you've walked, placed by the
direction you went, with exits you haven't taken as grey rooms. Once the
server sends its own `map` or `room` messages, those win.

![The client on a real server, after a short walk](docs/screenshots/live-walked.png)

![The client with effects on](docs/screenshots/01-plain-effects-idle.png)

## Updates

The client updates itself: on start it checks for a newer release, downloads
just the changed files (usually about 130 KB), checks their signature and
restarts into them. A new download is only needed for an engine upgrade, a
change to the frozen updater in `boot/`, or a project setting that applies at
start (such as a new autoload or the window defaults). Updates are
off in the editor and until `boot/update_key.pub` exists. See
[docs/client-updates.md](../docs/client-updates.md) for how it works and how
to release.

![The update screen](docs/screenshots/51-update-downloading.png)

## Play

Open the project in Godot 4.7.2 and press Play, or run an exported build
(`make godot`). Type at the prompt; it never loses focus.

| Key or command | Does |
| --- | --- |
| Enter | Sends the line. You can type the next one before the reply arrives |
| Up / Down | Earlier commands |
| Tab | Completes verbs, exits and visible names; press again to cycle |
| PgUp / PgDn | Scrolls the command pane (Shift: the world pane) |
| F2 or `/effects on\|off` | Text effects |
| F3 or `/screen on\|off` | Screen shader |
| Ctrl + / Ctrl - or `/size N` | Text size |
| Esc menu, or `/sound on\|off\|0-100` | Sound effects and their volume |

The map draws each room as a small bracketed box, packed side by side with
its neighbours and open on each side that has a way through, so rooms link
by sitting next to each other rather than by lines. A locked door is an
orange padlock centered between the doorway openings (`[a, b, "locked"]` in
the edges). The `lift` icon shows opposing up and down arrows. Boxes are
cream for rooms you've visited and grey for remembered ones; a filled square
inside is blue for special rooms and amber for you. There's also a dot the server sets on a room to point at it: something
special is there, or it's where you heard a sound. The server can pick
each room's fill and dot color (`"fill": "#rrggbb"`, `"mark": true` for red
or `"mark": "#rrggbb"`); where you stand is always amber. Its zoom never changes. The
camera has a dead zone in the middle of the pane: you move freely inside it,
and when you step past its edge the camera slides along. Only what is in view
is drawn. Beside it, the room pane lists exits, people, things you can
interact with, and the rest of your party with where you last saw them.

![Walking a long corridor](docs/screenshots/map-camera.gif)

Each map is one floor, the cellar, the attic or another world, and the
header names it: `GROUND FLOOR · Lounge`, `MIRROR WORLD · Reversed lounge`.
Ways that leave the map are marks inside their room, from the node's
`"links": [{"kind": "up|down|portal|named", "locked": bool}]`: a triangle
for stairs, ladders and hatches (up, down, or both stacked), a violet ring
for a portal, and a diamond for a named way out ("climb out the window") to
another map. They are cut out of the fill on a filled room and drawn orange
when locked. A named way to a room on the same map is a dotted line
(`[a, b, "named"]`), never a doorway. Taking a way off the map switches to
that map (`"map"` id in the message) and puts the camera on you.

![Stairs, a hatch, a portal and a window on the ground floor](docs/screenshots/20-ground-floor-marks.png)

Authors can put any icons in a room: `"icon"` on a node is a name from the
default set in `MapView.ICONS` (`bed`, `skull`, `key`, `tree`...) or any
symbol typed as is (`"♜"`, `"⚗"`), or a list of them, with an optional
`"icon_color"`; they sit beside the automatic exit marks. `"draw"` overrides
instead: the room shows exactly those icons and no automatic marks
(`"draw": []` leaves it empty).

A world can define icons the client doesn't ship. On connect the server
sends `{type: "icons", icons: {name: "♜" | {"svg": "<svg ...>"}}}`; those
names win over the built-in set, so an older client draws a newer world's
icons without an update. An SVG is turned into a white mask and tinted like
any icon. An unknown name shows as `?` so the author can spot it. A link
can carry its own `"icon"` too, replacing the default stairs or portal mark.
Icons draw in one color from the bundled Noto Sans Symbols 2 and Noto Emoji
fonts (OFL, `fonts/Noto-OFL.txt`), never from system color emoji. Solid
symbols read best at map size; detailed emoji get muddy in a 20 px box.

![Author icons: tree, fire, alembic, a ladder override, key, rook, bed](docs/screenshots/27-icons-zoom.png)

## How it fits together

Three layers, and only the top one knows about the network:

- **Model.** `StreamRouter` (autoload, `src/model/`) takes messages from a
  `MessageSource`, appends them to the `world` or `command` list (2,000 each,
  in a ring buffer) and emits signals. Typing a command adds a pending echo and
  sends `{type: "intent", id, text}`; a reply with `re: id` clears it.
- **Map and room** (`src/ui/map_view.gd`, `src/ui/room_panel.gd`). The
  router passes `{type: "map"}` and `{type: "room"}` messages to these panes
  instead of a stream; the formats are documented at the top of each file.
- **Widgets** (`src/ui/`). Each pane is a `TermFrame` (a title in the top row,
  a dividing rule on the sides that face another pane, `pulse()` on events) around a `StreamView`: an append-only
  History label for settled lines plus a small Recent label for lines that
  still have effects or a pending echo. History never uses `fit_content` and
  is trimmed 250 lines at a time, which keeps a 10,000-message session flat in
  memory. The prompt is a `PromptLine` drawn from an invisible `LineEdit`.
- **Look** (`src/style/`, `src/effects/`, `shaders/`). `StyleResolver` merges
  the built-in `DefaultStyle` with the server's style sheet, message styles
  and run styles, then builds all BBCode itself, escaping every piece of text.
  Effects (`pulse`, `faint`, `tremble`, `arrive`) only run on recent lines.
  The screen shader is applied to the whole UI's `SubViewport`.

Live highlighting uses one tokenizer (`src/input/prompt_tokenizer.gd`) for the
prompt and the frozen echo, from the server's `vocab` message.

Completion works as in a shell (`src/input/completer.gd`): the first word
completes to a verb, and the words after it to what that verb can act on
now, as the server's vocabulary says (`acts`): exits after `go`, what can be
used after `use`, everything you can see after `look`. Once you type a
letter of a word, the rest of the first match shows in gray after the caret;
nothing is listed. Tab or Right takes it, pressing Tab again cycles through
the rest on the line, and Shift+Tab cycles back. After a verb that takes
your own words (`say`, `ask`, `talk`, `show`), only the person right after
the verb completes, and only someone who can answer: what you say is never
completed. Each thing is offered once, by the longest of its names that
fits, so the bell is "brass bell" and not also "bell".

![Completion as you type](docs/screenshots/suggest/suggest-ghost.png)

`NetServer` (`src/model/net_server.gd`) wraps the socket: it turns typed
lines into requests, matches replies to their echo (`re`), and passes the
server's events (`stream`, `kind`, `text`, `runs`, `style`, `data`) and panes
on unchanged. The wire protocol is in `docs/protocol.md`.

## Test

```sh
make godot-test
```

This runs the GUT suites headlessly in Docker: unit tests (history,
completion, tokenizer, style resolution, router), component tests with the
main scene fed by `tests/helpers/scripted_source.gd`, a stand-in that only
sends what a test pushes (routing, pending echoes, restyle, focus recovery),
component tests against the real server (`test_real_server.gd`, which the
Docker test stage builds from this repository), and a soak test that pushes 10,000 messages through and checks the
memory ceiling and paragraph caps. With Godot installed you can run the same
thing directly:

```sh
BELLWEATHER_SERVER=/tmp/bells/server/bellweather-server \
  godot --headless --path client -s addons/gut/gut_cmdln.gd -gconfig=res://.gutconfig.json
```

Without `BELLWEATHER_SERVER` the real-server tests are skipped as pending.

GUT 9.7.1 (MIT) is vendored in `addons/gut/` and left out of exports.

### Screenshots

`tools/screenshot.gd` plays a scripted session and saves PNGs. It needs a
display, so on Linux run it under Xvfb:

```sh
BELLWEATHER_SERVER=/tmp/bells/server/bellweather-server \
xvfb-run -a -s "-screen 0 1280x800x24" godot --path client \
  --rendering-driver opengl3 --audio-driver Dummy \
  --script res://tools/screenshot.gd -- /tmp/shots tour
```

Scenarios on the bundled server (or pass a `ws://` URL after the scenario):
`tour`, `small` and `menu`; `hotel` to play the hotel through to the final
report; `suggest` for completion as you type; `talk` for speaking to the clerk with say, ask, tell and discuss; `look` for looking through exits into the next room; `follow` for following another player through two rooms; `speech` for three players talking, each in a colour of their own; `playground` for The Bellweather Annex, the
playground world for the new engine core; `worlds`, `local`, `host` and `guest` for the
title and online play; `leave` for a host leaving a game under way; and `title`, `title_small`, `icon_sheet`, `map_glyphs` (the padlock and lift arrows at native and 3× size) and `grid`
(the 80×25 cell check from milestone 0), which need no server.

## Build

```sh
make godot
```

This runs `client/Dockerfile`, which downloads Godot 4.7.2 and its Linux export
templates (checked against their published SHA-512 sums), exports the project
headlessly to `client/build/linux/hotel-bellweather.x86_64`, and checks that
the build starts. Only Docker is needed. CI runs the tests and the same build
in `.github/workflows/godot.yml` for changes under `client/`.

To move to a newer Godot, change `GODOT_VERSION` and the two SHA-512 values in
`client/Dockerfile`. Check that Godot AI supports that version first.

## Sounds

`sounds/` holds the sound effects a world can play, one Ogg Vorbis file per
sound, named as the world names it (`rain-roof`, `steps-carpet`...). The
server sends `{type: "sound"}` cues and `SoundPlayer` (`src/audio/`) plays
them: one-shots share a few voices, loops fade in and out. Every sound is
CC0; `sounds/sources.textproto` records where each came from, its author
and what was done to it, and a Go test (`internal/sounds`) fails when a
file has no record or a world plays a sound that isn't here. Sounds are a
quiet background: the volume starts at 30%, and the files themselves sit
around -24 LUFS.

## Fonts

JetBrains Mono (SIL Open Font License, `fonts/JetBrainsMono-OFL.txt`), the
no-ligature variant, imported as MSDF so it stays sharp at any text size. It
covers the box-drawing characters.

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
