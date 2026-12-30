# Decisions

Record date, status, rationale, and replacements here. Dates use the owner's timezone.

## 2026-12-09 — Approved scope and architecture

- **Approved:** Build the server and a headless client first. The eventual custom-rendered desktop client remains the product direction, but desktop UI, OS selection, packaging, and visual dialogue comparisons are deferred. This supersedes the handoff's desktop-first delivery sequence.
- **Approved:** One always-on DigitalOcean Droplet, one authoritative server process hosting isolated four-player games, WebSockets (TLS via a reverse proxy in deployment), SQLite when persistence is needed. Simplicity and predictable costs outweigh Fargate/Spot orchestration.
- **Approved:** Temporary display names, private invite codes, host in the driver's seat, three passenger seats; no public discovery or account system. Each started game becomes its own hotel.
- **Approved:** Separate command and world streams. Server owns seating, room membership, objects, observation recipients, and the clock. Ordinary speech stays in a room; shouts pass only one sound-carrying exit.
- **Approved:** Sandbox exploration, an atmospheric five-minute clock, no victory/defeat or timed threats yet. Later scenarios remain future work.
- **Approved:** End-to-end tests launch a real server pointed at their own world directory. Headless clients log in, create/join games, and validate interactions across multiple players and multiple parties.

Source: [original specification](mud-game-spec.md), and the owner's architecture and implementation instructions in this conversation.

## 2026-12-09 — Approved first gameplay choices

Confirmed by the owner before implementation:

- Solo starts; new players may join only before departure. Disconnected players retain seats and reconnect with private tokens. Original host retains start authority.
- Clock starts on hotel arrival. Empty games pause after a short reconnect grace period; resumed games retain elapsed game time. No host migration initially.
- Reception bell reveals a hallway door once per game. A fresh game resets the event.
- Authored `talk clerk` / topic-command dialogue provides a clue. Desktop presentation experiments follow later.

## 2026-12-09 — Implementation choices

