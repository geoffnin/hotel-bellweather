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
  
  A text field can instead name another value, such as a room's first-entry text that is its own description's text (`$self.description.text`): the field shows the path and what it reads now, and the link button beside any text field builds one, a step at a time.
- **Changes** stay in the page until you save (the Save button, or Ctrl+S / ⌘S). Saving rewrites only that entity's block in `world.textproto`. Its components you didn't change keep their text, the comments above each component stay, and every other line of the file stays as it was; a changed component is written in the house style, without comments inside it. Add and remove components on the card; make and delete entities from the tree and the inspector. A new entity made while a room or container is selected is placed in it.
- **Problems**: after every save the editor loads the world as the server would and lists what stops it loading, on the entity each problem is about and in the Problems list at the top.

The editor reads the files afresh on every request, so edits made by hand, in VS Code or by Claude show up on reload.

## A package's own cards

Any component package can draw its components' cards itself, with a `card.tsx` in its directory beside `schema.proto` and `systems.ts`. It exports one React component per component it draws, named like the component's message; the others keep the generic card. `components/std/state/card.tsx` draws StateMachine: the states as a diagram with their transitions, the start state, and the selected state's ways out and the components that go with it.

```tsx
import "./card.css"; // optional: styles for this package's cards
import { Row, Text, type CardProps } from "bellweather/editor";

export function Lamp({ value, onChange }: CardProps) {
  return (
    <Row label="Lit text" hint="What a player reads while it's on.">
      <Text multiline value={String(value.lit ?? "")} onChange={(v) => onChange({ ...value, lit: v })} />
    </Row>
  );
}
```

- `value` is the component as JSON, with the field names of `schema.proto`; `onChange` takes the whole new value. `type` has the fields' schema and comments.
- A card imports only `react`, `bellweather/editor` and its own package's `.ts`, `.tsx` and `.css` files. `bellweather/editor` is the kit the editor's own cards are made of (its source is `editor/src/kit`): `Row` (a label, hint and control), `Text`, `Ref` (text that may name another value), `EntityPick`, `Chips`, `Select`, `Seg`, `Switch`, `List` (items folded to one line), `Fields` and `FieldRow` (the generic controls for any fields), `AnyEditor` (a field that holds any component), and `useEnv()` for the schemas, the entities, the entity being edited and a way to open another.
- The editor builds the card when the page asks for it, reading the files afresh (std's from `components/std` in the checkout), so an edit shows on reload. A card that doesn't build or fails while drawing shows its error above the generic fields.
- `#/card/ENTITY/Type`, such as http://127.0.0.1:4000/#/card/clerk/StateMachine, shows one card alone, with a switch to compare it with the generic fields: the place to work on a card.
- `npm run check` in `editor/` type checks every `card.tsx` in `components/std` and the worlds' packages.

## Next

The design canvas (https://claude.ai/artifact/RNE3NFGtKqBYeTpTqvujpU) shows the planned workspaces: Places (the map from Mappable, with ways out from Exit entities), Talk (topics by person and state) and Behaviour (signals, the verbs that raise them, and the chain of systems that answer them, with their code).

## Code

- `cmd/editor`: the command.
- `internal/editor`: the API. `GET /api/world` returns the entities with their components as JSON, the schemas, the problems and the packages with cards; `PUT /api/entities/{id}`, `POST /api/entities` and `DELETE /api/entities/{id}` write one entity; `GET /api/cards/{package}` builds a package's card with esbuild. Writes from another page's origin are refused.
- `internal/worldfile`: finds and replaces one entity's block in `world.textproto`, and formats a block in the house style. Its test checks that every world in the repository reads back the same.
- `internal/core/schema.go`: loads the packages without a game, for their schemas and field options.
- `editor/`: the React page; `editor/src/kit` is the kit cards are built from. `make editor-test` type checks, tests and builds it in Docker, as CI does.
