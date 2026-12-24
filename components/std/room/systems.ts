import { component, type Entity, entity, system, tell } from "bellweather"
import { Entered, Left, Player, Room, type std_description_Test } from "bellweather/components"

// What a player reads on walking into a room: its first_entry the first
// time, its entry after that, and its Description when either is left out,
// with the Description's additions that hold. Whether they have been here
// is their own MapView's visited list, so it runs before "remember rooms"
// adds this visit to it.
function entryText(room: Entity, player: Entity): string {
  const been = player.mapView?.visited.some(r => r.id == room.id) ?? false
  const text = (!been && room.room?.firstEntry) || room.room?.entry || room.description?.text || ""
  const added = (room.description?.additions ?? []).filter(a => a.when.every(t => holds(room, t))).map(a => a.text)
  return [text, ...added].filter(t => t != "").join(" ")
}

// As in std/description's systems.ts.
function holds(self: Entity, t: std_description_Test): boolean {
  const e = t.on == "" ? self : entity(t.on)
  if (e == null) {
    return false
  }
  const has = (name: string) => {
    const c = component(name)
    return c != null && e.has(c)
  }
  return t.has.every(has) && !t.lacks.some(has) &&
    (t.in == "" || e.holder?.id == t.in) &&
    (t.notIn == "" || e.holder?.id != t.notIn) &&
    (!t.nowhere || e.holder == null)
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
