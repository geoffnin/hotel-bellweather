# Authoring a world

A world is a directory of typed text-format protobuf files (`.textproto`). The schema is [proto/bellweather/world/v2/world.proto](../proto/bellweather/world/v2/world.proto), and every file starts with one line that names its message type:

```textproto
# proto-message: bellweather.world.v2.Collection
```

The normal way to change these files is the [world editor](world-editor.md): `make editor WORLD=path/to/world`. You can also edit them by hand and check them with `make check WORLD=path/to/world`. The loader rejects unknown fields, a missing or wrong first line, and broken references, and reports the file and line where it can.

## One table of entities

Everything in a world is an entity: the world itself, its zones, rooms, exits, items and characters. An entity has an `id`, unique across the whole world, a `name`, and components. A component is a field that is either set or not. An entity has no type of its own; what it does follows from its components.

The engine still treats a few components very differently, so the loader checks that an entity's components combine in ways it supports. The rules belong to components, not to kinds of entity:

| Component | Can share an entity with | Needs |
| --- | --- | --- |
| `world` (exactly one per world) | `intro`, `spawn` | |
| `intro`, `spawn` | `world` and each other | `world` |
| `zone` | nothing else yet | |
| `floor` | `location` (its zone) | `location` |
| `exit` | nothing else yet | |
| `room` | `location` (its zone or floor), `description`, `clock`, `plot` | `location` |
| `plot` | `room`, `location`, `description`, `clock` | `room` |
| `location`, `description`, `portable`, `usable` | each other (`location` and `description` also with `speech`) | |
| `clock` | `room`, `plot`, `location`, `description`, `usable` (a clock stays in one room, so not `portable`) | `location` |
| `speech` | `location`, `description` | |
| `prototype` | anything | |

The engine reads an entity with `world`, `zone`, `room` or `exit` as that, one with `speech` as a character, and any other as an item. An entity with no components is allowed: it loads and the engine ignores it until it has some. The rule list is `rules` in [internal/world/entities.go](../internal/world/entities.go); the loader rejects a combination outside it rather than ignoring part of it.

The world editor offers templates, such as Room or Item, that start a new entity with a useful set of components. They are only starting points: an entity doesn't remember its template.

## Prototypes

A prototype is a pattern for a family of similar entities, like a Godot scene you instance or inherit. Mark it with `prototype: {}` and give other entities `based_on` naming it:

```textproto
entities: {
  id: "guest-room"
  name: { value: "Guest room" }
  prototype: {}
  room: {}
  description: { text: { value: "A tidy room with a narrow bed." } }
}
entities: {
  id: "room-201"
  name: { value: "Room 201" }
  based_on: "guest-room"
  location: { in: "second-floor" }
}
entities: {
  id: "penthouse"
  based_on: "guest-room"
  location: { in: "top-floor" }
  description: { text: { value: "Glass on three sides, and the city below." } }
}
```

When the world loads, an entity based on a prototype starts as a copy of it, then:

- each component the entity sets replaces the inherited one whole (there is no merging inside a component),
- its `name`, if set, replaces the inherited name,
- `without: "usable"` drops an inherited component,
- its `id`, `location` and `plot` are always its own. An entity inherits from its prototype, never from the place it is in.

A prototype can be based on another prototype. A prototype is never spawned, can't have a `location` or `plot`, and nothing but `based_on` may name it: not an exit, a location or a spawn room. Its components must combine as usual, but what they need (such as a room's `location`) can come from the entities based on it. The loader checks each entity after merging, so a mistake shows up on the entity that has it. Changing a prototype changes every entity based on it, except where an entity set that component itself.

Starting a new entity from an editor template copies components once. Use a prototype only when you want the copies to keep following the pattern.

## Files

