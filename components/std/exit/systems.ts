import { stop, system, tell } from "bellweather"
import { Exit, Go, Locked } from "bellweather/components"

// An exit takes whoever goes through it to its room, unless its door, or
// the exit itself, is Locked.
system("go", { on: Go, at: Exit }, (self, { by }) => {
  const door = self.exit.door
  if (door?.has(Locked)) {
    tell(by, `${door} is locked.`)
    return stop
  }
  if (self.has(Locked)) {
    tell(by, `${self} is locked.`)
    return stop
  }
  const to = self.exit.to
  if (to == null) {
    tell(by, `${self} leads nowhere.`)
    return stop
  }
  by.moveTo(to, self)
})

