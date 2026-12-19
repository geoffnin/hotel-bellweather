# World editor

The world editor runs on your own machine and edits a world folder in the browser. It is a Go program, [cmd/world-editor](../cmd/world-editor), which reads and writes the textproto files and serves a React UI from [editor/](../editor).

```sh
make editor                       # edits worlds/hotel
make editor WORLD=path/to/world   # any world folder
```

Then open <http://localhost:4000>. Stop it with Ctrl+C.

## Desktop app

The same editor also comes as one desktop app, [cmd/world-editor-app](../cmd/world-editor-app): it runs the editor server inside the app on a free local port and shows the UI in a native window ([Wails](https://v3.wails.io), the system's own webview, not a bundled browser). There is nothing else to start, and closing the window stops the server. Closing (or Cmd+Q) with unsaved work asks first: the app asks the page, which runs the same check as the browser's leave-page warning, so typing not yet committed from a field and edits still on their way count too ([editor/src/desktop.ts](../editor/src/desktop.ts)).

![The desktop app](../editor/docs/screenshots/desktop-app.png)

- **Download it**: every pull request and push to main that touches the editor runs the "World editor app" workflow, which builds Linux, macOS and Windows versions. Open the run's Summary page and download `world-editor-<os>`.
- **Build it yourself**: `make editor-app` (or `scripts/build-editor-app.sh`) writes it to `bin/editor-app/`. It builds natively, not in Docker, so it needs Go and Node on your computer, plus the Xcode command line tools on macOS or `libgtk-4-dev libwebkitgtk-6.0-dev` on Linux.
- **Run it**: open the app and choose a world folder, such as `worlds/hotel` in your checkout. From a terminal, `world-editor -world path/to/world` skips the question. Text you write is credited to `-author`, else `BELLWEATHER_AUTHOR`, else the world folder's own `git config user.name`, else your user name.

On macOS the app is ad hoc signed, not notarized, so the first time right-click it and choose Open (or run `xattr -dr com.apple.quarantine "Bellweather World Editor.app"`). Windows needs the WebView2 runtime, which Windows 10 and 11 already have. Linux needs the GTK 4 and WebKitGTK 6 libraries (`libgtk-4-1 libwebkitgtk-6.0-4` on Ubuntu 24.04).

## How it works

- **An entity is an id, a name and components.** There are no entity types. What an entity does follows from its components, and the loader checks that they combine in ways the engine supports, for example that an exit stands alone, or that intro needs world. Templates (Zone, Room, Exit, Character, Item, Empty) are only starting sets of components, each with a default icon. An entity shows the icon of the first template its components match.
- **One file.** Every entity lives in `world.textproto`. Dialogue and dialogue tests keep their own folders, because they aren't entities yet.
- **The loader is the only validator.** Every edit is checked by loading the whole working copy with the same loader the server uses. The status bar shows "World loads" or the loader's error, with links to the entities it names.
- **Edits stay in memory until Save.** Save (Ctrl+S) writes `world.textproto` only when the world loads. It also refuses to overwrite the file if it changed on disk since the editor read it. The new file is written beside the old one and renamed over it, so the file is always whole. Revert reads the file again and drops unsaved edits.
- **The file is written the way the converter writes it**: the header line, then canonical multi-line text format. When there are unsaved edits, Save rewrites the whole file that way, so hand formatting and comments in it don't survive; with no unsaved edits, Save leaves the file untouched. A file already in that form, saved with no change in meaning, comes out byte for byte the same.
- **Text records who wrote it.** When you change a piece of text, its provenance becomes human-written, with your name (`git config user.name`, or `-author`) and the time.
- **Forms and columns come from the schema.** The inspector builds every component's form from `world.proto`. A field marked with the `(ref)` option gets a picker: entities with the named components, such as `room`, `flag` names, or dialogue files (the dialogue list shows `.textproto` files with the Dialogue header outside hidden folders; a path the loader accepts but the list skips still works and shows as "not listed"). The same option powers the inspector's "Used by" list. A new schema field shows up in the editor without UI work.

## What works today

The **Story** workspace lays the story out as beats: the author's intent, told as story, linked to what in the world makes each happen. A beat is an entity with the `beat` component (see [authoring-worlds.md](authoring-worlds.md#story-beats)); players never see it and the engine doesn't read it. The left is the outline, in story order (the order of the world file); a beat no playtest can see is marked "idea", and one with a problem has a warning. The middle has a card per beat: its story, what it happens through (each link goes to what it names) and how a playtest can tell it has happened. The right edits the chosen beat in place: Story, Happens through (link things, places, people, story facts, dialogue files, or an action, handler or line by its id), Observed when (not tracked, lobby, start, flag, room or states, with what sets the flag or state in the world), Every field, and the beat's problems. Earlier and Later move the beat in the story, as one undo step. Add a beat creates one at the end.

A fact is a flag (`door-revealed`), a state on an entity (`switchboard: live`) or carrying a thing (`carrying brass key`); the editor indexes every place in the world and its dialogue that sets, clears or needs one (`GET /api/state` returns it as `facts`, built by `internal/editor/facts.go`). Choosing a fact, here or from another workspace, shows what sets it, clears it, needs it or needs it unset, the beats it reaches, links to edit each in Data or Dialogue, and Show on map.

**Play from beat** starts a game at the beginning of a beat: every tracked beat before it already observed, in the room of the nearest one. Playtest's Story tab shows which beats this game has reached, when, and what did it: the game itself records a beat the first moment what marks it holds (`seen` in `GET /api/playtest`), with the command or event that caused that change ("use bell") and what showed it ("door-revealed was set", "Ada walked into Unnumbered room"), and flags a beat reached ahead of one earlier in the story.

**Try from here** starts a game right before a moment: in its room, with every fact it needs set (and what their setters needed, all the way back) and the things it needs carried. It is in the Story inspector, and in the top bar for the selected entity. Playtest shows the setup above the game, where any of it can be changed, and Start as players do goes back to the normal start. The server applies it with the debugger's hooks right after start (`from` on `POST /api/playtest/start`).

The story shows in the other workspaces too, in beats where it can. A fact that marks a beat is named as that beat ("Beat 3 · A door that wasn't there") wherever it appears, and a line that tests a beat's flag says "after beat 3" or "before beat 3". The Map's story lens takes a beat, ringing the rooms of what it links to and where it is marked, or any other fact.

**One model, followed anywhere.** The server keeps one relationship index of the world (`links` in `GET /api/state`, built by `internal/editor/links.go`): every reference a field makes (the schema's `(ref)` option: a thing is in a room, an exit leads into one, a character speaks a dialogue file, a workflow sends to an entity), every fact an entity or file sets, clears, needs or checks, and the effects that join them through a fact (the bell *reveals* the passage that needs the flag it sets; a lever *unlocks* a door whose `traverse_if` checks its state; a switch *switches* what depends on it; an action *rewrites* a description). The Inspector and the Dialogue file list show these as **Links**, read both ways ("Reveals" on the bell, "Revealed by" on the passage), and every chip goes to what it names. Selection is one for the whole editor: select something in Data and it is selected on the Map (which follows an exit or a thing to its map), in Logic and, for a beat, in Story. **Back** and **Forward** (top bar, Alt+Left and Alt+Right, Cmd+[ and Cmd+], or the mouse's own buttons) walk the places you have been, apart from Undo; quick steps through rows in one workspace count as one place.

Every workspace reads in the author's terms first and folds the mechanics away, as Story does:

- **Inspector.** Above the components, the selected entity reads as players meet it: what they read, with each addition said in story time ("After beat 5", "Before beat 5", "On a return visit", "Looking at chair"), its ways out ("West to Hallway: open after beat 2"), what is here, where a thing or person is, what using it does and which beat that reaches, and what its workflow does. Names link to their entities. The components fold under How the world does it, which remembers whether it was left open; each section's Edit opens it at the component that holds what the section says. An entity with nothing a player reads, such as a zone or a beat, shows its components as before.
- **Logic: Follow the thread.** The third Logic view puts what is in hand in the middle, what it depends on to its left and what it affects to its right, a few steps out (Steps out, 1 to 5). Each link in the index says which way cause runs (`flow`: `on` when it acts on the other end, `in` when the other end acts on it; links that only place or name things carry none), and the workflow wiring adds sends, including those from each button a listening query finds. Every arrow reads as a sentence ("reception bell *reveals* Hallway, east, through door-revealed"), and the pane below writes each route out ("…which leads into Unnumbered room, which marks Beat 4"). Choosing a box follows from there; Back returns. Follow the thread is offered beside Links in the Inspector and Dialogue, and on a beat or a fact in Story.
- **Logic.** A workflow's `summary` (a sentence or two, written by the author; the engine doesn't read it) heads its Behaviour pane and labels its node on the graph, in place of "workflow · 2 handlers". The steps follow as before.
- **Playtest.** Before a game, the beats are listed with Play from here, each starting the game with the beats before it observed (the same setup as Play from beat in Story).
- **Dialogue.** A topic whose lines are the same at every rapport shows them once, in one wide cell marked "at any rapport", with buttons to add a line for one band.
- **Map.** With no room selected, the map with the most rooms opens first.

![Story workspace](../editor/docs/screenshots/story/story-beats.png)

The **Data** workspace is the complete workflow:

- **Hierarchy** (left, default tab). Entities nest under the entity their `location` names: zones, then rooms, then what's in them; exits sit under the room they lead from. **Offstage** lists entities with no place yet (defined, but not in play until a rule places them), and "In a missing place" lists any whose place doesn't exist. Drag entities onto a place to move them, or onto Offstage to take them out; dragging a multi-selection moves all of it as one undo step. Icons: world globe, zone folder, room an outlined square, exit door, character a little person, item a box, empty entity a dotted circle.
- **Queries** (left, second tab). Saved queries list everything, each template, problems and AI text nobody has reviewed. "By component" lists every component with a count. The query bar takes `has:location -has:room is:item` and plain words that match ids and names.
- **The table.** One row per entity, with only what every entity has: name (editable in place), id, template and a dot for each component. Components differ per entity, so they are edited in the inspector, not as columns.
- **Inspector.** Edit the name and every component of the selected row. Add any component that combines with the ones there, or remove one. "Used by" lists the entities that point at it.
- **Batch edit.** Shift or Ctrl click selects several rows (Ctrl+A selects every visible row; Shift+arrows extend). The inspector then shows only the components they all share, with fields that differ shown empty. A value set there is set on all of them, and adding or removing a component applies to all. Each change is one undo step.
- **Textproto.** The selected rows as Save will write them, unsaved edits included.
- **New entity** (N, or + above the hierarchy) works like Godot's Create New Node: search the templates (Recent on the left), see what each starts with and where it will go, and press Enter. It goes under the selected entity, or the nearest place up its location chain that can hold it, is named after its template, and the hierarchy opens an inline rename (F2 or double-click renames later).
- **Delete** (Del, every selected row), **undo** (Ctrl+Z) and **redo** (Ctrl+Shift+Z). Up and down arrows move through the rows.

The Map workspace draws each map (a floor, or a zone without floors) from the rooms' `plot` components: rooms as boxes, exits as lines with their directions (`N ⇄ S`, `passage →` one way), curved between rooms that aren't neighbours, such as a secret passage. Each mark means one thing: a faint dotted line is hidden until something happens (`requires`, `conditions`), amber with a 🔒 is in sight but locked (`traverse_if`), and the tooltip says what opens each. The Inspector's sheets read passages the same way (passages.ts is the one reading of an exit for both). Ways to another map or to an unplaced room are marks above the room; click one to go there. The map is only a drawing: exits are never checked against it. Click a room or a line to edit it in the same Inspector as the Data workspace. Drag rooms to move them (every selected room moves together, as one undo step; a room already on the target cell stops the move). Drag the background to pan and use the wheel to zoom. To draw: double-click an empty cell for a new room there; drag the + on a room's edge onto another room for an exit (its direction is the compass heading between them and the way back is the opposite, refused if either room already uses that word, so change them in the Inspector for anything else); drag the dots along a room's bottom edge (its things and characters) onto another room to move them there. Each is one undo step. Unplaced rooms are listed top left: drag one onto the map, or press Arrange to place them all from their exits (`GET /api/placement` suggests the cells, and the editor applies them as one undo step).

![Map workspace](../editor/docs/screenshots/map.png)

Docks are drawn as dashed slots on their floor's map, with the room docked there at the start (such as the elevator car) inside; click the car to inspect it, and exits into a dock are drawn like any other.

The Logic workspace shows how entities work together. The graph draws an arrow for each event one entity sends another: buttons, whose `pressed` reaches a workflow that listens through a query (drawn as a dashed box with its rule, such as `location.in = elevator`, and what it finds in the world file now; the engine runs it again at each press), actions that `send`, workflow steps that `send` (the car telling the grilles to open), and the engine's `docked` and `undocked`. Turn on Moves and Says in to also see where workflows move their entity and which rooms they speak in. A dashed arrow means "one of these": the target is an argument or a query, and the editor works out every entity it could be from the values the world sends. Select an entity, in the graph or any other workspace, and the pane below writes out what it does: the events it receives and from whom, each handler and activity as plain steps (`When pressed arrives from what elevator-buttons finds: Do ride-to with dock = $value`), and what each query can find. Edit it in the Inspector beside it, where a step shows one picker for its kind (Sequence, Call, Say, Send, Wait…) and only the fields of the kind chosen.

![Logic workspace](../editor/docs/screenshots/logic.png)

Switch to Flow, or double-click a workflow in the overview, to see that workflow as a flow graph in the manner of Bolt. Each handler starts at an event unit (`On pressed`) whose outputs are the event's arguments; a handler listening through a query has that query's unit wired into its `from` input. White control wires run from step to step in the order they happen, through `If` units for conditions and `For each` units for loops, and parallel steps branch onto rows of their own. Coloured value wires carry arguments to the inputs that use them (`$value` into the `dock` of `Do ride-to`); a literal value is written on its input. Activities are chains of their own, starting at an `Activity` unit. `Ask` units have two control outputs, `done` and `refused`; a `refused` nothing is wired to is drawn faded, since the run stops there if it happens. `Let` steps are value units (`Where is`, `Level of`, `Difference`, `Multiply`) whose output is the value's name, wired on to whatever uses it.

The flow graph edits the workflow in place, like any other edit (undo, Save and the loader's check all apply):

- Select a unit, then press **+** beside one of its control outputs to open the unit finder; type to filter and press Enter or pick one. The new unit goes after that output: after the step, into an `If` branch, a loop body, or an ask's refused branch.
- **Delete unit** (or the Delete key) removes the selected unit and everything inside it.
- Click an input to type its value: a literal, `$name` for a value, or `self`. A wait's seconds become milliseconds.
- Drag from a value output (an event's argument, a loop's item, a `Let`'s value, an activity's param) onto an input to wire it; this writes `$name` there.
- Click a value output's name to rename it; uses of the old name aren't renamed, and the loader will say where.

Conditions, queries and new handlers are still edited in the Inspector.

![Adding a unit after Wait](../editor/docs/screenshots/flow-edit.png)

![Flow graph](../editor/docs/screenshots/flow.png)

The Dialogue workspace edits NPC dialogue files (`dialogue/<npc>.textproto`, any file with the Dialogue header). Pick a file on the left, or press New above the list to make one: name it, optionally pick the character who speaks it, and the editor makes `dialogue/<name>.textproto` with a greeting and a fallback line so the world still loads. Save creates the file (refusing if something appeared at that path meanwhile); Revert drops it, and undo doesn't. In an existing file, the middle lists its greeting and fallback, then every question with its label, reply, how many phrasings, examples and near misses it has, and which lines hint at it. A word in a line is highlighted when it is one of another question's keywords (the words of its phrasings and label, minus common words and plural s), since that is how players learn what to ask. A question no greeting, fallback or reply hints at is marked "not hinted": players can only find it by guessing. Select the greeting box, a question or Clarifications to edit it on the right with the same schema forms as the Inspector; Add question and the bin icon add and delete questions. Edits go to a working copy of the file: the loader checks them like entity edits, undo and redo work, the Textproto tab shows the file as Save will write it, and Save writes only the files that changed, refusing if any changed on disk. Saving rewrites a dialogue file in the editor's own layout (one field per line). Rapport and topic markup aren't in the game yet, so there is nothing for them here. Dialogue test files (`tests/`) are not edited here yet.

![Dialogue workspace](../editor/docs/screenshots/dialogue.png)

A file written as topic lines (see [authoring-worlds.md](authoring-worlds.md#topic-lines-trial)) shows as a grid instead: the greeting, each topic and "anything else" down the side, rapport bands (Cold, Neutral, Warm, Trusted) across the top. A cell lists the lines aimed at that band, with chips for their tone and flag conditions; "uses Neutral" means only lines with no rapport bounds apply there, and a dashed cell means nothing in that row can be said, so the NPC falls back to anything. The + in a cell adds a line for that row and band, and Add a topic starts a row for any entity. Below the grid, "How a party learns each topic" follows the {id} marks from the greeting outwards and flags topics nothing mentions. Each topic row lists what players can type to bring it up ("say key · brass key"): its id, its names and aliases without an article, and a longer name's last word. A line's {key} mark names the entity with id `key`, so players read "brass key" and learn that topic. Try it takes what a player types and shows how the game hears it, with the game's own matching: the topic, and why (the id, a name, the end of a name, a name inside the phrase, or a question about the NPC), or no topic, in which case an anything line answers. By default the party knows this NPC's topics and whatever its lines mention; when the phrase names something else, it says which topic that would be once players learn the name. "Party knows every name" lifts that limit. You can also pick a tone, topic, rapport and flags directly; either way it shows the line that wins, by the game's rule. Select a line to edit it on the right, where Competing lines lists the other lines for the same row by how specific they are.

![Topic lines](../editor/docs/screenshots/dialogue-lines.png)

The Playtest workspace plays the world as it is in the editor, unsaved edits included, with a debugger beside it, like a game engine's Play mode. Play runs a game in the editor's own process with you as its only player (the name box sets yours) and types `start` for you; Start paused waits in the lobby with the clock stopped instead. There is no network listener, so nobody else can join. The left side is what a player reads, split like the game client into the world stream above and your commands and their replies below, with refused commands in red; type below it (up and down arrows bring back earlier commands). Under the transcript, the room you're in, the things there and what you carry link to their entities.

- **Pause** stops the game's clock: nothing timed happens, and commands are held (refused with "paused") until you Resume. **Step** pauses, moves the clock straight to the next thing it has to do (a workflow's wait ending, an action's later step, the opening's next line, a clock chime) and lets it happen. The editor owns this clock; the game itself is unchanged.
- **State** shows the game as the last change left it: play time and when the next thing is due, flags, workflows running and the step each branch is on, timers, entity states that hold, rapport, and where every entity is. What the last change touched is highlighted. While playing you can set or clear a flag, clear a state, or move an entity; these change the running game, never the world file, and are listed as editor changes.
- **Changes** lists, for each command, clock tick or edit that changed something, what it changed: moves, flags, states, workflows starting, moving on and ending, rapport, players joining.
- **Breakpoints** watch an entity (where it is, its states, its workflow), a flag (`flag:name`) or a player. Click the dot beside anything in State or Changes, or add one by name. The game pauses right after the command or tick that changes something watched, and the banner names it. A command or tick runs to the end before the game pauses: the engine can't stop in the middle of one.
- **Game client** (or Play in game client) opens the real Godot client and joins it to the game, so you play in the client while the debugger watches. Set `BELLWEATHER_CLIENT` to the command that opens it, such as `godot --path client` in a checkout or an exported client's path; the editor adds `-- --server=ws://127.0.0.1:PORT/ws --join=CODE`. Each game listens on its own loopback port for this. A client can only join before anyone types start, so the button starts a new game in the lobby when one is under way. The editor's own player only opens that lobby: it leaves when the client joins, the client's player (named by the name box) becomes host and types start, and the editor just watches. The player's side of the panel goes away, the debugger takes its place, and Messages shows every message the game sends, with who it went to. Without `BELLWEATHER_CLIENT`, the editor says how to start a client by hand.
- **Messages** logs every message the game sends, panes (room, map, vocab) included; click a row for its JSON.

The game plays the world as it was when it started, so after an edit the header says so and Restart plays the new version. Dialogue matches authored phrasings only (no embedding model). The **Bots** tab beside **You** runs LLM playtest bots on the same working copy: pick a run file, press Run bots, and watch each bot's plans, commands and notes, then read the run's report ([playtest.md](playtest.md#running-from-the-world-editor)). Not yet: going back to an earlier moment, or pausing inside a workflow step.

**Settings** (the gear at the top right) holds settings for the editor itself, not the world. For now that is the AI providers' keys for the bots: Connect OpenRouter, or set and remove a pasted key per provider. Keys are saved to `.env` in the repository root, which git ignores, and never reach the page.

![Playtest workspace](../editor/docs/screenshots/playtest.png)

Not yet supported: renaming an entity's id (other entities refer to it), templates defined by a world, and editing dialogue test files.

## Developing the UI

`make editor-test` type checks, unit tests and builds the UI in Docker, as CI does. For hot reload while working on the UI, run the Go server and Vite side by side:

```sh
go run ./cmd/world-editor -world worlds/hotel   # API on :4000
cd editor && npm install && npm run dev         # UI on :5173, proxies /api to :4000
```

`npm run build` writes the UI into `internal/editor/dist`, which the Go binary embeds. That folder is not committed. A binary built without it still runs and explains how to build the UI.

## Safety

The editor writes files, so it only answers on loopback host names. Every write must carry the editor's own header and come from its own origin, so a page on another site can't drive it.