- **Superseded:** TypeScript on Node.js 24 was the initial implementation choice. Replaced by the owner's Go/JSON decision below before completing the milestone.
- **Superseded** by [2026-12-12 — Typed world files](#2026-12-12--typed-world-files): A directory with a `world.json` entry point, referencing separate car and hotel JSON files. Validate references at startup and fingerprint content so incompatible saved games cannot silently load under changed content.
- **Superseded** by [2026-12-10 — Batched game saves](#2026-12-10--batched-game-saves): Save complete game snapshots transactionally after mutations, before publishing observations. Store hashed reconnect tokens; memory serves reads. SQLite is local to one process, not shared across Droplets.
- **Selected default:** Shouts include the source room. ~~Speech has exactly one world-stream echo.~~ Superseded 2026-12-14 (owner's ask): the speaker gets their line once as a command-stream `speech` reply ("You say: …"), and the world-stream `speech` event goes only to the other players who hear it. NPC replies are private command-stream messages for this prototype. No partial/muffled speech experiment yet.
- **Selected default:** 30-second empty-game grace, 24-hour empty-game retention. Server downtime pauses games on restoration. Reconnect restores a current authorized view; full historical transcript replay is deferred.

## 2026-12-09 — Saved games keep their world version

- **Superseded** by [2026-12-10 — No database; drain on shutdown](#2026-12-10--no-database-drain-on-shutdown). The database archives each world's canonical content under its fingerprint. On startup, a saved game whose fingerprint differs from the current world loads its archived content instead of stopping the server, so a deploy that edits world JSON no longer fails while saved games exist. New games use the current world. Archived content must hash to its fingerprint and pass current validation; a saved game with no archived copy still stops startup. Unused copies are pruned at startup. The new table is additive and keeps schema version 1, so the previous release can still open the database on rollback. That release still cannot restore games saved under a different world fingerprint, so once games exist on edited content, rolling back to it stops startup until those games expire or are removed.

## Open / deferred

- Desktop OS/framework, custom rendering, color/size, dialogue presentation experiments, and manual atmosphere/readability playtests.
- Persistent accounts, host migration, in-progress admission, scenario endings and threats.
- **Superseded:** Public lobbies (a browsable list of games with open/closed controls) were deferred here. Replaced by [2026-12-10 — Removed the lobby directory](#2026-12-10--removed-the-lobby-directory): no party directory is planned for now.
- Droplet region/size/domain and actual deployment. Deployment configuration will be supplied, but provisioning is outside this milestone.

## 2026-12-09 — Approved Go implementation and protocol

- **Approved:** Go server and headless client; JSON over WebSockets. This replaces the TypeScript scaffold and the proposed protobuf/C# integration. A future Godot client can use its native JSON and WebSocket APIs.
- **Approved:** One owning goroutine and bounded command queue per game. Infrastructure is separated from game rules and immutable content definitions. Changes are persisted before observations are published; read-only commands need no snapshot write. (Persistence timing superseded by [2026-12-10 — Batched game saves](#2026-12-10--batched-game-saves).)
- **Selected:** Typed Go protocol envelopes, additive optional JSON fields, protocol-major negotiation, explicit errors, and private reconnect tokens. Unknown fields are tolerated; identity is always taken from the authenticated connection.
- **Selected:** Gorilla WebSocket and mattn/go-sqlite3. (SQLite superseded by [2026-12-10 — No database; drain on shutdown](#2026-12-10--no-database-drain-on-shutdown).) SQLite uses WAL, FULL synchronous commits, and one database connection. Building required CGO/a C compiler while SQLite was in use (now only the race detector in the dev image needs cgo); deployment is a compiled executable with no Node runtime.
- **Selected:** Request IDs correlate replies. Clients never automatically retry a timed-out mutation. Resume returns an authorized current view, not historical transcript replay.
- **Selected:** Unit tests beside the engine; component tests beside loader/storage/admission; E2E tests run the server in a separate process with real WebSockets and a test-owned world directory. Clock control uses a private test-process pipe, not the public protocol.

## 2026-12-10 — Removed the lobby directory

- **Approved:** After login the only options are Start Game (protocol `create`, which returns an invite code) and Join Game with an invite code (protocol `join`). There is no party directory, public lobby list, or open/closed setting, and none is planned for now. The server's `internal/lobby` package is renamed `internal/admission` to match. This supersedes the deferred public lobby list and discovery controls.

## 2026-12-10 — Batched game saves

- **Superseded** by [2026-12-10 — No database; drain on shutdown](#2026-12-10--no-database-drain-on-shutdown). Game state lives in memory, and moves are published without waiting on storage. Each game is saved as a complete snapshot at most every 30 seconds while it has unsaved changes (`game.SaveMS`, checked by the server's one-second tick), and at once when a game is created, a player joins, resumes, or leaves, and on graceful shutdown. A crash can lose up to about 30 seconds of a game's play; a deploy or restart loses none. This cuts writes to roughly one per active game every 30 seconds, which keeps a hosted database such as Firestore within its free tier, and keeps storage latency out of every move.
- A save that fails discards only the change that triggered it, and nothing from that change is published. Earlier unsaved changes stay in memory and the next checkpoint retries them.

## 2026-12-10 — No database; drain on shutdown

- **Approved:** The server stores nothing. Games, seats and identities live in memory (account records keep only reconnect-token hashes; a connection's short replay cache can still hold its own raw token until it closes), so a crash or restart ends every game, and that is acceptable. This supersedes SQLite, the batched saves, and archived world versions above; the Firestore backend that was proposed instead was dropped. World edits take effect on restart.
- **Approved:** On SIGINT or SIGTERM the server drains: `/health` returns 503, `login`, `create` and `join` that would otherwise succeed fail with `DRAINING` (earlier errors such as `ALREADY_IN_GAME` still win), connections without a game are closed, and seated players get a `draining` notice with the real deadline (and the warning that their progress ends with the restart) and keep playing. A seated player who drops can reconnect and `resume` their seat; a new connection that hasn't done so within 10 seconds is closed. The server exits when the last player leaves or after `-drain` (default 15 minutes); a second signal closes it at once.
- **Selected:** Identities without a seat expire after a day without one (`admission.IdentityTTL`), counted from login or from when their game expired.

## 2026-12-11 — Godot client, first build

- **Implemented** the "MUD terminal client — Godot development plan" milestones 0–5 and 7 in `client/`, against a local `FakeServer`. The map widget (milestone 6) waits for approval. The network transport stays out of scope; it plugs in as a `MessageSource`.
- **Selected:** GUT 9.7.1 for client tests, vendored in `client/addons/gut/` and run headlessly in Docker (`make godot-test`) and in CI.
- **Selected:** Each pane keeps settled lines in an append-only History label (own scrolling, no `fit_content`) and lines that still have effects or a pending echo in a small Recent label. Measured in Godot 4.7.2: `fit_content` on a 2,000-line label costs about 80 ms per appended line, and `remove_paragraph(0)` about 1.5 ms per line, so History is trimmed by one rebuild every 250 lines instead (about 90 ms).
- **Pending, placeholder chosen:** vector font, JetBrains Mono NL imported as MSDF (not a bitmap font at integer scale).
- **Pending, placeholder chosen:** world pane on the left with 55% of the columns.
- **Pending, placeholder chosen:** map and party panels not in the first playable release.
- **Pending, placeholder chosen:** no text selection in output panes; clicks return focus to the prompt.
- ~~**Approved (2026-12-14):** the player's own `say` and `shout` lines are echoed once, as a command-stream reply ("You say, …"), never in the world pane. The server does this itself, so every client gets it.~~ Superseded 2026-12-30 (owner's ask after a playtest): the speaker gets no echo at all, because the command line they typed already shows their words. Only the players who hear it are told.
- **Pending, placeholder chosen:** screen shader ships on at strength 0.6 with low curvature and scanlines; F3 or `/screen off` turns it off.
- **Pending, placeholder chosen:** Linux desktop first, Godot 4.7.2.
- **Pending, placeholder chosen:** style sheets are JSON as in the plan; `version` is read but mismatches are not handled yet. Unknown properties, effects and fonts are ignored and logged.
- **Pending, placeholder chosen:** the default contract fixes the properties `font`, `size` (a multiplier, 0.5–3), `color`, `bg`, `bold`, `italic`, `underline`, `strike`, `dim`, `effect`, `intensity` (0–1) and the effects `pulse`, `faint`, `tremble`, `arrive`. A sheet may also override `base`.
- **Pending, placeholder chosen:** the server can only pick fonts bundled with the client (`mono`, `mono-bold`).
- **Pending, placeholder chosen:** the vocabulary message replaces the whole vocabulary each time and is resent on room changes and when people come and go. An optional `speech` list names verbs whose words are never highlighted (default `say`, `shout`, `whisper`).
- **Manual check still needed:** readability with effects on and off over a long session, and how near and distant chimes come across. Record results here.

## 2026-12-11 — Map and room panes

- **Approved:** The world column splits into a top row (map, and a room pane beside it) and the world stream below it, which grows up from the bottom like a log. The command pane leaves a blank line before each command and before the prompt.
- **Approved:** The map is a node graph after Geoff's reference: ring nodes on a grid with short connectors; cream for visited, grey for remembered, a blue fill for special rooms, an amber fill for you, with a dark gap inside filled rings; a dot is a server-set marker on a room (something special there, or where a sound such as a scream came from), not an NPC tracker; the server can set each room's fill and dot color (red dot by default, amber always marks you); big rooms as loops of nodes. The header reads "FLOOR · Room".
- **Approved:** Fixed zoom whatever the floor's size, with a camera dead zone (40% of the pane each way) that pulls the camera along when you leave it. Only nodes and edges in view are drawn.
- **Approved:** The room pane is a list: exits, people, things you can interact with (usable ones first), and the party without yourself.
- **Pending, placeholder chosen:** the server sends the whole known map in `{type: "map"}` and the room details in `{type: "room"}` after each change. Incremental map updates can come later if floors get large. The real server sends neither yet; the fake server does.
- **Pending, placeholder chosen:** map row 11 cells tall; the room pane takes up to 31 columns but no more than half the column, shortening long names with an ellipsis.

## 2026-12-11 — World stream and pane frames

- **Approved:** The world stream uses a quiet gutter: a faint mark (▸ room, ❝ speech, ! event, ♪ sound) only where the kind of message changes, none for background kinds. Mark colors are style rules `gutter.<kind>`, so a server sheet can change them. Chosen over chapters, a loud gutter, distance-as-indent and a thread line.
- **Approved:** The world stream gets its own short room note (name, first sentence, who's here, no exits); `look` keeps the full description in the command stream. Effects stay per stream as before.
- **Approved:** Panes lose their boxes; single 1px lines separate them, like the column divider, and titles sit in the pane's top row.
- **Pending placeholder:** The real server will need to send the short world-stream room note itself; the fake server builds it from the first sentence for now.

## 2026-12-11 — Map room style

- **Approved:** Map rooms are bracketed boxes packed side by side with a narrow gap, open on each side with a way through, with a filled square inside (gap between fill and outline). Neighbours have no connector line; rooms more than a cell apart still get one. Chosen over rings, small boxes with path lines, and a floor plan with shared walls. The ring style stays available as `node_style = "ring"`.
- **Approved:** Locked doors are an orange bar across the doorway; the server marks an edge `[a, b, "locked"]`.

## 2026-12-12 — Typed world files

- **Approved:** World content moves from JSON and RiveScript files to text-format protobuf (`.textproto`) with a versioned schema, `bellweather.world.v1`, so every format change can be checked and converted. It is not used on the wire. Each file's only comment is a first line naming its message type.
- **Approved:** World files are edited through the world editor, not by hand, so formatting and comments don't need to survive a save.
- **Approved:** Every piece of prose records who wrote it: a person, an AI, or a person and then an AI, keeping the person's original wording. Content converted from JSON has no origin recorded.
- **Approved:** The world editor is a local JavaScript web app. The server runs on any world directory (`make server WORLD=…`) and can check a world without starting (`-check`).
- **Selected:** NPC phrasings sit beside their question and reply in one dialogue file. The loader still matches them with the restricted RiveScript matcher underneath; redirects are gone because a question simply lists more phrasings. Replacing the matcher is a later step.
- **Selected:** Breaking schema changes are caught in CI by `buf breaking` against main.

## 2026-12-13 — Floors, stairs and portals on the map

- **Pending, placeholder chosen:** Each world-editor map (floor, cellar, attic, mirror world) is its own map in the pane, named in the header ("MIRROR WORLD · Reversed lounge"). The map message carries a `map` id; a new id puts the camera on you.
- **Pending, placeholder chosen:** Exits that leave the map are marks inside their room from a per-node `links` list: triangles for up and down (stacked when both), a violet ring for a portal, a diamond for a named way out. Cut out of the fill on filled rooms; orange when locked.
- **Pending, placeholder chosen:** A named exit to a room on the same map is a dotted line (`[a, b, "named"]`), not a doorway. Compass exits are unchanged.
- **Pending:** Hidden exits and rooms are never sent until revealed. The real server sends no map messages yet.
- **Pending, placeholder chosen:** Authors can draw any icon in a room: a node's `icon` is a name from a default set or any symbol, with optional `icon_color`; a link's `icon` replaces its default mark. Drawn single-color from bundled Noto Sans Symbols 2 and Noto Emoji (about 3 MB), no system fallback. The world format will need a room (and exit) map icon field.
- **Pending, placeholder chosen:** Room icons both add and override: `icon` (one or a list) adds beside the automatic marks; `draw` (one, a list, or empty) replaces everything drawn inside the room.
- **Pending, placeholder chosen:** Worlds can define their own named icons, sent by the server on connect (`{type: "icons"}`) as a symbol or an SVG, so clients don't need updating for new icons. Server names win over built-in ones; unknown names draw `?`.

## 2026-12-13 — Dialogue matching and its improvement loop

- **Approved:** No AI calls in the live game. AI may help authors at build time (writing examples and replies), with provenance recorded.
- **Approved:** Players can say anything to an NPC. The NPC answers when it is confident, asks which of two questions was meant when it is torn, and otherwise says it didn't understand. A confident wrong answer is the metric to drive down.
- **Approved:** Build this first slice (matcher, eval, turn logging, triage) stacked on the typed world files PR.
- **Selected:** Matching is layered: authored phrasings first, then the nearest example by meaning using the static embedding model minishlab/potion-base-8M (MIT, about 30 MB, microseconds a line, pinned by revision and checksum), with near misses and off-topic lines as negative examples. Chosen over TF-IDF and spaCy vectors after a prototype (84% right and 93% of off-topic lines rejected on held-out sentences, against 0% for phrasings alone).
- **Pending placeholder:** threshold 0.45 and clarify margin 0.03 per dialogue; per-NPC tests files with a regression set that gates CI and a held-out set that is only scored.
- **Pending placeholder:** the event log is local files only for now; upload to S3-compatible storage comes with the wider event log. Only dialogue turns are logged so far.
- **Pending placeholder:** the clerk's new examples, near misses, off-topic lines and the who/place/going-on questions were written by Claude and are marked as AI-written, unreviewed.

## 2026-12-13 — Plain Droplet hosting

- **Approved:** Host on one DigitalOcean Droplet with no load balancer, database, registry or Terraform. Replaces the GCP design (Terraform via Infrastructure Manager, Container-Optimized OS, metadata watcher, Workload Identity Federation), which was never provisioned. Chosen for ergonomics over the free GCP tier.
- **Approved:** Deploys run over SSH from `deploy/` scripts: build the image, upload it, blue/green swap with a drain behind Caddy. Clients reach the server through a DNS name.
- **Approved:** GitHub runs the scripts: the Droplet workflow deploys every push to main and offers setup, status, rollback and event collection as manual runs. The same scripts still work from a laptop.
- **Selected:** The event log stays on the Droplet's disk and is collected periodically with `deploy/collect-events.sh`. S3-compatible upload remains optional for later.
- **Pending:** No staging environment for now.

## 2026-12-14 — Two GCP VMs: dev and play

- **Approved:** The server runs on two plain Compute Engine VMs instead of a Droplet: `dev.hotelbellweather.com` and `play.hotelbellweather.com`. The `deploy/` scripts are unchanged in shape; they now run over SSH as a sudo user rather than root, since GCP disables root SSH.
- **Selected:** The Deploy workflow (renamed from Droplet) has two GitHub environments, `dev` and `play`, each with its own host, domain, host key and SSH key. Every push to main deploys to dev; play deploys from a `play/*` tag (such as `play/v1`) or a manual run. Replaces "no staging environment for now".

## 2026-12-14 — World format v2: one table of entities

- **Approved:** World data is one table of entities, like Blender's data model, so the editor can offer many views (outliner, map, spreadsheet, logic graph) onto the same rows. Each entity has a world-unique id, a name and optional component submessages; its kind comes from its components.
- **Approved:** The world itself is an entity, and its settings (`intro`, `spawn`) are its components. Replaces the `World` manifest and the hard-coded `car` default.
- **Approved:** Zones (such as the hotel and the car) are entities, and rooms name their zone with a `location`. Files are storage only.
- **Approved:** Exits are entities, not a list on each room. One exit entity serves both directions, so a door has one state and rules can name it. Chosen over an exit component because it keeps every exit a row that queries, rules and state can reach.
- **Selected:** A thing's `location` on disk is where it starts; in play it changes (a carried item is in its player). A thing with no location starts offstage until something places it, rather than in a placeholder room.
- **Selected:** Flags stay global strings in v2. Moving them to per-entity state and named events is a separate change.
- **Selected:** The loader rejects any component an entity's kind does not support yet, rather than ignoring it. v1 is kept only for `cmd/world-migrate`.

## 2026-12-14 — World editor: local Go server with a web UI

- **Approved:** The world editor is a local Go program (`cmd/world-editor`) that serves a React UI in the browser. Go reads and writes the files and runs the world loader on every edit, so the loader stays the only validator and there is no Node helper. Chosen over building the editor in Godot (slow to build tables and forms, poor protobuf support) and Dear ImGui (much hand work).
- **Approved:** The first version has a placeholder for every planned workspace and one complete workflow: editing entities and their components (first in a Layout workspace, then in the spreadsheet; see below).
- **Selected:** Edits stay in memory until Save, which writes only when the whole world loads and no file changed on disk meanwhile.
- **Selected:** The schema marks reference fields with a `(ref)` field option, so the editor builds pickers and "Used by" lists from the schema.
- **Pending:** Embed a Godot web export of the client's text panel for exact previews; wrap the page in a desktop window (Wails) if a browser tab isn't enough.
- **Approved (owner's ask, same day):** The spreadsheet (Data workspace) replaces the Layout workspace as the complete workflow.
- **Approved (owner's ask, same day):** Entities have no kinds. Rules about which components combine belong to components; the editor's templates are starting sets of components with a default icon, as Godot offers node types.
- **Approved (owner's ask, same day):** Every entity lives in one file, `world.textproto`; `include` is gone (reserved in the schema, and rejected with a clear error if an old world still uses it). buf's breaking check now allows deleting a field whose number and name are reserved.

## 2026-12-15 — Player-hosted games with a Cloudflare relay

- **Approved:** The game is for the owner and about three friends. Games run on players' own computers: the desktop client bundles the Go server and runs it on 127.0.0.1. This replaces the dev and play VMs, which are switched off once online hosting works. No transition plan is needed (no live games). See [player-hosted-multiplayer.md](player-hosted-multiplayer.md).
- **Approved:** Friends reach a hosted game through a small Cloudflare Worker with one Durable Object per game, on the Workers Free plan. Chosen over Tailscale (each friend would install and sign up for a VPN), `cloudflared` Quick Tunnels (meant for testing), and a gateway on a VM (keeps the bill).
- **Approved:** Over-the-air updates also deliver the server binary, so friends stay on matching versions; GitHub Releases stays the update host.
- **Selected:** `relay/wrangler.jsonc` is an exception to the textproto rule for on-disk config: Cloudflare's `wrangler` reads only its own format.
- **Approved:** The VM hosting is removed: the `deploy/` scripts, the Deploy workflow and its GitHub environments, and the drain `reconnect` path that only the blue/green proxy used. The server's drain on shutdown stays. Supersedes the 2026-12-13 and 2026-12-14 hosting entries.
- **Selected:** The host puts a game online with a `share` command, which returns a separate online code from the relay; friends type `join CODE` as before, and with the bundled server a code always goes through the relay (nobody else can reach a game's own code there). Connections from the relay are remote: they can't start or share games, join only shared games and resume only into them.

## 2026-12-16 — The server owns game facts

- **Approved (owner's ask):** The server says everything about the game and the client only draws it. Events carry their `style` and styled `runs` (room titles, help layout), chimes say whether they're near, a `vocab` pane lists the words in reach, and a `lobby` notice says who starts. The client no longer parses room text, builds a map from your moves, keeps its own verb list, restyles event kinds, or fetches the whole game view after every world event.
- **Approved (owner's ask):** `FakeServer` is retired. The client has no offline stand-in; component tests use a stand-in that only sends what a test pushes, and `test_real_server.gd` plays on the real server, built by the client's Docker test stage. Screenshot scenarios that showed fake-only map features (lifts, the mirror world, the 1,000-room corridor) are gone; `MapView` still draws them from map data.
- **Resolved:** the 2026-12-11 placeholders above about the fake server sending map, room and short room notes: the real server sends all three.
- **Fixed (from an outside review):** a game's messages reach only players seated in it now. A player who left a finished game keeps an offline seat there, and its panes used to reach them in their next game. Joining seats the player before the game publishes their first panes; a failed join takes the seat back. Panes are no longer built for offline players (a returning player is sent all of them again).
- **Declined (same review):** per-tick tuning (paused-game maintenance, state cloning, pane caching, lock scope, account indexes). It saves microseconds a game for a game of four friends, and puts rollback and ordering at risk.

## 2026-12-16 — No invites once a game has started

- **Approved:** `share` fails with `STARTED` once the game has started (and with `FULL` or `FINISHED` when nobody new could join), so no new invite code is handed out after the start. A code shared before the start stays registered with the relay until the game expires or the host's server quits, because the players already seated reconnect through it; anyone new who joins by it after the start gets `STARTED`, as before.

## 2026-12-24 — The old engine is gone

- **Approved (owner's ask):** Every world runs on the engine core (`internal/core`, component packages, TypeScript systems). The old engine (`internal/game`'s rules, `internal/world`), the v1 and v2 world formats and their migrator are deleted. `internal/game` now only runs a core game for the server: roster, clock and panes.
- **Approved (owner's choice):** The world editor's Go server and desktop app go with the old engine, since they read only the v2 format. The React UI in `editor/` stays for the editor's rebuild on the core.
- **Approved (owner's choice):** The dialogue matcher (phrasings, the embedding model, `dialogue-eval`, `dialogue-triage`) goes too. People answer by topic (`std.talk`). The server keeps accepting `-model`, and ignores it, because clients already installed pass it to the server an update gives them. Telemetry keeps the `DialogueTurn` message so old logs still decode; the server writes no event log now, and `-telemetry-dir` is gone.

## 2026-12-28 — Each game writes a log of everything that happens

- **Approved (owner's ask):** A game can write every command, signal, system run, change (move, attach, detach, set), line told and problem to a log file of its own, as `bellweather.telemetry.v1.Event` records, so a run can be read back after the game. The core keeps a trace while an operation runs, and a rolled-back operation's trace goes with it. The server writes logs with `-log-dir` (or `$BELLWEATHER_LOG_DIR`, which the desktop client sets, because an older bundled server ignores it where an unknown flag would stop it), and `-read-log FILE` prints one.
- **Approved (owner's choice):** Logs stay on the player's computer; the owner attaches one to a thread for review. No upload.
- **Approved (owner's ask, 2026-12-28):** Logs are opt-in per game. The server's configuration (`-log-dir`) says whether it keeps logs and where; a game writes one only when its `create` asks with `log`, which the client sends for `run WORLD --log`.

## 2026-12-29 — Map glyphs

- **Approved (owner's choice):** Locked doorways use a compact, upright orange padlock centered in the gap, uniformly scaled to 70% of the original silhouette. Elevators use paired up/down arrows rather than the horizontal grille. Room geometry, colors and map semantics stay the same.
- **Approved (owner's ask):** Both are drawn on a pixel grid (the padlock 5 by 6 pixels with its shackle as wide as the body, the arrows 11 by 11) and set on whole screen pixels, because a texture shrunk to that size blurs. A world's own SVG icons are rasterised at the size they are drawn rather than shrunk from 64 pixels.
