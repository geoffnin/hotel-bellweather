# Hotel Bellweather

[![CodeRabbit Pull Request Reviews](https://img.shields.io/coderabbit/prs/github/geoffnin/hotel-bellweather?utm_source=oss&utm_medium=github&utm_campaign=geoffnin%2Fhotel-bellweather&labelColor=171717&color=FF570A&link=https%3A%2F%2Fcoderabbit.ai&label=CodeRabbit+Reviews)](https://coderabbit.ai)

Hotel Bellweather is a multiplayer text adventure. This milestone delivers the Go server and a test client for exploring the hotel with up to four players per party.

## Local playtest

Builds, tests, and the playtest all run in Docker, so you only need Docker with Compose and `make`. From the repository root, run the server and two clients in separate terminals. The server listens on `127.0.0.1:3000` and keeps games only in memory, so stopping it ends them.

```sh
make server                 # any world: make server WORLD=path/to/world
make client NAME=Driver
make client NAME=Passenger
```

1. After login the only options are Start Game and Join Game. The driver enters `/create` to start a game and shares the invite code. The passenger enters `/join CODE`.
2. In the car, try `look radio`, `use radio` and `open glove compartment`. The actor gets a command result and the passenger sees the action in the world stream. Small details of the ride drip into the world stream every 25 seconds.
3. The host types `start`; the arrival plays out over about 12 seconds and the party steps into the foyer. The car stays at the curb: `go out` from the foyer leads to the front steps, and `go car` from there gets back in. In the foyer, try `help`, `talk clerk`, and `ask clerk where did you leave the brass key?`.
4. Have one player go `north` to the grand staircase, `north` again up it and `west` into the first-floor hallway. The player in the foyer can `shout Can you hear me?` and `use bell`. The player in the hallway can now go `south` through the revealed door.
5. Stay connected for five minutes to hear the clock chime. For a quick automated check, run the end-to-end suite.

The client prefixes messages with `[command]` or `[world]`. Use `/sync` for your current view and `/quit` to disconnect. To reclaim a seat, launch the client again with the private token printed at login: `docker compose run --rm client -token TOKEN`. To connect to another endpoint without starting the local server, run `docker compose run --rm --no-deps client -url wss://YOUR_DOMAIN/ws`, and add `-token TOKEN` to reclaim a seat there. Outside Docker, the server defaults to `127.0.0.1:3000` and accepts `-addr`, `-world` (the default world), `-worlds` (a directory of worlds, one per subdirectory, that players pick from when they start a game; the headless client takes `/create WORLD`), `-drain`, `-check` (validate the world, print JSON and exit), `-relay URL` (the relay that puts shared games online; see [player-hosted-multiplayer.md](docs/player-hosted-multiplayer.md)), and `-log-dir DIR` (where games write logs; also `$BELLWEATHER_LOG_DIR`). Only a game created with `"log": true` writes one, a file of its own of everything that happens in it; without `-log-dir` the server refuses such a create. `-read-log FILE` prints a log as text: every command, signal, system run, change and line told, in order. In the desktop client, `run WORLD --log` starts a logged game on its bundled server, which keeps logs in `game-logs/` in the client's user data folder; the terminal's `logs` command opens it. Reconnect tokens last until the server restarts, except that a token without a seat in a game expires after a day, counted from login or from when its game expired.

## Architecture

```mermaid
flowchart LR
    Client[Headless clients] <-->|JSON WebSockets| WS[Transport]
    WS --> Admission[Login, then Start Game or Join Game by invite]
    Admission --> A[Party A queue and game goroutine]
    Admission --> B[Party B queue and game goroutine]
    A & B --> World[Shared world definitions]
    A & B -->|Addressed events| WS
```

There is no party directory: players reach a game only by starting one or by joining with its invite code. Each game's goroutine processes commands in order. It applies the rules to a candidate state, replaces its state, then sends observations to the players who can see or hear them. Nothing is stored: games and reconnect tokens live in memory, so a restart ends every game. On SIGINT or SIGTERM the server drains first, refusing new players and games while connected players finish, for up to `-drain` (default 15 minutes). The game rules work with in-memory state and authored content. The headless client lives in `tests/client` and communicates through the same wire protocol a Godot client can use.

The Godot desktop client is in `client/`: a terminal-style UI that plays on the game server bundled with it (or any server you point it at). `make godot-test` runs its tests and `make godot` exports it to `client/build/`; see [client/README.md](client/README.md).

### Game state

The engine is an entity component system in [internal/core](internal/core). Every room, exit, thing and person is an entity; components are protobuf messages declared in component packages ([components/](components/README.md)), and all behaviour is TypeScript systems that the server runs on [goja](https://github.com/dop251/goja). Each game is its own `core.Game`, so parties share only the compiled world. See the [world authoring guide](docs/authoring-worlds.md).

[internal/game](internal/game) runs one game for the server: the roster, the clock, and the panes each player was last sent. The [session](internal/game/session.go) runs each operation on the live game with a journal of its changes, keeps them and publishes the output only if the operation succeeds, and undoes them otherwise.

## Verification

| Suite | Command | Coverage |
| --- | --- | --- |
| Unit | `docker compose run --rm dev go test ./internal/core ./internal/game ./internal/protocol` | The engine, walkthroughs of every shipped world, script type checks, sessions and rollback, and request validation |
| Component | `docker compose run --rm dev go test ./internal/admission` | Login and reconnect, picking a world, pause and expiry, sharing, and draining |
| End to end | `docker compose run --rm dev go test ./tests/e2e` | Separate server process and real WebSocket clients, multiple parties, car and hotel flows, speech and event isolation, item contention, chimes, restarts, and draining |
| All with race detection | `make test` | All automated suites |
| Lint | `make lint` | Static analysis and formatting rules in `.golangci.yml`, with the golangci-lint version pinned in the `Dockerfile` |

Every command runs in the dev container, the same one CI uses. Prefix any other command with `docker compose run --rm dev`, or open a shell there with `make shell`. `make build` writes Linux server and client binaries to `bin/`.

The end-to-end suite points the server at `tests/worlds/observatory` and starts a fresh server for each scenario. A private subprocess pipe advances the clock. A smoke test also runs the authored hotel. Desktop rendering, chime presentation, and dialogue presentation still need desktop playtests.

LLM-driven playtests run with `make playtest`; see [LLM playtests](docs/playtest.md).

The world editor is being rebuilt on the engine core; see [World editor](docs/world-editor.md).

See the [wire protocol](docs/protocol.md), [world authoring guide](docs/authoring-worlds.md), and [decision log](docs/decisions.md).
