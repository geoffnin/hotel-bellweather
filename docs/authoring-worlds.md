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
| `exit` | `description`, `usable` | |
| `room` | `location`, `description`, `clock`, `plot`, `usable` | `location` |
| `plot` | `room`, `location`, `description`, `clock`, `usable` | `room` |
| Items and characters | Combine `location`, `description`, `portable`, `usable`, `speech`, `clock` and `container` | Items need a description. Characters need a dialogue file. |
| `scenery` | `location`, `description`, `usable`, `clock`, `container` | `location`, `description` |

The loader classifies an entity with `speech` as a character. Actions and clocks work independently of that classification. An entity with no components loads but stays out of play. The [component rules](../internal/world/entities.go) also drive the editor.

The world editor offers templates, such as Room or Item, that start a new entity with a useful set of components. They are only starting points.

## Writing prose

All text players read follows [review-guidelines.md](review-guidelines.md): no commands in prose, no feelings put on the player, shared text that speaks to everyone, and things that show their state when looked at.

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

Every game starts in a lobby: the zone of the `spawn.start` room. Players appear in `spawn.start` and can walk between the lobby's rooms, but no exit out of the lobby zone opens until the game starts (an exit marked `before_start` is open anyway). By default only the host can type `start`. It closes admission, sets the flag `started`, starts elapsed time and plays the `intro` lines. After the last line everyone moves to `spawn.entry`, if the world names one; with no entry, or with `spawn.keep_positions: true`, everyone stays put and sees their room, now with its ways out. From then on the lobby is part of the world: players can go back unless an exit's conditions or flags say otherwise. `intro.waiting` lines are narrated at random while players wait, every `waiting_ms` (default 20000) to twice that. `spawn.max_players` caps a game's players (default 4). Disconnected players keep their place.

Set options inside `world` to change these defaults.

- `anyone_can_start: true` lets a guest start. `allow_late_join: true` lets new players join after the start, up to `max_players`. Players joining during the introduction appear at `spawn.start`. Those joining after it finishes appear at `spawn.entry` (or `spawn.start` without one), even with `keep_positions` enabled. Only players already present have positions to keep.
- `start_text` is the private confirmation. `join_text` follows the new player's name in the room announcement. Both are Text messages.
- `shout_hops` and `say_hops` limit how many visible, traversable sound links a voice follows. Shouts default to one link and ordinary speech defaults to the current room. Each player hears the message once. For both settings and a clock’s `sound_hops`, zero means the current room only. Omit a setting or leave it blank in the editor to use its default.
- `full_descriptions: true` repeats the whole description on return visits. Map discovery still records rooms visited. Set `forget_on_exit: true` inside a particular `room` to clear its visited status on departure. The room pane hides its destination name and the map can still show it as an unnamed neighbor through a visible exit. The next visit shows the full description.

## Zones, rooms, exits, items and NPCs

- A zone (`zone: {}`) groups rooms into a place, such as the hotel or the car. A room's `location` names its zone.
- A floor (`floor: { label: "G" order: 0 }`) is one map inside a zone: a storey, a cellar, a mirror world. Its `location` names its zone, and it needs a `name` and a `label`, the short text on the player's floor list (unique within the zone; lower `order` is listed higher). Once a zone has a floor, each of its rooms must name a floor as its `location` instead of the zone. A zone without floors is a single map.
- A room's `plot` (`plot: { x: 2 y: -1 }`) places it on its map's grid: `x` grows east and `y` grows south, and two rooms of one map can't share a cell. `icons` (names from the client's icon set, such as `bed`, or any symbol), `icon_color` and `fill` (`#rrggbb`) change how the room is drawn. A room without a plot is unplaced and still plays. The map is only a drawing: exits are the truth, an exit may join any two rooms whatever their plots, and nothing checks its direction against them. `go run ./cmd/world-migrate -place -world path/to/world` plots every unplaced room from its exits' compass directions (`-n` prints the result instead).
- A room (`room: {}`) has a `name` and a `description`. The description's `additions` add text once a flag (`when`) is set.
- An exit is its own entity. Its `exit` component names the room it leads `from`, the `direction` typed there, the room it leads `to`, and the `back` direction typed there to return. Leave `back` empty for a one-way exit. Set `sound` if voices carry through it. An optional `requires` flag hides the exit, from both sides, until the flag is set. One entity serves both sides, so a door has one state.
- Items and characters start in their `location` or offstage if omitted. Add `portable: {}` to allow taking and dropping. A `container: {}` can hold portable entities, including other containers. Locations cannot form a cycle. Contents are hidden from ordinary room and inventory commands. Use an action to hand them out.
- A character's `speech` names a dialogue file. Players can `talk` or `ask` by ID in the room or while carrying the character. Set `public_replies: true` to share replies with others in the room. The optional `clarification` text must include `{choices}` for the list of topics.
- Any number of rooms, items and characters can have a `clock`. Set `interval_ms` for its period, defaulting to 300000. Players in the same room hear `near`. Omit `sound_hops` to play `far` everywhere else. A positive value limits it to that many sound links. Set `sound_hops: 0` for local sound only. You can then omit `far`. A carried clock follows its owner. Offstage clocks are silent. Each clock uses elapsed game time and skips missed chimes after a stall.

