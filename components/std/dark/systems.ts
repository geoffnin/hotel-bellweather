import { type Entity, reach, system, tell } from "bellweather"
import { Dark, DrawRoom, Entered, Lit, Look, Player, RoomView } from "bellweather/components"

// A dark room stands in front of the systems that would show it: looking,
// arriving and the room panel. Each of these takes next, so when there is
// light it hands the signal on, and in the dark it ends the chain.

function dark(room: Entity | null, player: Entity | null): boolean {
  return room != null && player != null && room.has(Dark) && !reach(player).some(e => e.has(Lit))
}

function darkText(room: Entity): string {
  return room.dark?.text || "It is too dark to see."
}

system("dark room", { on: Look, at: Dark, before: ["look"] }, (self, e, next) => {
  if (!dark(self, e.by)) {
    return next()
  }
  tell(e.by, darkText(self))
})

// Arriving in the dark isn't a visit: the map doesn't learn the room.
system("dark room", { on: Entered, at: Dark, before: ["arrive"] }, (self, e, next) => {
  const { thing, via } = e
  if (!thing?.has(Player) || via == null || !dark(self, thing)) {
    return next()
  }
  tell(thing, darkText(self), { style: "room" })
  tell.here(self, "Someone stumbles in out of the dark.", { except: thing })
})

system("dark room", { on: DrawRoom, at: RoomView, before: ["room view"] }, (self, e, next) => {
  if (!dark(self.here, self)) {
    return next()
  }
  self.roomView.title = "Darkness"
  self.roomView.shown = []
})
