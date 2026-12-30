import { raise, stop, system, tell } from "bellweather"
import { Exit, Go, Locked, Look } from "bellweather/components"

// An exit takes whoever goes through it to its room, unless its door, or
// the exit itself, is Locked.
system("go", { on: Go, at: Exit }, (self, { by }) => {
  const door = self.exit.door
  if (door?.has(Locked) || self.has(Locked)) {
    tell(by, self.exit.blocked || `${door?.has(Locked) ? door : self} is locked.`)
    return stop
  }
  const to = self.exit.to
  if (to == null) {
    tell(by, `${self} leads nowhere.`)
    return stop
  }
  by.moveTo(to, self)
})

// Looking through an exit shows the room it leads to, as looking there
// would, so a dark room stays dark (the look raised there keeps its by).
// A Locked exit, or one whose door is Locked, reads as trying it does.
system("look through", { on: Look, at: Exit }, (self, { by }) => {
  const door = self.exit.door
  if (door?.has(Locked) || self.has(Locked)) {
    tell(by, self.exit.blocked || `${door?.has(Locked) ? door : self} is locked.`)
    return
  }
  const to = self.exit.to
  if (to == null) {
    tell(by, `${self} leads nowhere.`)
    return
  }
  raise(Look, to)
})