## Actions and entity state

Add `usable` to an item, character, room or exit. Each action chooses one `verb` (`VERB_OPEN` or `VERB_USE`) or a new lowercase `command` word. Built-in commands and aliases are reserved. Target an entity by ID or name, or a visible exit by direction. If the current room defines the action, the verb alone targets that room. For example, `summon` and `summon platform` work alike on a platform with a `summon` action. The actor gets `result` and others in the room see the actor's name followed by `observation`.

For example, this door stays visible while locked. A player holding the key can type `unlock gate` from either side. Both directions then open for the whole party.

```textproto
entities: {
  id: "gate"
  name: { value: "iron gate" }
  exit: {
    from: "platform" direction: "north" to: "hall" back: "south"
    traverse_if: { entity: "gate" state: "open" }
  }
  usable: {
    actions: {
      command: "unlock"
      requires_item: "key"
      blocked: { value: "You need the key." }
      state: "open"
      result: { value: "The lock clicks." }
      observation: { value: "unlocks the gate." }
      repeat: { value: "It is already open." }
    }
  }
}
```

Each party starts with all states false. A successful action with `state` sets a key on its target. The visor and glove compartment can both use `open` independently. Alternatively `flag` sets a party-wide key shared with older puzzles and dialogue. Subsequent uses show `repeat`. For a switch, supply `undo` and `undo_observation` instead. This clears the key on the next use. A one-time action can send an `effect` with `room` and `text`.

Repeat `conditions` on actions, exits, room description additions or clocks. All must match. Each checks an entity's `state` or its direct location (`in`). Add `unset: true` to invert the test. A state must have a writer somewhere in the world. An action can also require a directly carried `requires_item`. Requirements are checked before repeats and undo. A switch that requires a key needs the actor to hold it both to turn the switch on and to turn it off. Failure shows the optional `blocked` text privately and changes nothing.

Exit `conditions` hide a route entirely. Use `traverse_if` to keep a closed exit visible and usable while blocking movement and sound. `before_start: true` makes an exit available during the wait. Existing `requires` and `when` flag checks apply alongside conditions.

Use ordered `changes` on success or `undo_changes` when switching off. Each change names an `entity` and one operation. All changes commit together. For example, an action could consume a ticket, bring an offstage guide into the hall and turn on a signal.

```textproto
changes: { entity: "ticket" remove: true }
changes: { entity: "guide" move_to: "hall" }
changes: { entity: "signal" set: "lit" }
```

Use `clear` to reset a state. `remove` moves an entity offstage. `move_to` accepts a room or, for portable entities, a container. `give_to_actor: true` moves a portable entity directly into the player's inventory. Changes can target distant entities. To hand out a ticket only while the guide holds it, combine `conditions: { entity: "ticket" in: "guide" }` with `changes: { entity: "ticket" give_to_actor: true }`.

## Behaviours

A `behaviour` component lets an entity act on its own, such as an elevator that answers calls. Its `handlers` react to events sent to the entity. The first handler for the event whose `conditions` hold runs its `run` step.

