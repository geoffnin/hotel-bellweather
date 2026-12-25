# Component packages

The engine core (`internal/core`) defines every component the same way:
as a package, a directory with

- `schema.proto`: the component messages, marked with
  `option (bellweather.core.v1.component) = {};`, and one message per signal
  the package declares, marked with `option (bellweather.core.v1.signal) = {};`.
  A string field that names an entity carries
  `[(bellweather.core.v1.entity) = { needs: ["Location"] }]`. The server
  compiles this file when a world loads.
- `systems.textproto` (optional): the verbs the package's components
  answer, in the format of
  [`proto/bellweather/core/v1/package.proto`](../proto/bellweather/core/v1/package.proto).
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

The systems that run for one entity on a signal form a chain, in order:
world packages first, then the standard ones, each in file order, moved
to honour `before` and `after`, which name other systems on the same
signal. A system that takes only `(self, e)` passes the signal on when it
returns, unless it returns `stop`. One that also takes `next` passes it on
only by calling `next()`, so it can do something before the rest of the
chain, after it, or both, hand the rest a changed event, or end the chain
by not calling it. `next` has to be a plain third parameter (not one with
a default value or `...rest`), because the engine counts the function's
parameters to tell. Conditions go in the function: when it doesn't apply,
it calls `next()` and returns.

```typescript
// std/dark: in front of std's look, which it ends in the dark.
system("dark room", { on: Look, at: Dark, before: ["look"] }, (self, e, next) => {
  if (!dark(self, e.by)) return next()
  tell(e.by, darkText(self))
})

// A world's fog: changes the event, yields, then adds a line.
system("fog", { on: Look, at: Fog, before: ["fire"] }, (_self, e, next) => {
  next({ ...e, veiled: true })
  tell(e.by, "Cold fog clings to your skin.")
})

// A world's fire: before the dark room, so the dark doesn't hide it.
system("fire", { on: Look, at: Burning, before: ["dark room"] }, (_self, e, next) => {
  next()
  tell(e.by, e.veiled ? "Smoke thickens the fog and stings your eyes." : "Smoke stings your eyes.")
})
```

Which of two such systems wraps the other is the author's choice, so two
systems on a signal that both take `next` must have an order between them,
through `before` and `after` (directly or through other systems), or the
world doesn't load, and the error names both. `next` works once, and only
while the function runs, not after an `await`.
[`internal/core/testdata/weather`](../internal/core/testdata/weather) is
the example above as a world, and `chain_test.go` plays each mix of dark,
fog and fire.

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

What a player sees is four components on their entity, from
[`std/panes`](std/panes/schema.proto), which `Join` gives every player:

- `CommandStream` and `WorldStream` gather the lines `tell` sends them. The
  server sends each new line once and empties the stream.
- `RoomView` is the room panel: a title and the exits, people and things
  it lists. Before the server sends it, the kernel raises `DrawRoom` at
  the player, and std's `room view` system fills it in with what is in the
  room and isn't Hidden. A system before `room view` can show something
  else: std's `Dark` (in [`std/dark`](std/dark)) shows nothing without a
  `Lit` thing in reach.
- `MapView` is drawn by the kernel from the room components (Location,
  Placed, Exit, Names, Hidden, Mappable, Floor). Its `revealed` and
  `visited` rooms are what that player knows: the standard
  `remember rooms` system adds a room on entering it, and any system may
  add more.

Both are sent again when their drawing changes.

The server does nothing else with them. The word pane (verbs and targets in
reach) is worked out from reach each time, not stored.
[`worlds/playground`](../worlds/playground) is a world written for the core.