- Every entity lives in `world.textproto`, a `Collection` of `entities`. There are no other entity files and no `include`.
- A v2 world from before this rule, whose `world.textproto` still has `include` lines, now fails to load with a message saying so. To upgrade it, append each included file's `entities: { ... }` blocks to `world.textproto` (order doesn't matter, and ids are already unique across files), delete the `include` lines and the included files, then run `make check WORLD=<dir>`. A v1 world needs no extra step: `world-migrate` writes one file.
- Each character's dialogue lives in its own file (`Dialogue`), such as `dialogue/clerk.textproto`, named by its `speech` component.

## The world entity

The world's settings are components on the world entity:

```textproto
entities: {
  id: "world"
  name: { value: "Hotel Bellweather" }
  world: {}
  intro: { lines: { value: "Rain thickens against the windshield." } }
  spawn: {
    start: "car"
    entry: "foyer"
  }
}
```

The host and each joining player appear in `spawn.start`. Both rooms can be the same. Only the host can type `start`. This closes new seats, plays the `intro` lines, places the party in `spawn.entry`, enables exits and starts the clock. Returning to the starting room leaves admission closed. Disconnected players keep their seats and can resume in place.

## Zones, rooms, exits, items and NPCs

- A zone (`zone: {}`) groups rooms into a place, such as the hotel or the car. A room's `location` names its zone.
- A floor (`floor: { label: "G" order: 0 }`) is one map inside a zone: a storey, a cellar, a mirror world. Its `location` names its zone, and it needs a `name` and a `label`, the short text on the player's floor list (unique within the zone; lower `order` is listed higher). Once a zone has a floor, each of its rooms must name a floor as its `location` instead of the zone. A zone without floors is a single map.
- A room's `plot` (`plot: { x: 2 y: -1 }`) places it on its map's grid: `x` grows east and `y` grows south, and two rooms of one map can't share a cell. `icons` (names from the client's icon set, such as `bed`, or any symbol), `icon_color` and `fill` (`#rrggbb`) change how the room is drawn. A room without a plot is unplaced and still plays. The map is only a drawing: exits are the truth, an exit may join any two rooms whatever their plots, and nothing checks its direction against them. `go run ./cmd/world-migrate -place -world path/to/world` plots every unplaced room from its exits' compass directions (`-n` prints the result instead).
- A room (`room: {}`) has a `name` and a `description`. The description's `additions` add text once a flag (`when`) is set.
- An exit is its own entity. Its `exit` component names the room it leads `from`, the `direction` typed there, the room it leads `to`, and the `back` direction typed there to return. Leave `back` empty for a one-way exit. Set `sound` if voices carry through it. An optional `requires` flag hides the exit, from both sides, until the flag is set. One entity serves both sides, so a door has one state.
- An item has a `name`, a `location` naming its starting room, and a `description`. In play its location changes: a carried item is in the player carrying it. An item or NPC with no `location` starts offstage, defined but nowhere, until something places it. Add `portable: {}` for items players can carry. `usable` gives `actions`: a `verb` (`VERB_OPEN` or `VERB_USE`), a private `result` and a room `observation`. To make an action happen once per game, give it a `flag` and `repeat` text. It can also send an `effect` (a `room` and `text`) on first use.
- An NPC has a `name`, a `location` and a `speech` component naming its dialogue file. Players greet it with `talk <id>` and ask with `ask <id> <question>`. An optional `description` is what players see with `examine <id or name>`.
- One entity has a `clock` with `near` and `far` chime text. Players in its room hear `near`, everyone else `far`. On a room the clock's room is the room itself; on an item it is the item's room.

## Dialogue

A dialogue file has a `greeting`, a `fallback` for questions it doesn't understand (name a question or two worth asking), and `questions`. Each question has an `id`, the `phrasings` players might type, and a `reply`. A question can have one `variant` whose reply replaces the default once its `when_flag` is set.

Phrasings are lowercase patterns: `(where is|have you seen)` for alternatives, `[please]` for optional words (up to 16 per phrasing) and `*` for a wildcard. The best-matching phrasing wins, and the same phrasing can't appear twice in one file. When a phrase could mean two questions, add a `clarifications` entry with its phrasings and the question ids to choose between, and the NPC asks the player which they meant. Common contractions such as “where’s” are matched as “where is”.