A step is one node. Flow nodes hold other steps:

- `sequence` runs its steps one after another.
- `parallel` runs them all at once, and ends when the slowest ends.
- `for_each` runs a step for each entity a target finds, binding it to `$each`, or to the name in `as`. The steps run all at once, or `in_turn` with an optional `gap_ms`.
- `when` runs `then` or `otherwise`, by conditions.
- `call` runs one of the behaviour's `activities`: a named step with `params`, shared by its handlers.

A behaviour's `summary` says what it does in a sentence or two, for authors: the world editor shows it in Logic and the Inspector. The engine doesn't read it.

Action nodes do one thing. `set` and `clear` change a state of the behaviour's own entity, and `move` moves it (`to`) or takes it `offstage`. `rename` gives a thing a new name, such as "a wolf", and `speak` switches an NPC's dialogue to one of its speech's `sets`, by name (an empty `set` goes back to its own `dialogue`). `say` gives text to the players in the entity's room, or in the rooms of the entities a target finds (a room, or the room a thing such as a button is in). `tell` gives text to particular players: a target that finds a player tells that player alone, and one that finds anything else tells everyone in its room, leaving out the players `except` finds. `{name}` in a tell's text becomes the name of the entity the argument `name` holds, so `{by}` names whoever pressed. `send` raises an event at the entities a target finds. `wait_ms` pauses the branch for that much game time, and `wait` for a number of milliseconds given as a value, such as `"$ms"`. A wait lasts at least 1 ms, even when its value works out to 0 or less, and at most a week.

`ask` sends an event like `send` and then waits for every entity it reached to answer. When all answer done, its `done` step runs (if any) and the branch carries on. If any refuses, its `refused` step runs instead of the rest of the branch, with `$why`, the reason given; with no `refused` step, the branch stops there. An entity with no behaviour, no handler for the event, or a run under way that drops the event counts as refusing, and so does an ask that finds nobody. So does an ask that would queue behind a run that is itself waiting, however indirectly, on the asker, since it could never be answered. The receiver answers with `done: true` or `refuse: "reason"` (a refusal ends its branch); a run that ends without answering answers done.

