# Component packages

The engine core (`internal/core`) defines every component the same way:
as a package, a directory with

- `schema.proto`: the component messages, marked with
  `option (bellweather.core.v1.component) = {};`, and one message per signal
  the package declares, marked with `option (bellweather.core.v1.signal) = {};`.
  A string field that names an entity carries
  `[(bellweather.core.v1.entity) = { needs: ["Location"] }]`, and one that
  names a shared table carries `[(bellweather.core.v1.table) = { of: "..." }]`
  (see Tables below). The server
  compiles this file when a world loads.
- `systems.textproto` (optional): the verbs the package's components
  answer, in the format of
  [`proto/bellweather/core/v1/package.proto`](../proto/bellweather/core/v1/package.proto).
  A world's thing that should be pressed, pulled or turned on also answers
  `use`: declare `use` for it, and the standard synonym makes `press` work
  too.
- `systems.ts` (optional): the package's systems, in TypeScript.

Behaviour is TypeScript; schemas and entity data are protobuf. A
`systems.textproto` that still holds `system { ... }` steps doesn't load.

## Systems in TypeScript

A `systems.ts` registers systems with `system(name, options, fn)` from the
`bellweather` module, declared in [`bellweather.d.ts`](bellweather.d.ts).
Its components and signals come from `bellweather/components`, which is
generated from the world's `schema.proto` files:

```typescript
import { system, tell } from "bellweather"
import { Bell, Ring } from "bellweather/components"

system("ring", { on: Ring, at: Bell }, (self, { by }) => {
  self.bell.rings++
  tell(by, "You strike the bell. Ding.")
})
```

`at: Bell` runs it for the signal's own entity if it has a Bell; `for:`
runs it for every entity with the components. Either way `self` is typed as
having them. Reading a field follows references; writing one is the `set`
operation, and `attach`, `detach` and `moveTo` are the others, so every
change still raises its signal.

When the world loads, the server strips the types with esbuild and runs the
scripts with [goja](https://github.com/dop251/goja), a JavaScript engine in
Go. A script that throws, or runs longer than 250 ms, ends that run, and
the server logs the error with its line and column in the `.ts` file.
Scripts keep no state of their own (everything lives in components), and
have no `Date` or `Math.random`.

### Random numbers

`bellweather/rng` draws from the game's own generator, so a game plays the
same from its seed and its commands, and a command that is rolled back
takes its rolls back too. `World.seed` fixes the seed, as tests want; 0
draws a new one for each game.

```typescript
import { chance, dice, rollTable } from "bellweather/rng"

if (dice("1d20+2") >= 12 && chance(0.5)) {
  const drop = rollTable(self.drops.from!, "weight")
}
```

`random()` is a number in [0, 1); `int(min, max)` includes both ends;
`roll(sides)`; `dice("2d6+1")`; `chance(p)`; `pick(items)`;
`shuffle(items)` and `sample(items, n)`. `rollTable(table, weight)`
picks a row of a table as likely as its weight: a number field of the row
by name (`"weight"` by default, and tsc checks that it is a number field)
or a function of the row. The module is
[`rng.js`](rng.js); its types are in `bellweather.d.ts`.

A system can be `async` and wait on the game's clock:

```typescript
system("wind", { on: Wind, at: MusicBox }, async (self, { by }) => {
  if (self.musicBox.playing) {
    tell(by, `${self} is still playing.`)
    return
  }
  self.musicBox.playing = true
  await wait(1500)
  tell.here(self, "The music box picks out the opening bars of a waltz.")
  self.musicBox.playing = false
})
```

`wait` puts a timer on the game's clock and returns. The command that
started the system finishes, and the game goes on taking commands; when
the timer falls due, the function carries on from the `await`, if `self`
still has the system's components. A paused game's clock stands still, and
so do its waits. An async system can't return `stop`, and anything that
must not overlap, such as a lift already on its way, is a field on a
component (`playing` above), not a lock in the script.

### Chains: one system in front of another

The systems that run for one entity on a signal form a chain. A system
that takes only `(self, e)` passes the signal on when it returns, unless
it returns `stop`. One that also takes `next` passes it on only by calling
`next()`, so it can do something before the rest of the chain, after it,
or both, or end the chain by not calling it. `next()` takes no event:
each system gets the signal as it was raised, in its own copy of `e`, so
anything a system wants the rest to know goes on a component, where they
can read it. `next` has to be a plain third parameter (not one with a default
value or `...rest`), because the engine counts the function's parameters
to tell. Conditions go in the function: when it doesn't apply, it calls
`next()` and returns.

```typescript
// std/dark: ends the look in the dark.
system("dark room", { on: Look, at: Dark }, (self, e, next) => {
  if (!dark(self, e.by)) return next()
  tell(e.by, darkText(self))
})

// A world's fog: yields, then adds a line.
system("fog", { on: Look, at: Fog }, (_self, e, next) => {
  next()
  tell(e.by, "Cold fog clings to your skin.")
})

// A world's fire: yields, then adds a line after whatever the rest showed,
// reading the room's Fog component to know whether it's foggy.
system("fire", { on: Look, at: Burning }, (self, e, next) => {
  next()
  tell(e.by, self.has(Fog) ? "Smoke thickens the fog and stings your eyes." : "Smoke stings your eyes.")
})
```

The order is in one place, `chains.textproto`, in the format of
[`chains.proto`](../proto/bellweather/core/v1/chains.proto), not in the
scripts:

```textproto
# Fog first, so its line comes last; fire before the dark room, so the
# dark doesn't hide the smoke.
chains {
  on: "look"
  systems: ["fog", "fire", "dark room", "look"]
}
```

[`std/chains.textproto`](std/chains.textproto) orders the standard
systems. A world's own, beside its `world.textproto`, replaces the
standard chain for each signal it lists, so a world that adds a system to
a standard chain lists the whole chain and sees all of it. The systems in
a chain run as one block, in its order, where the first of them would
have run by default (world packages first, then the standard ones, each
in file order); the systems it leaves out keep their default places.

Every system that takes `next` must be in its signal's chain, or the
world doesn't load: where it wraps the others is the author's choice, not
an accident of file order. A chain that names a system the signal doesn't
have is an error too. `next` works once, and only while the function
runs, not after an `await`.
[`internal/core/testdata/weather`](../internal/core/testdata/weather) is
the example above as a world, and `chain_test.go` plays each mix of dark,
fog and fire.

#### Adding a package to a world

A package can't know the chains of every world it goes into, so it doesn't
place itself when the world loads. Adding it is a step you take once:

```sh
make add-package WORLD=worlds/mine PACKAGE=worlds/playground/components/paint
```

copies the package into the world's `components/` (give the world's own
copy to place a package that is already there) and writes its systems into
the world's `chains.textproto`: each system that takes `next`, at the
front of its chain, and each system the package has a place for, where
the place says. A signal the world has no chain for gets one, starting
from the standard chain. Places go in the package's `systems.textproto`
(the `Place` message in
[`package.proto`](../proto/bellweather/core/v1/package.proto)):

