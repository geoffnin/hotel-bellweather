# The Bellweather Annex

A small playground for the new engine core (`internal/core`): the hotel's
workshop wing, where each room shows off part of the core. It is the
first world the server plays on the core; the hotel and The King's Road
still run on the old engine.

Its own component packages are in `components/`, beside the standard ones
in [`components/std`](../../components/std). Everything players see comes
from `world.textproto` and those packages. The panes are components on
each player's entity (see [`components/README.md`](../../components/README.md)),
and the server only copies them to the client.

| Where | What it shows | Try |
|---|---|---|
| Every room | `Room`: a `first_entry` line for a player's first visit (by their own `MapView.visited`), a shorter `entry` after that, and the `Description` for `look` | walk in, leave, walk in again, `look` |
| Lobby | `bell`: a number kept in a component field, a `look` system that replaces the standard one with `stop`, and a sound heard two rooms away | `ring bell`, `look bell` |
| Lobby | `plan`: a floor plan that reveals the first floor on its reader's `MapView`, unvisited, looping over the rooms it lists; other players' maps don't change | `read plan`, then go upstairs |
| Lost Property Room | a Location that is `seen_inside`: a glass cabinet whose contents are in reach | `look cabinet`, `take key` |
| Long Corridor | `paint`: a room that handles its own `entered` signal and attaches a tag to whoever comes in, and a system every room runs to show it | walk through, then into another room with someone watching |
| Library | `secret`: a lever that detaches `Hidden` from the exits it owns, sets `Mappable.visible` on the doorways it keeps off the map, and with `reveal_room` puts the cellar on the finder's map if they have been in a room adjacent to it (`adjacentTo`, in `systems.ts`); `lamp`: `Lit` as a tag | `pull candlestick`, `take lamp`, `light lamp` |
| Wine Cellar | `Dark`: look and arrive stop before the standard systems unless the lamp is lit there | go down the hidden stair |
| Laundry | `Sink` on the room, answering a verb with no object | `wash` |
| Lift | `elevator`: the car is a room that moves between floors; `await wait()`, a `moving` field that refuses a press while it travels, and grilles that follow the car | `press button`, `press 1`, `out` |
| Gallery | `clock`: a `Timer` that strikes every 90 seconds of play | wait |
| Room 101 | `keyhole`: one Door shared by the exits on both sides; `musicbox`: a tune played out with `await wait()` | `unlock door`, `wind box` |

`internal/core/playground_test.go` walks through all of it.
