import { type Entity, system, tell } from "bellweather"
import { Entered, Left, Player, Room } from "bellweather/components"

// What a player reads on walking into a room: its first_entry the first
// time, its entry after that, and its Description when either is left out.
// Whether they have been here is their own MapView's visited list, so it
// runs before "remember rooms" adds this visit to it.
function entryText(room: Entity, player: Entity): string {
  const been = player.mapView?.visited.some(r => r.id == room.id) ?? false
  return (!been && room.room?.firstEntry) || room.room?.entry || room.description?.text || ""
}

system("arrive", { on: Entered, at: Room, before: ["remember rooms"] }, (self, { thing, via }) => {
  if (!thing?.has(Player) || via == null) {
    return
  }
  tell.here(self, `${thing} arrives.`, { except: thing })
  const text = entryText(self, thing)
  if (text != "") {
    tell(thing, text, { style: "room" })
  }
})

system("leave", { on: Left, at: Room }, (self, { thing, via }) => {
  if (thing?.has(Player) && via != null) {
    tell.here(self, `${thing} leaves ${via.names?.name}.`, { except: thing })
  }
})