```textproto
places { system: "fog" first: true }
places { system: "fire" before: "dark room" }
places { system: "stripe" on: "entered" before: "remember rooms" }
```

`first`, `last`, `before` and `after` are the choices; `on` narrows a
place to one signal. A `before` or `after` that names a system the chain
doesn't have puts it at the front, with a warning. The tool leaves a
system that is already in its chain where it is, keeps the file's
comments, and checks that the world loads. From then on the file is the
order: move anything anywhere, and the engine never reads a place.

### More than one component of a type

A component whose schema says `option (bellweather.core.v1.component) =
{many: true};` can be on an entity more than once, as StateMachine and
Timer can: write `component`
twice in world.textproto, or `self.add(StateMachine)` in a script, which
returns the new one. The engine gives them no names.
`self.getComponent(StateMachine)`, or `self.stateMachine`, reads the only
one and throws when there are several; `self.getComponents(StateMachine)`
lists them in the order they were added, and a script picks one by its
own fields, such as StateMachine's `name`. `self.detach(m)` takes one that
`getComponents` or `add` gave, and
`self.detach(StateMachine)` takes them all. A system `at:` or `for:` a type
runs once for the entity; the signal says which copy it is about where
that matters, as `Transition` and `StateChanged` do in `machine`. A path
reads the first. Without `many`, an entity has at most one: two fail to
load, and `add` throws.

### State machines

[`std/state`](std/state) has `StateMachine`. Its `current` is marked
`owned`: only std/state's systems set it, so a script that writes it
throws. A script asks for a change instead:

```typescript
raise(Transition, door, { machine: "lock", trigger: "unlock" })
```

std's `transition` system finds the machine whose `name` is `machine`,
checks the trigger (one the machine has no transition for throws), takes the transition from the current state if
there is one, and raises `StateChanged` with `machine`, `was`, `to` and
`trigger`. Guards are chain systems ahead of it on `transition`, which
end the chain to refuse; timing is a system on `StateChanged` that waits
and raises the next `Transition`. A state's `data` holds components, read
with `unpack(state.data, Description)`.
[`internal/core/testdata/vault`](../internal/core/testdata/vault) is a
door with an open/closed machine and a lock machine, guards, per-state
descriptions and a swing shut, and `statemachine_test.go` plays it.

