# Authoring a world

Pass `-world DIR` to load `DIR/world.json`. The manifest names the world, references car and hotel files relative to the directory, sets the entry room, lists the arrival narration, and defines the clock room plus near and far chime text. The car file defines one room with ID `car`. The hotel file defines the other rooms.

Both area files contain `rooms`, with optional `items` and `npcs` maps. Use lowercase identifiers such as `reception-bell`.

- Rooms have `name`, `description`, and `exits`. Each exit has `to` and `sound`. An optional `requires` flag controls visibility and use. Define both directions when an exit should be reversible.
- Items have a `name`, starting `room`, and `description`. Set `takeable` for items players can carry. `actions` maps `open` or `use` to a private `result` and room `observation`.
- To make an action happen once per game, give it a `flag` and `repeat` text. The action can send an `effect` with a `room` and `text`. Use the same flag for a conditional exit and a room `additions` entry with `when` and `text`.
- NPCs have a `name`, `room`, `greeting`, and `topics` map. Players use `talk <id>` and `ask <id> <topic>`.

See the [hotel world](../worlds/hotel/world.json) and [test world](../tests/worlds/observatory/world.json) for complete examples. The loader validates references at startup. Saved games are tied to the content fingerprint they started with. The server stores a copy of that content in the database, so after you edit a world, existing games continue on their original content and new games use your edits. Copies that no saved game needs are removed the next time the server starts. A database from a release without this feature has no copies yet, so start the server once on the unchanged world before editing it.
