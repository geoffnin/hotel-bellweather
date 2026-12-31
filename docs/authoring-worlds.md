# Authoring a world

A world is a directory with one `world.textproto` and, optionally, a `components/` directory of the world's own component packages. The engine is an entity component system ([internal/core](../internal/core)): every room, exit, thing and person is an entity, what it is and does comes from its components, and all behaviour is TypeScript in component packages.

```text
worlds/hotel/
  world.textproto          # every entity, with its components and their data
  components/
    bell/
      schema.proto         # the package's components and signals
      systems.textproto    # the verbs they answer (optional)
      systems.ts           # the systems (optional)
      card.tsx             # the world editor's cards for its components (optional)
```

[worlds/playground](../worlds/playground) shows off each part of the engine in a few rooms, and its README says where to look. [worlds/hotel](../worlds/hotel) and [worlds/kings-road](../worlds/kings-road) are the shipping worlds.

Check a world with `make check WORLD=path/to/world` (or `go run ./cmd/server -world path/to/world -check`). It compiles the world's schemas and scripts, loads every entity and checks every entity reference, and reports the file and line where it can. Types in the scripts are checked separately (see [A world's own packages](#a-worlds-own-packages)).

## Writing prose

Text players read follows [review-guidelines.md](review-guidelines.md): no commands in prose, nothing said for the player, present tense, and room text that holds on every visit.

## Entities

`world.textproto` is a `bellweather.core.v1.World` ([world.proto](../proto/bellweather/core/v1/world.proto)). Its first two lines name the schema, so editors and the loader know what it is:

```textproto
# proto-file: ../../proto/bellweather/core/v1/world.proto
# proto-message: bellweather.core.v1.World
```

Each `entity` has an `id`, unique in the world, and its components, each written as its full message name in brackets:

```textproto
entity {
  id: "foyer"
  component { [std.names.Names] { name: "the Foyer" } }
  component { [std.description.Description] { text: "Marble floors and a long reception desk." } }
  component { [std.room.Room] { entry: "The clock ticks beside the reception desk." } }
  component { [std.location.Location] { accepts: [PEOPLE, THINGS] } }
  component { [std.placed.Placed] { in: "ground" } }
}
```

A field that names an entity takes its id, and the loader checks that the entity exists and has what the field needs (an Exit's `to` needs a Location). A string field can also be a reference path that the loader follows, such as an exit alias `$self.exit.to.names.name`, which answers to the name of the room it leads to.

A component whose schema is marked `many` can be on an entity more than once, such as a door with one `StateMachine` for open and closed and another for locked and unlocked: write `component` twice. The engine doesn't name them; a component that needs telling apart has a field for it, such as StateMachine's `name`. Scripts read the only one with `self.getComponent(StateMachine)` (or `self.stateMachine`), or all of them with `self.getComponents(StateMachine)`, and a path reads the first. Std marks `StateMachine` and `Timer` `many`; any other type is one per entity.

What an entity is follows from its components. The engine knows only two kinds: people have an Inventory, and rooms are Locations that accept people. Everything else is data the systems read.

## The standard packages

The packages in [components/std](../components/std) are built into the server, and every world has them. Each `schema.proto` says what its fields mean.

| Package | Components | Verbs |
| --- | --- | --- |
| `names` | `Names`: the name, aliases, and a `revealed` name once players learn it | |
| `description` | `Description`: what look shows, with `additions` that show while a test holds | look, examine |
| `location`, `placed` | `Location` makes a place (a zone, floor, room or chest), `Placed` says where something is; no Placed means offstage | |
| `room` | `Room`: what a player reads walking in, `first_entry` the first time and `entry` after | |
| `exit` | `Exit`: a one-way way out of its room, named by its direction; `Door` is the state two exits share | go, north, south, east, west, up, down, out |
| `tags` | `Hidden`, `Locked`, `Open`, `On`, `Lit`: no fields; attaching or detaching one changes behaviour | |
| `portable`, `inventory` | `Portable` things can be taken and dropped; `Inventory` is what a person carries | take, drop, inventory |
| `fixtures` | `Openable` opens once and can reveal Hidden things; `Switch` turns on and off. Press is a synonym of use for every package: whatever answers use answers press | open, use, press |
| `talk` | `Speaker`: a person's lines by topic, with greetings and a line for anything else | talk, show; say to a person (also ask, tell, discuss) |
| `player` | `Player` marks a player | say, shout |
| `follow` | `Following`: on a player who walks wherever another player goes through an exit; going anywhere yourself stops it | follow, unfollow (also lose) |
| `world` | `World`: entry, player counts, phase and ending; `Opening`: the lobby and the start | |
| `timer` | `Timer` raises a signal at its entity every interval | |
| `sound` | `Sound`: a sound from the client's library that plays when a signal is raised at its entity, once or looping until another signal; `Ambient`: a loop for everyone in its entity's room while its tests hold | |
| `state` | `StateMachine`: named states, each with data such as a `Description`, the current one, and transitions by trigger; changed only by raising `Transition`, which raises `StateChanged` | |
| `group` | `Groups`: the groups an entity is in, by name | |
| `mappable`, `floor`, `listed` | how rooms, exits and things are drawn on the map and listed in the room pane | |
| `panes` | the panes on each player's entity, sounds included; the server copies them to the client | |
| `story` | `Beat`: the author's plan of the story, which no system reads | |

## The world entity

One entity has `std.world.World`. Its `entry` is where a new player starts. A world with `phase: LOBBY` and an `Opening` waits there until the host types `start`: while the party waits, a `Timer` at the world with `signal: "waiting"` shows the Opening's `waiting` lines; on start, the Opening's `lines` play `pace_ms` apart, its `reveals` lose `Hidden`, and the party moves to `to` (or stays put without one). Nobody new joins once the game has started unless `late_join` is set.

A game ends when a system sets the World's `phase` to `FINISHED`, with `won` and an `ending` line for the final report: "Ann seals the pardon." After that the party can still look around and talk, but nothing changes. The King's Road's `seal` package is a small example.

## Rooms, exits and things

A room is a Location that accepts people, placed in a floor or zone. An exit is an entity placed in the room it leaves, named by its direction, with an `Exit` whose `to` is where it leads; a passage both ways is two exits. A `Hidden` exit can't be used or seen until something detaches it. Two exits that share a `Door` lock and unlock together.

Things are placed in rooms, in containers, or on people. Only `Portable` things can be taken. `Listed` puts a thing in its room's list; other things in a room are still in reach, to look at or use, but players find them through the room's text.

A room with `std.dark.Dark` is too dark to see in unless something `Lit` is in it, set down there or carried by anyone in the room, so one lamp lights the room for everyone. Looking and arriving show only the Dark's `text`, the room panel lists nothing, nothing in the room can be taken (what a player already carries stays in hand), and the room goes on a player's map only once they see it lit.

Sounds are sparse: a room's floor underfoot, rain on its roof or windows. A `std.sound.Sound` plays one when the signal named by `on` is raised at its entity, such as `entered` at a room. `about` names the signal's argument the sound is about (`thing` on `entered`, `by` for whoever caused it), and `needs` the components that entity must have, so a dropped key makes no footsteps. Everyone in that room hears it (`to: ROOM`, and `within` rooms further, 6 dB quieter each), or only that player (`to: ABOUT`). A `loop` plays until the signal named by `until`, such as `left`. `play` names a file in [client/sounds](../client/sounds), whose `sources.textproto` records where each sound came from and its licence; a new sound needs a record there, and a test checks every world's sounds exist. A sound that belongs to a place rather than a moment is a `std.sound.Ambient`: it loops for everyone in its entity's room while its `when` tests hold (the same tests as a Description's additions), so a player who walks in hears it, one who walks out stops, and everyone there hears it start or stop when the tests change. A system can play a sound itself with `play(player, "rain-roof", { loop: true })`.

```textproto
# Footsteps on the landing's runner whenever a player walks in.
component { [std.sound.Sound] { on: "entered" play: "steps-carpet" about: "thing" needs: ["Player"] } }
# Rain on the lounge windows, and a radio that plays while it is On.
component { [std.sound.Ambient] { play: "rain-glass" volume_db: -3 } }
component { [std.sound.Ambient] { play: "radio" volume_db: -4 when { has: ["On"] } } }
```

A door, a switch or anything else with states has a `std.state.StateMachine`: its `states`, each with `data` (components that go with the state, such as the `Description` to read while in it), its `current` state, and its `transitions`, each a `trigger` such as `open` with the states it leaves `from` and the one it goes `to`. A script changes the state only by raising `Transition` with the trigger, never by setting `current`: std's `transition` system changes it and raises `StateChanged`. A world refuses a transition with a system ahead of `transition` in its `chains.textproto` that doesn't call `next`, and times one (a door that swings shut) with a system on `StateChanged` that waits and raises another. [internal/core/testdata/vault](../internal/core/testdata/vault) is a door with both.

A set of entities that a panel, a map or an alarm acts on together is a group. Each member names it in `std.group.Groups { in: ["east-wing"] }`; a group is only that name, with no entity of its own. A script finds the members with `query(Groups).filter(e => e.groups.in.includes("east-wing"))`, in file order. A component that acts on a group names it in a string field marked `[(bellweather.core.v1.group) = {}]`, and the world doesn't load if no entity is in the group it names. Group names are written out in full, never as reference paths. State about a group goes on whatever controls it, such as a breaker. [internal/core/testdata/lights](../internal/core/testdata/lights) has rooms on a circuit: each light is worked out from its own switch and its circuit's breaker, never toggled, so a light switched off before a power cut stays off when the power comes back, and only rooms whose light really changes hear about it.

## Dialogue

A person with `std.talk.Speaker` answers by topic. Players speak with `say`: said to a person here (`say to clerk ...`, `say clerk ...`, `say ... to clerk`, or the same with `ask`, `tell` or `discuss`, which mean say), the room hears it and the person answers; said to no one, the room only hears it. A topic is an entity, usually with only `Names`: the parser finds it in what the player says, so "ask clerk where did you leave the brass key?" reaches the clerk's lines about `key`. `show key to clerk` (or `show clerk key`) asks about the thing shown, in the `SHOW` tone. Of the lines whose conditions hold (the speaker's state, the tone, tests on the world), the most specific is said.

A speaker changes how they talk through a `std.state.StateMachine` with no name: `when { state: "warm" }` holds a line to one state, and `then: "trust"` on a line raises that trigger at the machine once the line is said. So showing the clerk the brass key (a `SHOW` line with `then`) can move him from wary to warm, and his later answers follow. There is no rapport score: nothing said can shut a person off for good.

A line can teach the party what someone is called: `names: ["manager"]` adds the manager's `Names.revealed` ("Mr. Voss") to his aliases once the line is said, and makes him a topic, so players can say "ask voss about the glove" or "ask maid about voss". He still shows as "the manager" until a line of his own with `introduces` gives the name. The player who heard it sees "New name: Mr. Voss (the manager)." `{key}` in a line names a topic: players see it styled, and the party can ask about it from then on. Each Speaker needs a `GREETING` line and an `ANYTHING` line with no conditions.

## A world's own packages

A world's behaviour that the standard packages don't cover goes in a package in its `components/` directory: a `schema.proto` with the components and signals, a `systems.textproto` with the verbs and the signals they raise, and a `systems.ts` with the systems. [components/README.md](../components/README.md) describes the format and the TypeScript API; [bellweather.d.ts](../components/bellweather.d.ts) is the API itself. A world's systems run before the standard ones, so a world can answer a verb first and `stop` the rest. A system that takes `next` can stand in front of others and choose whether the rest run; they get the signal as it was raised, so anything it wants them to know goes on a component. The order of such systems is in one file, the world's `chains.textproto`: see "Chains" in that README. A `card.tsx` draws the package's components in the world editor; see [World editor](world-editor.md). To bring in another world's package, `make add-package WORLD=... PACKAGE=...` copies it and writes its systems into that file.

`go test ./internal/core -run TestScriptsTypeCheck` type-checks every world's scripts with `tsc`. Write a walkthrough test for a world in `internal/core` (see `hotel_test.go` and `kings_road_test.go`), so a change to the engine that breaks a world shows up.

## Changing the format

`make proto` lints the schemas in `proto/` and regenerates their Go code, which is committed. CI fails if the generated code is stale or a schema change breaks old files. A component package's `schema.proto` is compiled when its world loads, so it needs no generated code.
