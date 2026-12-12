# Authoring a world

A world is a directory of typed text-format protobuf files (`.textproto`). The schema is [proto/bellweather/world/v1/world.proto](../proto/bellweather/world/v1/world.proto), and every file starts with one line that names its message type:

```textproto
# proto-message: bellweather.world.v1.Area
```

The world editor will be the normal way to change these files. Until it exists, edit them by hand and check them with `make check WORLD=path/to/world`. The loader rejects unknown fields, a missing or wrong first line, and broken references, and reports the file and line where it can.

## Files

- `world.textproto` (`World`) names the world, the `entry` room, the `arrival` narration, the `clock` (room plus near and far chime text), and the two area files: `car`, which defines only the room with id `car`, and `hotel`, which defines every other room.
- Area files (`Area`) hold `rooms`, `items` and `npcs`. Ids are lowercase, such as `reception-bell`.
- Each NPC's dialogue lives in its own file (`Dialogue`), such as `dialogue/clerk.textproto`, named by the NPC's `dialogue` field.

## Rooms, items and NPCs

- A room has a `name`, `description` and `exits`. Each exit has a `direction`, a target room `to`, and `sound` if voices carry through it. An optional `requires` flag hides the exit until the flag is set. Add an exit in each direction for a two-way passage.
- `additions` add text to a room's description once a flag (`when`) is set.
- An item has a `name`, starting `room` and `description`. Set `takeable` for items players can carry. `actions` give a `verb` (`VERB_OPEN` or `VERB_USE`), a private `result` and a room `observation`. To make an action happen once per game, give it a `flag` and `repeat` text. It can also send an `effect` (a `room` and `text`) on first use.
- An NPC has a `name`, `room` and `dialogue` file. Players greet it with `talk <id>` and ask with `ask <id> <question>`.

## Dialogue

A dialogue file has a `greeting`, a `fallback` for questions it doesn't understand (name a question or two worth asking), and `questions`. Each question has an `id`, the `phrasings` players might type, and a `reply`. A question can have one `variant` whose reply replaces the default once its `when_flag` is set.

Phrasings are lowercase patterns: `(where is|have you seen)` for alternatives, `[please]` for optional words (up to 16 per phrasing) and `*` for a wildcard. The best-matching phrasing wins, and the same phrasing can't appear twice in one file. When a phrase could mean two questions, add a `clarifications` entry with its phrasings and the question ids to choose between, and the NPC asks the player which they meant. Common contractions such as “where’s” are matched as “where is”.

## Who wrote it

Every piece of prose is a `Text` with a `value` and an optional `provenance`: whether a person or an AI wrote it (`ORIGIN_HUMAN`, `ORIGIN_AI`, or `ORIGIN_HUMAN_THEN_AI` with the person's wording kept in `human_original`), who, when, and whether a person has reviewed AI text. The editor will set it. Content written before provenance tracking has no origin recorded.

## Loading

The server loads a world at startup with `-world DIR`. `make server WORLD=path/to/world` runs it on any directory, inside or outside the repository. Games live only in memory, so a world edit takes effect when the server restarts, and that restart ends any games in progress.

## Changing the format

`make proto` lints the schema and regenerates `internal/world/worldpb`, which is committed. CI fails if the generated code is stale, and fails on a breaking change to the schema. A breaking change gets a new package version (`bellweather.world.v2`) and a converter that rewrites every world.

See the [hotel world](../worlds/hotel/world.textproto) and [test world](../tests/worlds/observatory/world.textproto) for complete examples.
