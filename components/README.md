# Component packages

The new engine core (`internal/core`) defines every component the same way:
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

The server plays a world on this core when its `world.textproto` starts
with `# proto-message: bellweather.core.v1.World`. The standard packages
are built into the server (`components/embed.go`).

What a player sees is four components on their entity, from
[`std/panes`](std/panes/schema.proto), which `Join` gives every player:

- `CommandStream` and `WorldStream` gather the lines `tell` sends them. The
  server sends each new line once and empties the stream.
- `RoomView` and `MapView` are drawn by the kernel from the room components
  (Location, Placed, Exit, Names, Listed, Hidden, Mappable, Floor) and
  sent again when the drawing changes. `MapView.known` is the rooms that
  player knows: the standard `remember rooms` system adds a room on
  entering it, and any system may add more.

The server does nothing else with them. The word pane (verbs and targets in
reach) is worked out from reach each time, not stored.
[`worlds/playground`](../worlds/playground) is a world written for the core.
