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
are built into the server (`components/embed.go`). It draws each player's
room, map and word panes from the standard components: Location, Placed,
Exit, Names, Listed, Portable, Player, and Mappable and Floor for the map.
[`worlds/playground`](../worlds/playground) is a world written for it.