### Matching by meaning

Phrasings only catch the wordings someone thought of. A question can also list `examples`: whole sentences a player might say, such as “is there a key somewhere?”. When no phrasing matches, the server compares the player's line with every example by meaning (a small static embedding model, [potion-base-8M](https://huggingface.co/minishlab/potion-base-8M), run in the server with no AI service). Then:

- If the closest example is close enough (the dialogue's `threshold`, 0.45 by default) and clearly closer than any other question's (by `clarify_margin`, 0.03), the NPC answers that question.
- If two questions are about as close, the NPC asks which one the player meant, naming each question's `label` (“the key or the bell”). Give every question a short label.
- Otherwise the NPC gives its fallback: it says it didn't understand rather than guess.

`near_misses` on a question are sentences that look like it but must not get its answer (“what does the key open?” is not “where is the key?”). The dialogue's `off_topic` lines are things players say that this NPC should not answer at all. Both win against examples when they are the closest match, so add one whenever the NPC answers something it shouldn't.

A wrong answer given confidently is the worst outcome, worse than “I didn't understand”, so prefer near misses and off-topic lines over lowering the threshold.

Fetch the model with `make model` (it goes in `models/`, which is not committed). The server finds it there or in the image; without it NPCs match phrasings only. `-model none` turns it off.

### Test sentences

Each NPC can have a tests file, `tests/<npc>.textproto` (`DialogueTests`), listing `cases`: what a player `says`, the `question` id it should reach (empty for a line the NPC should not understand), or `clarify_between` for a line that should be clarified, and a `set`:

- `CASE_SET_REGRESSION` cases must all pass. CI fails if one doesn't. Add a sentence here once it has been fixed, so it stays fixed.
- `CASE_SET_HELDOUT` cases are scored but don't fail CI. Keep sentences here that were not used to write the examples: they estimate how well the NPC does on wordings nobody planned for.

`make dialogue-eval WORLD=path/to/world` prints the score per set: right, wrong (answered the wrong question), clarified, and missed, then every miss with the matcher's top guesses.

### Improving dialogue from play

Run the server with `-telemetry-dir DIR` and every line said to an NPC is logged (length-delimited `bellweather.telemetry.v1.Event` records, a new file every 50 MB). `make dialogue-triage EVENTS=DIR` groups the lines NPCs did not understand or had to clarify, most frequent first, with the nearest question and a suggested fix, and lists the weakest answers given by meaning, so wrong answers can be caught. Fix by adding examples, near misses, off-topic lines or a new question, then add the sentence to the tests file.

## Who wrote it

Every piece of prose is a `Text` with a `value` and an optional `provenance`: whether a person or an AI wrote it (`ORIGIN_HUMAN`, `ORIGIN_AI`, or `ORIGIN_HUMAN_THEN_AI` with the person's wording kept in `human_original`), who, when, and whether a person has reviewed AI text. The editor sets it when you change a piece of text. Content written before provenance tracking has no origin recorded.

## Loading

The server loads a world at startup with `-world DIR`. `make server WORLD=path/to/world` runs it on any directory, inside or outside the repository. Games live only in memory, so a world edit takes effect when the server restarts, and that restart ends any games in progress.

## Changing the format

`make proto` lints the schema and regenerates `internal/world/worldpbv2`, which is committed. CI fails if the generated code is stale, and fails on a breaking change to the schema. A breaking change gets a new package version and a converter that rewrites every world.

Version 1 (`bellweather.world.v1`: a `World` manifest plus `Area` files of rooms, items and NPCs) is kept only for the converter. `go run ./cmd/world-migrate -world path/to/world` rewrites a v1 world as v2 in place (`-n` prints the result instead). Each area file becomes a zone named after the file. Two exits that lead back to each other with the same `sound` become one exit entity. When only one side had a `requires` flag, the converter prints a note, because the flag then applies from both sides.

See the [hotel world](../worlds/hotel/world.textproto) and [test world](../tests/worlds/observatory/world.textproto) for complete examples.
