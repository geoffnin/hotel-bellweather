# Authoring a world

A world is a directory of typed text-format protobuf files (`.textproto`). The schema is [proto/bellweather/world/v1/world.proto](../proto/bellweather/world/v1/world.proto), and every file starts with one line that names its message type:

```textproto
# proto-message: bellweather.world.v1.Area
```

The world editor will be the normal way to change these files. Until it exists, edit them by hand and check them with `make check WORLD=path/to/world`. The loader rejects unknown fields, a missing or wrong first line, and broken references, and reports the file and line where it can.

## Files

- `world.textproto` (`World`) names the world, the starting and entry rooms, the arrival narration and the clock. Its `hotel` field names the main area file. Use the optional `car` field for a second area file, such as the shared car in Hotel Bellweather.
- Area files (`Area`) hold `rooms`, `items` and `npcs`. Ids are lowercase, such as `reception-bell`.
- Each NPC's dialogue lives in its own file (`Dialogue`), such as `dialogue/clerk.textproto`, named by the NPC's `dialogue` field.

## Starting a party

In `world.textproto`, choose the room where players gather and the room where play begins. Both IDs can point to the same room. The observatory uses two different rooms.

```textproto
starting_room: "shuttle"
entry: "atrium"
```

The host and each joining player appear in `starting_room`. Older worlds that omit it default to `car`. The loader checks both IDs against the combined set of rooms.

Only the host can type `start`. This closes new seats, plays the arrival narration, places the party in `entry`, enables exits and starts the clock. Returning to the starting room leaves admission closed. Disconnected players keep their seats and can resume in place.

## Rooms, items and NPCs

- A room has a `name`, `description` and `exits`. Each exit has a `direction`, a target room `to`, and `sound` if voices carry through it. An optional `requires` flag hides the exit until the flag is set. Add an exit in each direction for a two-way passage.
- `additions` add text to a room's description once a flag (`when`) is set.
- An item has a `name`, starting `room` and `description`. Set `takeable` for items players can carry. `actions` give a `verb` (`VERB_OPEN` or `VERB_USE`), a private `result` and a room `observation`. To make an action happen once per game, give it a `flag` and `repeat` text. It can also send an `effect` (a `room` and `text`) on first use.
- An NPC has a `name`, `room` and `dialogue` file. Players greet it with `talk <id>` and ask with `ask <id> <question>`.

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

Every piece of prose is a `Text` with a `value` and an optional `provenance`: whether a person or an AI wrote it (`ORIGIN_HUMAN`, `ORIGIN_AI`, or `ORIGIN_HUMAN_THEN_AI` with the person's wording kept in `human_original`), who, when, and whether a person has reviewed AI text. The editor will set it. Content written before provenance tracking has no origin recorded.

## Loading

The server loads a world at startup with `-world DIR`. `make server WORLD=path/to/world` runs it on any directory, inside or outside the repository. Games live only in memory, so a world edit takes effect when the server restarts, and that restart ends any games in progress.

## Changing the format

`make proto` lints the schema and regenerates `internal/world/worldpb`, which is committed. CI fails if the generated code is stale, and fails on a breaking change to the schema. A breaking change gets a new package version (`bellweather.world.v2`) and a converter that rewrites every world.

See the [hotel world](../worlds/hotel/world.textproto) and [test world](../tests/worlds/observatory/world.textproto) for complete examples.
