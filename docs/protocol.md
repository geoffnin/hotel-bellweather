# JSON WebSocket protocol

Connect to `/ws` using WebSocket text frames. Send one JSON object per frame. Version 1 is negotiated during login or resume. A client should generate a unique `id` of 1–80 printable characters for each request and match replies by that ID. A request with an invalid ID is rejected with `BAD_REQUEST`; the reply still carries any nonempty ID that was sent. World events can arrive before the matching reply and can arrive while the client is idle.

| Operation | Additional fields | Behavior |
| --- | --- | --- |
| `login` | `version: 1`, `name` | Creates a temporary identity and returns its private reconnect token |
| `resume` | `version: 1`, `token` | Restores the identity and reserved seat, replacing any previous connection |
| `create` | | Start Game: creates a game and returns the driver's seat and invite code |
| `join` | `code` | Reserves the next seat in the invited party’s starting room |
| `command` | `text` | Runs a typed command within the player's game |
| `sync` | | Returns the current authorized view |

```json
{"id":"1","op":"login","version":1,"name":"Driver"}
{"id":"2","op":"create"}
{"id":"3","op":"command","text":"start"}
```

After login, `create` and `join` are the only ways into a game. There is no operation that lists or browses games; players share invite codes outside the game. Before joining, `sync` returns a null `game` and `command` fails with `NOT_IN_GAME`.

Successful replies have `type: "result"`, the request `id`, `ok: true`, and a `data` object. Data includes `version`, `playerId`, `name`, and `game` (null before joining). Login also returns `token`. A game view includes the phase, invite code, host ID, current room, visible items, inventory, and seat roster. Other players' room IDs are provided only when they share your room.

Use `game.acceptingPlayers` to decide whether to offer an invitation. It is true at the time of the view if the host has yet to start, at least one seat is free and the server is accepting new players. Reservations survive disconnects. A later `join` still checks availability. Refresh with `sync` after a party change and treat a `draining` notice as closing admissions. A seated player can still use `resume` while the game is live.

Protocol v1 retains `phase` values `car` (waiting) and `hotel` (started). Use `room.id` for the actual room, which the world author chooses.

On failure, `ok` is absent and `error` contains `code` and `message`. Render command errors in the command stream. Errors such as `FULL`, `DEPARTED`, `HOST_ONLY`, and `NO_EXIT` can drive UI behavior. `DRAINING` means the server is restarting soon: `login`, `create`, and `join` are refused until it does, and so is `resume` for anyone without a seat in a running game. Seated players get a world-stream `draining` event, with `deadline` (Unix milliseconds) set to when the server stops at the latest, and can keep playing until then; their game and all its progress end with the restart. A seated player whose connection drops can open a new one and `resume` within 10 seconds of connecting; they get the `draining` event again. If the event has `reconnect`, open that new connection at that path on the same host and scheme instead of the usual `/ws` (a proxy may route only that path to the draining server). Other connections are closed, and `/health` returns HTTP 503. Nothing survives a restart, so reconnect tokens and invite codes from before it return `INVALID_TOKEN` and `NO_GAME`. Use the message for display.

```json
{"type":"event","stream":"world","kind":"room","game":"ABCD1234","text":"Foyer\nA grandfather clock stands beside reception.\nExits: east, north."}
```

Route events by `stream` (`command` or `world`). `kind` identifies the event, `text` is ready to display, and optional `data` carries structured details for some events. Display an unfamiliar event's text using its stream. Ignore unknown fields. Additive optional fields belong in version 1. Changes that alter existing meanings require a new version.

Dialogue events include `data.npc`. Inline dialogue also includes `data.topics` with IDs that work as exact ask commands. Scripted dialogue offers example questions in its display text.

The server caches the last 128 successful requests per connection. Resending the same bytes with the same ID returns the cached reply. Reusing a cached ID for a different request is an error. Each connection may send about 10 requests per second, with bursts of up to 60. The limit applies to retries as well: a retry that exceeds it receives `RATE_LIMIT` instead of the cached reply. The original request is not run again and its reply stays cached, so back off and resend the same bytes. After a connection loss, resume and inspect the current view before deciding whether to repeat a mutation. Reconnect tokens are private credentials. Share the invite code with other players.
