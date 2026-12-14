# World editor

The world editor runs on your own machine and edits a world folder in the browser. It is a Go program, [cmd/world-editor](../cmd/world-editor), which reads and writes the textproto files and serves a React UI from [editor/](../editor).

```sh
make editor                       # edits worlds/hotel
make editor WORLD=path/to/world   # any world folder
```

Then open <http://localhost:4000>. Stop it with Ctrl+C.

## How it works

- **The loader is the only validator.** Every edit is checked by loading the whole working copy with the same loader the server uses. The status bar shows "World loads" or the loader's error, with links to the entities it names.
- **Edits stay in memory until Save.** Save (Ctrl+S) writes only the changed files, and only when the world loads. It also refuses to overwrite a file that changed on disk since the editor read it. Revert reads the files again and drops unsaved edits.
- **Files are written the way the converter writes them**: the header line, then multi-line text format. A file the editor didn't change in meaning comes out byte for byte the same.
- **Text records who wrote it.** When you change a piece of text, its provenance becomes human-written, with your name (`git config user.name`, or `-author`) and the time.
- **Forms come from the schema.** The inspector builds every component's form from `world.proto`. A field marked with the `(ref)` option gets a picker: entity kinds such as `room`, `flag` names, or dialogue files. The same option powers the inspector's "Used by" list. A new schema field shows up in the editor without UI work.

## What works today

The **Layout** workspace is the complete workflow:

- **Outliner.** The world, then zones, rooms, and the things and exits in each room. Offstage things and things whose place doesn't exist are listed separately. Filter by name, id or kind.
- **Inspector.** Edit the name and every component of the selected entity. Add a component the entity's kind supports, or remove one. The components that decide the kind (world, zone, room, exit) are locked.
- **Text view.** The selected entity as it will be saved.
- **New entity** (N): a room in a zone; an item or NPC in a room or offstage; an exit from a room; or a zone. The id is made from the name and can be changed.
- **Delete** (Del), **undo** (Ctrl+Z) and **redo** (Ctrl+Shift+Z).

The other workspaces are placeholders that describe what is planned: Map, Logic, Data, Dialogue and Playtest.

Not yet supported: renaming an entity's id (other entities refer to it), new entity files, and editing dialogue files.

## Developing the UI

`make editor-test` type checks, unit tests and builds the UI in Docker, as CI does. For hot reload while working on the UI, run the Go server and Vite side by side:

```sh
go run ./cmd/world-editor -world worlds/hotel   # API on :4000
cd editor && npm install && npm run dev         # UI on :5173, proxies /api to :4000
```

`npm run build` writes the UI into `internal/editor/dist`, which the Go binary embeds. That folder is not committed. A binary built without it still runs and explains how to build the UI.

## Safety

The editor writes files, so it only answers on loopback host names. Every write must carry the editor's own header and come from its own origin, so a page on another site can't drive it.
