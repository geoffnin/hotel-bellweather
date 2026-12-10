# Authoring a world

Pass `-world DIR` to load `DIR/world.json`. The manifest names the world, references car and hotel files relative to the directory, sets the entry room, lists the arrival narration, and defines the clock room plus near and far chime text. The car file defines one room with ID `car`. The hotel file defines the other rooms.

Both area files contain `rooms`, with optional `items` and `npcs` maps. Use lowercase identifiers such as `reception-bell`.

- Rooms have `name`, `description`, and `exits`. Each exit has `to` and `sound`. An optional `requires` flag controls visibility and use. Define both directions when an exit should be reversible.
- Items have a `name`, starting `room`, and `description`. Set `takeable` for items players can carry. `actions` maps `open` or `use` to a private `result` and room `observation`.
- To make an action happen once per game, give it a `flag` and `repeat` text. The action can send an `effect` with a `room` and `text`. Use the same flag for a conditional exit and a room `additions` entry with `when` and `text`.
- NPCs have a `name` and `room`. Add either an inline `greeting` and `topics` map or a `dialogue` directory. Players use `talk <id>` to greet an NPC. For scripted NPCs they can type a question such as `ask clerk where did you leave the key?`. Inline NPCs use `ask <id> <topic>`.

For scripted dialogue, give each NPC its own directory, such as `dialogue/clerk` relative to the world root, and reference it in the NPC's area entry. Include these files when copying the world:

- [input.rive](../worlds/hotel/dialogue/clerk/input.rive) maps phrases to `topic:<id>`, `clarify:<id>,<id>`, or `unmatched`. A trigger has one routing reply or redirects with `@` to a literal trigger in that same file. Use `//` for whole-line comments. Triggers support alternatives, optionals and wildcards. The matcher takes the winning trigger, so write explicit clarification rules for overlapping questions. Use `+ *` with `- unmatched` for an explicit catch-all. Write triggers as phrases a player would say and give an example in the fallback.
- [replies.json](../worlds/hotel/dialogue/clerk/replies.json) defines the greeting, fallback, and topic replies. A topic can have one `variant` whose `whenFlag` references an existing world flag. The server selects that reply when the flag is set in the current playthrough.

Topic IDs belong to the NPC. The loader checks for unsupported script features, missing redirects, invalid topic IDs, and unknown flags before the server starts. The saved world content includes both dialogue files, so existing games keep the script and replies they started with.

See the [hotel world](../worlds/hotel/world.json) and [test world](../tests/worlds/observatory/world.json) for complete examples. The loader validates references at startup. Saved games are tied to the content fingerprint they started with. The server stores a copy of that content in the database, so after you edit a world, existing games continue on their original content and new games use your edits. Copies that no saved game needs are removed the next time the server starts. A database from a release without this feature has no copies yet, so start the server once on the unchanged world before editing it.
