# Hotel Bellweather

[![CodeRabbit Pull Request Reviews](https://img.shields.io/coderabbit/prs/github/geoffnin/hotel-bellweather?utm_source=oss&utm_medium=github&utm_campaign=geoffnin%2Fhotel-bellweather&labelColor=171717&color=FF570A&link=https%3A%2F%2Fcoderabbit.ai&label=CodeRabbit+Reviews)](https://coderabbit.ai)

Hotel Bellweather is a multiplayer text adventure. This milestone delivers the Go server and a test client for exploring the hotel with up to four players per party.

## Local playtest

Builds, tests, and the playtest all run in Docker, so you only need Docker with Compose and `make`. From the repository root, run the server and two clients in separate terminals. The server listens on `127.0.0.1:3000` and keeps games in a local Firestore emulator. The emulator holds data in memory only, so stopping it with `make clean` or `docker compose down` wipes it.

```sh
make server
make client NAME=Driver
make client NAME=Passenger
```

1. After login the only options are Start Game and Join Game. The driver enters `/create` to start a game and shares the invite code. The passenger enters `/join CODE`.
2. In the car, try `examine glove compartment` and `open glove compartment`. The actor gets a command result and the passenger sees the action in the world stream.
3. The driver types `start`. In the foyer, try `help`, `map`, `talk clerk`, and `ask clerk key`.
4. Have one player move `north` into the hallway. The player in the foyer can `shout Can you hear me?` and `use bell`. The player in the hallway can now go `east` through the revealed door.
5. Stay connected for five minutes after arrival to hear the first chime. For a quick automated check, run the end-to-end suite.

The client prefixes messages with `[command]` or `[world]`. Use `/sync` for your current view and `/quit` to disconnect. To reclaim a seat, launch the client again with the private token printed at login: `docker compose run --rm client -token TOKEN`. To connect to another endpoint without starting the local server, run `docker compose run --rm --no-deps client -url wss://YOUR_DOMAIN/ws`, and add `-token TOKEN` to reclaim a seat there. Outside Docker, the server needs a Firestore project in `-project` or `GOOGLE_CLOUD_PROJECT`, or, for the emulator, `FIRESTORE_EMULATOR_HOST` plus any project name, such as `GOOGLE_CLOUD_PROJECT=demo-local`. It also accepts `-addr` (default `127.0.0.1:3000`), `-world`, `-database` (the Firestore database ID), and `-deployment`. `-deployment` names this server's games, such as `production` or `staging`, and only one server at a time can use a name.

## Architecture

```mermaid
flowchart LR
    Client[Headless clients] <-->|JSON WebSockets| WS[Transport]
    WS --> Admission[Login, then Start Game or Join Game by invite]
    Admission --> A[Party A queue and game goroutine]
    Admission --> B[Party B queue and game goroutine]
    A & B --> World[Shared world definitions]
    A & B --> DB[(SQLite snapshots)]
    A & B -->|Addressed events| WS
```

There is no party directory: players reach a game only by starting one or by joining with its invite code. Each game's goroutine processes commands in order. It applies the rules to a candidate state, keeps the result in memory, then sends observations to the players who can see or hear them. Games are saved to Firestore every 30 seconds while they change, and at once on create, join, resume, leave, and shutdown. The game rules work with in-memory state and authored content. The headless client lives in `tests/client` and communicates through the same wire protocol a Godot client can use.

## Verification

| Suite | Command | Coverage |
| --- | --- | --- |
| Unit | `docker compose run --rm dev go test ./internal/game ./internal/protocol` | Command grammar, seating, authority, speech, clock boundaries, and request validation |
| Component | `docker compose run --rm dev go test ./internal/world ./internal/admission ./internal/store` | World validation, login and reconnect, pause and expiry, Firestore snapshots, and the single-server lease |
| End to end | `docker compose run --rm dev go test ./tests/e2e` | Separate server process and real WebSocket clients, multiple parties, car and hotel flows, speech and event isolation, item contention, chimes, and crash recovery |
| All with race detection | `make test` | All automated suites |
| Lint | `make lint` | Static analysis and formatting rules in `.golangci.yml`, with the golangci-lint version pinned in the `Dockerfile` |

Every command runs in the dev container, the same one CI uses. Tests need the Firestore emulator, which Compose starts beside the dev container and points it at with `FIRESTORE_EMULATOR_HOST`. Prefix any other command with `docker compose run --rm dev`, or open a shell there with `make shell`. `make build` writes Linux server and client binaries to `bin/`.

The end-to-end suite points the server at `tests/worlds/observatory` and gives each scenario its own deployment in the Firestore emulator. A private subprocess pipe advances the clock. A smoke test also runs the authored hotel. Desktop rendering, chime presentation, and dialogue presentation still need desktop playtests.

See the [wire protocol](docs/protocol.md), [world authoring guide](docs/authoring-worlds.md), [decision log](docs/decisions.md), and [Droplet setup](deploy/README.md).
