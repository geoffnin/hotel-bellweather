# JSON WebSocket protocol

Connect to `/ws` using WebSocket text frames. Send one JSON object per frame. Version 1 is negotiated during login or resume. A client should generate a unique `id` of 1–80 printable characters for each request and match replies by that ID. A request with an invalid ID is rejected with `BAD_REQUEST`; the reply still carries any nonempty ID that was sent. World events can arrive before the matching reply and can arrive while the client is idle.

| Operation | Additional fields | Behavior |
| --- | --- | --- |
| `login` | `version: 1`, `name` | Creates a temporary identity and returns its private reconnect token |
| `resume` | `version: 1`, `token` | Restores the identity and its place in a game, replacing any previous connection |
| `create` | `world` (optional) | Start Game: creates a game in the named world (the server's first when absent) with you as host, and returns its invite code |
| `join` | `code` | Joins the invited game in its lobby, if it hasn't started and isn't full |
| `command` | `text` | Runs a typed command within the player's game |
| `sync` | | Returns the current authorized view |
| `leave` | | Leaves the game, at any time, for the start. The seat stays, offline. A host who leaves before the end ends the game for everyone |
| `share` | | Puts your game online through the relay (the server's `-relay`) and returns the view with `game.online`, the code friends join with; sharing again returns the same code. Fails with `NO_RELAY` when the server has no relay |

```json
{"id":"1","op":"login","version":1,"name":"Driver"}
{"id":"2","op":"create"}
{"id":"3","op":"command","text":"start"}
```

After login, `create` and `join` are the only ways into a game. There is no operation that lists or browses games; players share invite codes outside the game. Before joining, `sync` returns a null `game` and `command` fails with `NOT_IN_GAME`.

Successful replies have `type: "result"`, the request `id`, `ok: true`, and a `data` object. Data includes `version`, `playerId`, `name`, `game` (null before joining) and `worlds`, the worlds a new game can play in the server's order (`id`, `name`; the first is the default). `create` with an unknown `world` fails with `NO_WORLD`. Login also returns `token`. A game view includes its `world` (`id`, `name`), the phase, invite code, host ID, current room, visible items, inventory, and the players in join order. Other players' room IDs are provided only when they share your room.

Use `game.acceptingPlayers` to decide whether to offer an invitation. It is true at the time of the view when the game is waiting for its start (or the world permits late joins), the game is below the world's player limit (`max_players`, default 4) and the server is accepting new players. Reservations survive disconnects. A later `join` still checks availability. Refresh with `sync` after a party change and treat a `draining` notice as closing admissions. A player in a game can still use `resume` while the game is live.

A connection that came through the relay from another computer is remote. It can't `create` or `share` (`HOST_ONLY`), `join` accepts only a shared game's online code, and `resume` works only for a seat in a shared game (or none). `join` takes either code: the game's own or its online one.

`phase` is `lobby` before the host starts, `playing` after, and `finished` once an action ends the game. A finished game accepts only `look`, `inventory`, `map`, `say`, `shout` and `help`; other commands, and `join`, fail with `FINISHED`. The lobby is the zone of the world's start room: players can move between its rooms, but no exit leaves it until the start. Use `room.id` for the actual room, which the world author chooses.

On failure, `ok` is absent and `error` contains `code` and `message`. Render command errors in the command stream. Errors such as `FULL`, `STARTED`, `HOST_ONLY`, and `NO_EXIT` can drive UI behavior. `DRAINING` means the server is restarting soon: `login`, `create`, and `join` are refused until it does, and so is `resume` for anyone not in a running game. Players in a game get a world-stream `draining` event, with `deadline` (Unix milliseconds) set to when the server stops at the latest, and can keep playing until then; their game and all its progress end with the restart. A player in a game whose connection drops can open a new one and `resume` within 10 seconds of connecting; they get the `draining` event again. Other connections are closed, and `/health` returns HTTP 503. Nothing survives a restart, so reconnect tokens and invite codes from before it return `INVALID_TOKEN` and `NO_GAME`. Use the message for display.

```json
{"type":"event","stream":"world","kind":"room","game":"ABCD1234","text":"Foyer\nA grandfather clock stands beside reception.\nExits: east, north."}
```

Moving puts the room you enter in the command stream as a `moved` event (`arrived` when the host's start ends: the party is moved to the world's entry room, or, when it has none, each player is shown their room with its new ways out), with `data.room` and `data.first`: the whole room on a first visit, and on a return only its name, what changed since you were last there, who is there and the exits. The world stream gets a short `room` note with `data.short`: the room's name and who is there. `look` (also `examine`, `describe`, `x`, `l`) with no target shows the whole room; with a target it describes an item, scenery, an NPC or a player in reach. While the party waits for the host, the world may narrate the wait as `travel` events at uneven intervals, and its opening after `start` may play out line by line. Any visible exit's word also works as a command on its own (`out`, `north`), unless it is also a command's name (`look`, `map`): such an exit needs `go`.

A world may enable guest starts, full descriptions on return and custom command words. What a player says to someone, and their reply, reach everyone in the room: the asker in the command stream, the others in the world stream. A closed exit can remain visible and return `BLOCKED` on attempted traversal. A `chime` event includes the clock entity ID in `data.clock` alongside `number`, `elapsedMs` and `near` (the player is in the clock's room), and its style is `chime.near` or `chime.distant`. Different clocks can chime at the same time.

Route events by `stream` (`command` or `world`). `kind` identifies the event, `text` is ready to display, and optional `data` carries structured details for some events. Optional `style` names the client style rule to draw the event in when it isn't the rule named after its kind (`dialogue` events are `npc`, `travel` is `scenery`). Optional `runs` splits `text` into pieces with their own `style`, and their text joins to exactly `text`: a room's text (any event whose `data.room` names it) starts with the room's name as a `room.title` run, `help` marks section titles `panel.heading` and each usage `verb`, and a player's speech (say, shout, and saying something to or asking someone) is in the style `speaker.<seat>`, their seat counting from 1 in the order players joined, with their name as a `speaker.<seat>.name` run, so a client can give each player a voice of their own. A `lobby` event (command stream, style `system`) tells a player who just created, joined or shared a game the world, the code to share and who types `start`. Display an unfamiliar event's text using its stream. Ignore unknown fields. Additive optional fields belong in version 1. Changes that alter existing meanings require a new version.

Panes are messages of their own type, sent to one player whenever what they show changes, and again to a new connection after `create`, `join` or `resume`. `{"type":"room"}` lists the player's room: `name`, `exits` (`dir`, plus `to`, the room's name, once the player has been there), `people` (other players and NPCs there), `things` (items there, `usable` when they have actions) and `party` (every player: `name`, `online`, `self`, and `where` when they share the room).

`{"type":"map"}` is what the player knows of the map they're on, and is sent only for worlds whose rooms are plotted. `map` is the floor's id, or the zone's when the zone has no floors; `floor` is its title; `here` is the player's room; `zone` has `id`, `name` and, for a zone with floors, `floors` in order (`id`, `map`, `name`, `label` = the short label for the floor list, `state` = `here`, `visited` or `known`). `nodes` are keyed by room id with `at` (`[x, y]`, north is −y), `state` (`visited`, or `remembered` for a room one visible exit away, which has no name), and, once visited, the author's `fill`, `icon` (a list) and `icon_color`. `links` mark visible exits that leave the map (`kind` `up`, `down` or `named`). `edges` are `[a, b]` for rooms side by side, `[a, b, "fade"]` when b hasn't been visited, and `[a, b, "named"]` for rooms that aren't side by side (a dotted line: exits may join any two rooms). Hidden exits, and rooms only they lead to, are never sent.

```json
{"type":"map","map":"hotel","floor":"Hotel","here":"foyer","zone":{"id":"hotel","name":"Hotel"},"nodes":{"foyer":{"at":[0,0],"state":"visited","name":"Foyer"},"hallway":{"at":[0,-1],"state":"remembered"}},"edges":[["foyer","hallway","fade"]]}
```

`{"type":"vocab"}` is what the player can type now, for highlighting and completion: `verbs` (command words, this world's own included, each mapped to the style `verb` or `verb.social`), `targets` (every name of the exits, things and people in reach, mapped to `exit`, `item`, `item.usable`, `name.npc` or `name.player`), `names` (each of those words mapped to the name of the thing it names, lower case without its article, so a list shows a thing once), `acts` (each verb mapped to the target words it can name now: `go` to the exits, `use` to what can be used, `say` and `talk` to the people who answer; completion offers nothing else after a verb, and nothing after a verb left out) and `speech` (verbs whose following words are the player's own).

`{"type":"sound"}` is a sound for one player to start or stop, from the player's `SoundStream` (std/panes): `sound` is its name in the client's own library (`client/sounds/<name>.ogg`), `volume_db` how much louder or quieter than the recording (left out is 0), `loop` plays it over and over until a cue for the same `sound` with `stop` ends it. A client without that sound ignores the cue, and a client stops every sound when the player leaves the game.

`{"type":"report"}` is the final report, drawn from the player's `ReportView` component (std/panes), which std/world attaches to every player when the game ends; it is sent again on reconnect. `world` is the world's name, `title` the headline ("Victory", "Defeat", "Game over"), `won` whether it reads as a win, `summary` how the game ended, and `stats` figures written whole, such as `"Time   12:40"`, in order. A `{"type":"report"}` with no `title` closes the report, as when the player leaves.

Dialogue events include `data.npc`. Inline dialogue also includes `data.topics` with IDs that work as exact ask commands. Scripted dialogue offers example questions in its display text.

The server caches the last 128 successful requests per connection. Resending the same bytes with the same ID returns the cached reply. Reusing a cached ID for a different request is an error. Each connection may send about 10 requests per second, with bursts of up to 60. The limit applies to retries as well: a retry that exceeds it receives `RATE_LIMIT` instead of the cached reply. The original request is not run again and its reply stays cached, so back off and resend the same bytes. After a connection loss, resume and inspect the current view before deciding whether to repeat a mutation. Reconnect tokens are private credentials. Share the invite code with other players.