`let` works out a value and names it, in `as`, for the steps after it in the same sequence (not for parallel branches beside it, or for steps after an enclosing sequence or branch): `where` is the place the first entity a target finds is in, `level` is the `order` of the floor an entity is on (a dock's floor for a docked car), `difference` is how far apart two numbers are, never negative, and `product` is two numbers multiplied. Each number is a literal or a `$name`.

Every event carries `$by`, the entity that caused it: the player who pressed a button, or for a send, whoever caused the run that sent it. It is empty for the engine's own events.

An event is a name, who caused it (`$by`) and named text arguments. Events you send are yours to name, and the handlers they reach say which arguments they need. The engine raises four events of its own, with fixed arguments, and only the engine can raise them:

| Event | Arguments | Heard by |
| --- | --- | --- |
| `docked`, `undocked` | `$dock` | the room's own behaviour, at once |
| `pressed` | `$button`, `$value`, `$works` | handlers whose `from` finds the button |
| `changed` | `$state`, `$from`, `$transition`, `$machine` and the state's values | the machine's own behaviour, at once, and handlers whose `from` finds the machine |

The loader checks every handler for one of these against this table: the arguments it uses, its `from`, and every value an argument can hold where the handler moves to it or tests a location against it.

A target is `self`, an `entity` id, an `arg`, or a `query`. A query is a node of the behaviour, listed in its `queries`. It finds the entities that have all the components in `with` and whose fields match `where`, such as exits whose `exit.to` is `$dock`. It can also return the entity a field names (`select: "exit.from"`). A query keeps no state, and it is worked out each time a step asks.

Only an entity's own behaviour changes it. An action can't change an entity that has a behaviour. Instead it uses `send`, after its own result. An event can carry `args`. In a step, condition or query argument, `$name` stands for the argument of that name. The loader checks what each direct sender gives against the handlers it reaches. The engine raises `docked` and `undocked`, with `$dock`, at a room that docks or leaves a dock.

A behaviour does one run at a time. With `overlap: OVERLAP_DROP`, the default, events from elsewhere that arrive mid-run are ignored. With `OVERLAP_QUEUE` they are handled in turn after the run. Engine events about the entity's own changes are always handled at once. Any condition can test `running: "elevator"` to check whether a run is under way.

A condition in a behaviour can also compare two values: `value` and `equals`, each a literal or a `$name`, such as `value: "$from" equals: "$value"`. It holds when they are the same, or with `unset: true` when they differ. In the Flow view, its two values are inputs of the If unit, so a `let`'s output can be wired into them.

### Buttons

A `button` component makes a thing players press (`press`, `push` or `use`). The engine tells the player and the room that it was pressed, and nothing else: what happens is up to the behaviours listening. A button has a `value`, what it stands for, such as the dock a floor button calls. `works_if` lists conditions the button needs, such as a keyhole turned; they don't stop the press, but the event says whether they held.

A handler for `pressed` names what it listens to in `from`: one entity, or a query of the behaviour, which then finds every button it matches. So one handler serves a whole panel, and adding a floor is adding a button. The event carries `$button`, the button pressed, `$value`, its value, `$works`, `"true"` or `"false"` by the button's `works_if`, and `$by`, the player who pressed it. So one handler can work out everything from the event: which button, where it is, whether it works and who pressed it. The query runs at each press, against where things are at that moment, so a button carried or moved into the car during play counts as a car button. A query compares `location.in` with where the entity is now; other fields come from the world file. The loader also checks every button the query finds in the world file against the handler, so a value the handler can't move to is caught before the game runs. A `where` match with `not: true` matches when the field differs.

```textproto
entities: {
  id: "elevator"
  room: {}
  behaviour: {
    queries: {
      name: "elevator-buttons"
      with: "button"
    }
    queries: {
      name: "shaft-grilles"
      with: "exit"
      where: { field: "exit.to" equals: "$dock" }
      params: "dock"
    }
    activities: {
      name: "ride"
      params: "from"
      params: "to"
      run: {
        sequence: {
          # The grille must agree to shut, or the car stays.
          steps: { ask: { to: { query: { query: "shaft-grilles" args: { name: "dock" value: "$from" } } } event: "shut" } }
          steps: { move: { offstage: true } }
          # 4 s for each floor between the two docks.
          steps: { let: { as: "a" level: "$from" } }
          steps: { let: { as: "b" level: "$to" } }
          steps: { let: { as: "floors" difference: { a: "$a" b: "$b" } } }
          steps: { let: { as: "ms" product: { a: "$floors" b: "4000" } } }
          steps: { wait: "$ms" }
          steps: { move: { to: "$to" } }
        }
      }
    }
    # One handler for every button, inside the car or on a landing.
    handlers: {
      event: "pressed"
      from: { query: { query: "elevator-buttons" } }
      run: { sequence: {
        steps: { let: { as: "from" where: { self: true } } }
        steps: { let: { as: "at" where: { arg: "button" } } }
        steps: { when: {
          # Already there, or a button that doesn't work: nothing happens.
          conditions: { value: "$from" equals: "$value" }
          then: { tell: { text: { value: "The button clicks, but nothing changes." } to: { arg: "by" } } }
          otherwise: { when: {
            conditions: { value: "$works" equals: "false" }
            then: { tell: { text: { value: "The button clicks, but nothing changes." } to: { arg: "by" } } }
            otherwise: { sequence: {
              # A button in the car, or one on a landing.
              steps: { when: {
                conditions: { value: "$at" equals: "elevator" }
                then: { tell: { text: { value: "The grille rattles shut, and the car starts to move." } to: { self: true } } }
                otherwise: { tell: { text: { value: "Somewhere in the shaft, chains clatter." } to: { arg: "button" } } }
              } }
              steps: { call: { activity: "ride" args: { name: "from" value: "$from" } args: { name: "to" value: "$value" } } }
            } }
          } }
        } }
      } }
    }
    handlers: {
      event: "docked"
      run: { send: { to: { query: { query: "shaft-grilles" args: { name: "dock" value: "$dock" } } } event: "open" } }
    }
  }
}
entities: {
  id: "b-button"
  name: { value: "B button" }
  location: { in: "elevator" }
  # Only B needs the key.
  button: { value: "shaft-b" works_if: { entity: "panel" state: "powered" } }
}
```

### State machines

A `state_machine` component lists the `states` an entity can be in, the first one where it starts, and the `transitions` between them. It only keeps the state. It does nothing else when the state changes: it raises `changed`, and behaviours decide what the change means, such as renaming the entity, switching its dialogue or moving it.

The state changes in two ways, both by events sent to the entity from an action's `send` or a behaviour's `send` or `ask`:

- **By transition.** An event named like a transition takes the first transition of that `name` that leaves the current state (`from`, any state when empty) and whose `conditions` hold, and goes `to` its state. Transitions can share a name, so one event can lead from different states to different places. If none fits, nothing happens, and an ask is refused.
- **Directly.** The event `become`, with the argument `state`, goes to that state whatever the transitions say. Becoming the state it is already in changes nothing and raises nothing; a transition back into its own state is still a change.

The machine takes these events before any behaviour on the entity sees them, so a behaviour can send `become` or a transition's event to its own entity. A condition anywhere can test a machine's state with `entity` and `is`, such as `entity: "porter" is: "wolf"`.

`changed` carries `$state` (the new state), `$from` (the old one), `$transition` (the event's name, or `become`), `$machine` (the entity), `$by`, and the new state's `values`. A state's values are named values it stands for, such as `color: "#3050ff"`, so one handler can apply whatever the state says without naming the states. A value name another state has and the new state doesn't arrives empty. A value can name a place, such as `room: "cellar"`, for a handler to `move` to; then every state must give it, and the loader checks each one. If a handler changes the machine again before every listener has heard, listeners hear only the newer change. The entity's own behaviour handles `changed` with a handler that has no `from`, and at once, even mid-run. Any other behaviour hears it with a handler whose `from` finds the machine, as with buttons.

```textproto
entities: {
  id: "porter"
  name: { value: "a porter" }
  speech: {
    dialogue: "dialogue/porter.textproto"
    sets: { name: "wolf" dialogue: "dialogue/wolf.textproto" }
  }
  state_machine: {
    states: { id: "man" }
    states: { id: "wolf" values: { name: "howl" value: "yes" } }
    transitions: { name: "moonrise" from: "man" to: "wolf" }
    transitions: { name: "dawn" from: "wolf" to: "man" }
  }
  behaviour: {
    handlers: {
      event: "changed"
      run: { when: {
        conditions: { value: "$state" equals: "wolf" }
        then: { sequence: {
          steps: { rename: { value: "a wolf" } }
          steps: { speak: { set: "wolf" } }
        } }
        otherwise: { sequence: {
          steps: { rename: { value: "a porter" } }
          steps: { speak: {} }
        } }
      } }
    }
  }
}
entities: {
  id: "lamp"
  behaviour: {
    handlers: {
      event: "changed"
      from: { entity: "porter" }
      conditions: { value: "$howl" equals: "yes" }
      run: { say: { text: { value: "The lamp flickers." } } }
    }
  }
}
```

## Story beats

A beat is one step of the story as the author tells it, for the editor's
Story workspace and for playtests. Players never see beats and the engine
doesn't run them. The entity's name is the beat's title; the `beat`
component can't combine with any other.

```textproto
entities: {
  id: "beat-door"
  name: { value: "A door that wasn’t there" }
  beat: {
    order: 2
    story: { value: "Somebody rings the brass bell on the desk..." }
    target_minutes: 6
    late_minutes: 9
    needs: "beat-arrival"
    reached: { flag: "door-revealed" }
    turns: { kind: TURN_KIND_LATE when: { value: "If nobody has rung the bell by 9:00" } then: { value: "Mr. Alder taps it himself..." } }
  }
}
```

`order` places the beat in the story from 1; 0 puts it on the side, for
things players can do any time. `strands` are threads followed in any order
before `then`. `reached` takes one of `lobby`, `start`, a known `flag`,
`conditions` (states and places, not `running`) or `enters` (a room), or
nothing: a beat with no `reached` is a plan the editor can't see happen,
and playing from it starts just after the beats it needs. A turn's kind is plain (something goes
differently), `TURN_KIND_LATE` (help for players who are behind) or
`TURN_KIND_CARRY`, which names the later beat it changes in `to`. Set
`ending` on the beat that ends the game. The loader checks that `needs`,
`to` and `next` name other beats and that what reaches a beat exists.

A beat reached in the `lobby` opens the story as beat 0: players wait there
for the party, and nothing hurries them, so it has no times, needs or
`pressure`, and it comes first. Every other beat can say what pushes players
on in `pressure`, and list its `outcomes`, best first: each has a `name`,
`when` (how players get it), `then` (what it means) and the `next` beat it
leads to. Beats that share an order are variants of one beat, numbered 5A,
5B: an outcome that leads to the next order picks a variant ("in time"
leads to 5A, "too late" to 5B). An outcome that leads anywhere else jumps,
for example straight to an ending.

## Ending a game

Set an action's `flag` to `game-won` or `game-lost` to finish the whole
party's game when the action succeeds. Use the usual conditions, required
item and blocked text to control when it succeeds. Warn players before an
irreversible choice. Worlds without these flags stay open-ended. Only an
action can end a game: a dialogue question that `sets` either flag fails to
load.

Write the action's `observation` as the rest of a sentence following the
actor's name. Everyone sees that sentence in the final report, even players
in other rooms. The actor also sees the usual `result` in their transcript.
See the pardon and warrant in `worlds/kings-road/world.textproto`.

The desktop client shows the outcome, story title, elapsed play time, party
size, rooms on your map and items you carry. Press Tab to review the
transcript or return to the report. Reconnecting restores the report while
the server retains the game.

Once the game is over, nothing in the world changes. Players can still
`look`, check their `inventory` and `map`, and `say` or `shout` to talk it
over. `leave` takes a player back to the lobby to start or join another game.

## Dialogue

A dialogue file holds one NPC's dialogue in one of two forms: topic lines (a trial, used by the hotel's clerk) or questions with phrasings (used by Kings Road's steward).

### Topic lines (trial)

Players put a topic to the NPC: `ask clerk about the key`, `charm clerk about the key`, `press clerk about the key`, `show key to clerk`, or just `talk clerk` for a greeting. A topic is any entity: a thing, a room, a person, or an entity with only a name that stands for an idea, such as the hotel's `manager`. Free text works too: "ask clerk where did you leave the key?" finds the key in the sentence. "Who are you" is about the NPC.

Each `lines` entry is one thing the NPC can say:

- `on`: unset for a reply about `topic`; `LINE_ON_GREETING` for `talk`; `LINE_ON_ANYTHING` when no line about the topic holds, or the player names nothing the NPC can take up. Every file needs a greeting and an anything line with no conditions.
- `when`: conditions that must all hold: `rapport_at_least`, `rapport_at_most`, `flags`, `not_flags`, and `tones` (`TONE_ASK`, `TONE_CHARM`, `TONE_PRESS`, `TONE_SHOW`). Of the lines that hold, the one with the most conditions wins; a tie goes to the line the party has heard least, then to the first.
- `rapport`: how the party's rapport with this NPC changes the first time the party hears the line. Rapport starts at 0.
- `sets`: a flag the line sets.
- `again`: said instead of `text` once the party has heard the line, so repeats aren't word for word.
- `overheard`: what others in the room hear, such as "Mr. Alder leans close and murmurs something to {asker}." Without it, others hear the line itself only if the NPC's `public_replies` is set.

In `text`, `again` and `overheard`, `{id}` names an entity: players read its name, highlighted, and the party learns it as a topic ("New topic: manager."). Naming topics in lines is how players find out what to ask; the editor's Dialogue tab shows which topics nothing mentions. A player can still guess a topic the NPC has lines about.

### Questions and phrasings

A question-style file has a `greeting`, a `fallback` for questions it doesn't understand (name a question or two worth asking), and `questions`. Each question has an `id`, the `phrasings` players might type, and a `reply`. A question can have one `variant` whose reply replaces the default once its `when_flag` is set.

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