Two field annotations keep a component's data honest:
`[(bellweather.core.v1.owned) = {}]` lets only the component's own
package's systems set a field, and
`[(bellweather.core.v1.among) = { list: "states.name" }]` makes the world
fail to load when a value isn't one of the values at that place in the
same component.

### Tables

Data that many entities share, such as a loot table for every goblin,
goes in a [`std/table`](std/table/schema.proto) `Table` on an entity of
its own, usually with no `Placed`. `of` names the rows' message, which a
world package defines like any other message, and each `row` is one:

```textproto
entity {
  id: "goblin_loot"
  component { [std.table.Table] {
    of: "loot.Drop"
    row { [loot.Drop] { pick: "copper" weight: 60 } }
    row { [loot.Drop] { pick: "gem_loot" weight: 10 } }
  } }
}
```

A field names a table with
`[(bellweather.core.v1.table) = { of: "loot.Drop" }]`, plus `name` when the
entity holds several tables of that type. The world fails to load if a row
isn't of the `of` type, or a field's entity has no such table. In a
script the field reads as the table, and its `rows` as plain data typed by
`of` (entities in them are ids, as in any message a field holds):
`for (const drop of self.drops.from.rows)`. A table only holds rows; what
a system does with them is up to the system.
[`internal/core/testdata/loot`](../internal/core/testdata/loot) has goblins
sharing one table and a table that names another.

The server tries each command on the live game with a journal of what it
changes (`Game.Begin`, `Commit`, `Rollback`), and undoes it if the command
fails. A rolled-back command's waits are dropped with it.

`go test ./internal/core -run TestScriptsTypeCheck` type-checks every
world's scripts with `tsc` (TypeScript 7, a single native binary that the
dev container has). `core.CheckScripts` does the same for one world.

The standard packages are in `std/`. A world adds its own in
`worlds/<name>/components/`, and a world package with the same name as a
standard one replaces it. A world's systems run before the standard ones.

A world's entities are in `worlds/<name>/world.textproto`, in the format of
[`proto/bellweather/core/v1/world.proto`](../proto/bellweather/core/v1/world.proto).
`internal/core/testdata/lift` is a small world with the lift from the core
spec.

A world's `world.textproto` starts with
`# proto-message: bellweather.core.v1.World`. The standard packages are
built into the server (`components/embed.go`).

What a player sees is components on their entity, from
[`std/panes`](std/panes/schema.proto). `Join` gives every player all
of them but `ReportView`, which the game's end gives them:

- `CommandStream` and `WorldStream` gather the lines `tell` sends them. The
  server sends each new line once and empties the stream.
- `SoundStream` gathers the sound cues `play` sends them, which the server
  sends once in the same way. std's [`sound`](std/sound/schema.proto)
  package plays them from data: a `Sound` names the signal that plays it,
  and its `sound` system stands on every signal and runs where an entity
  has a Sound for it. An `Ambient` loops for everyone in its room while
  its tests hold, checked on attach, detach and move. Both come first in
  the chain for `entered` (`sound`, `ambient`), so a dark room doesn't
  silence them; a world that lists that chain lists them too.
- `RoomView` is the room panel: a title and the exits, people and things
  it lists. Before the server sends it, the kernel raises `DrawRoom` at
  the player, and std's `room view` system fills it in with what is in the
  room and isn't Hidden. A system ahead of `room view` in the chain can
  show something else: std's `Dark` (in [`std/dark`](std/dark)) shows nothing unless a
  `Lit` thing is in the room, set down or carried by anyone there.
- `MapView` is drawn by the kernel from the room components (Location,
  Placed, Exit, Names, Hidden, Mappable, Floor). Its `revealed` and
  `visited` rooms are what that player knows: the standard
  `remember rooms` system adds a room on entering it, and any system may
  add more.
- `ReportView` is the final report. std/world's `game over` system
  attaches it to every player when `World.phase` becomes `FINISHED`, and
  detaching it closes the report on the client. Before the server sends
  it, the kernel raises `DrawReport` at the player, and std's
  `report view` system fills it in: a title from `World.outcome` (else
  Victory or Defeat by `World.won`), `World.ending` as its summary, and
  figures such as the time played and the rooms on the player's map. A
  system ahead of `report view` in the chain can change any of it.

The views are sent again when their drawing changes.

Leaving a game raises `quit` at the world. std/world's `leave` system
tells the others, and if the leaver is the host (`Player.host`) and the
game isn't over, it ends the game with the outcome "Game over".

The server does nothing else with them. The word pane (verbs and targets in
reach) is worked out from reach each time, not stored.
[`worlds/playground`](../worlds/playground) is a world written for the core.
