# World editor

The world editor edits a world's `world.textproto` in the browser. It reads the world's component packages (std and the world's own) for their schemas, so every component any package defines gets a card with the right controls, and a new package's components show up without any change to the editor.

## Run it

```sh
make editor WORLD=worlds/hotel
```

Then open http://127.0.0.1:4000. The editor listens on your computer only, because it writes your files. Without Docker, build the page once and run the server with Go:

```sh
(cd editor && npm ci && npm run build)
go run ./cmd/editor -world worlds/hotel
```

For work on the editor itself, `npm run dev` in `editor/` serves the page with hot reload on :5173 and sends API calls to `go run ./cmd/editor` on :4000.

## What it does now

Only the Entities workspace is built. Places, Talk, Behaviour and Story are marked as coming.

- **The tree** on the left holds every entity, nested by what it is `Placed` in. Entities placed nowhere are **offstage**, grouped by their first component that says what they are (Speaker, Timer, Beat and so on). The filter matches names and ids; `has:Speaker` keeps entities with a component of that name. Coloured marks show each entity's components.
- **The inspector** on the right shows the selected entity's name and id, then one card per component, in file order, each in its component's colour. A card's controls come from the component's schema:
  - text fields are inputs, or text boxes for long text;
  - a field that names an entity offers the entities with the components it needs (`needs`), with a button that opens the one chosen;
  - a field limited to a list (`among`, such as a state machine's current state) is a select;
  - true/false fields are switches, enums are segmented buttons, numbers are number inputs;
  - lists of words are chips; lists of messages (lines, looks, transitions) fold to one-line summaries;
  - a field only the package's systems change while the game runs (`owned`) is marked "set by its package";
  - the comments in the package's `schema.proto` show under each field and card.
  
  A StateMachine card also draws its states and transitions above its fields.
- **Changes** stay in the page until you save (the Save button, or Ctrl+S / ⌘S). Saving rewrites only that entity's block in `world.textproto`, in the house style; every other line of the file, comments included, stays as it was. Add and remove components on the card; make and delete entities from the tree and the inspector. A new entity made while a room or container is selected is placed in it.
- **Problems**: after every save the editor loads the world as the server would and lists what stops it loading, on the entity each problem is about and in the Problems list at the top.

The editor reads the files afresh on every request, so edits made by hand, in VS Code or by Claude show up on reload.

## Next

The design canvas (https://claude.ai/artifact/RNE3NFGtKqBYeTpTqvujpU) shows the planned workspaces: Places (the map from Mappable, with ways out from Exit entities), Talk (topics by person and state) and Behaviour (signals, the verbs that raise them, and the chain of systems that answer them, with their code).

## Code

- `cmd/editor`: the command.
- `internal/editor`: the API. `GET /api/world` returns the entities with their components as JSON, the schemas and the problems; `PUT /api/entities/{id}`, `POST /api/entities` and `DELETE /api/entities/{id}` write one entity. Writes from another page's origin are refused.
- `internal/worldfile`: finds and replaces one entity's block in `world.textproto`, and formats a block in the house style. Its test checks that every world in the repository reads back the same.
- `internal/core/schema.go`: loads the packages without a game, for their schemas and field options.
- `editor/`: the React page. `make editor-test` type checks, tests and builds it in Docker, as CI does.
