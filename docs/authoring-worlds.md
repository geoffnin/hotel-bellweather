# Authoring a world

Pass `-world DIR` to load `DIR/world.json`. The manifest names the world, references car and hotel files relative to the directory, sets the entry room, lists the arrival narration, and defines the clock room plus near and far chime text. The car file defines one room with ID `car`. The hotel file defines the other rooms.

Both area files contain `rooms`, with optional `items` and `npcs` maps. Use lowercase identifiers such as `reception-bell`.

- Rooms have `name`, `description`, and `exits`. Each exit has `to` and `sound`. An optional `requires` flag controls visibility and use. Define both directions when an exit should be reversible.
- Items have a `name`, starting `room`, and `description`. Set `takeable` for items players can carry. `actions` maps `open` or `use` to a private `result` and room `observation`.
- To make an action happen once per game, give it a `flag` and `repeat` text. The action can send an `effect` with a `room` and `text`. Use the same flag for a conditional exit and a room `additions` entry with `when` and `text`.
- NPCs have a `name`, `room`, `greeting`, and `topics` map. Players use `talk <id>` and `ask <id> <topic>`.

See the [hotel world](../worlds/hotel/world.json) and [test world](../tests/worlds/observatory/world.json) for complete examples. The loader validates references at startup. Games live only in memory, so world edits take effect when the server restarts, and that restart ends any games in progress.
