import { type Entity, query, system, tell } from "bellweather"
import { Dark, DrawRoom, Entered, Lit, Look, Player, Portable, RoomView, Take } from "bellweather/components"

// A dark room stands in front of the systems that would show it or let a
// player pick something out of it: looking, arriving, the room panel and
// taking (std/chains.textproto puts it first). Each takes next: with light
// it hands the signal on, and in the dark it ends the chain.

// A room is lit while any Lit thing is in it: lying there, carried by
// anyone, or inside something that is. query uses the component index, so
// this costs the number of lit things in the world, not the room's contents.
function dark(room: Entity | null): boolean {
  return room != null && room.has(Dark) && !query(Lit).some(l => l.here?.id == room.id)
}

function darkText(room: Entity): string {
  return room.dark?.text || "It is too dark to see."
}

system("dark room", { on: Look, at: Dark }, (self, e, next) => {
  if (!dark(self)) {
    return next()
  }
  tell(e.by, darkText(self))
})

// Arriving in the dark isn't a visit: the map learns the room only once
// the room panel draws it lit.
system("dark room", { on: Entered, at: Dark }, (self, e, next) => {
  const { thing, via } = e
  if (!thing?.has(Player) || via == null || !dark(self)) {
    return next()
  }
  tell(thing, darkText(self), { style: "room" })
  tell.here(self, "Someone stumbles in out of the dark.", { except: thing })
})

system("dark room", { on: DrawRoom, at: RoomView }, (self, e, next) => {
  if (!dark(self.here)) {
    return next()
  }
  self.roomView.title = "Darkness"
  self.roomView.shown = []
})

// Nobody can pick out a thing in the dark. What a player already carries
// is in hand, so taking it again still says so.
system("dark room", { on: Take, at: Portable }, (self, e, next) => {
  const { by } = e
  if (self.isIn(by) || !dark(by.here)) {
    return next()
  }
  tell(by, "Your hands find nothing in the dark.")
})
