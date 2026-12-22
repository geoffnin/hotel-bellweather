# Component packages

The new engine core (`internal/core`) defines every component the same way:
as a package, a directory with

- `schema.proto`: the component messages, marked with
  `option (bellweather.core.v1.component) = {};`, and one message per signal
  the package declares, marked with `option (bellweather.core.v1.signal) = {};`.
  A string field that names an entity carries
  `[(bellweather.core.v1.entity) = { needs: ["Location"] }]`. The server
  compiles this file when a world loads.
- `systems.textproto` (optional): the verbs the package's components answer
  and its systems, in the format of
  [`proto/bellweather/core/v1/package.proto`](../proto/bellweather/core/v1/package.proto).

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
