import { query, system, tell, wait } from "bellweather"
import { Elevator, Exit, Grille, Locked, Moved, Pressed, Shaft } from "bellweather/components"

// A press sends the car to the button's floor. The car leaves its floor
// (moved offstage), takes msPerFloor for each floor, and arrives.
system("call", { on: Pressed, for: Elevator, where: (self, { from }) => from.button?.car == self }, async (self, { from, by }) => {
  const floor = from.button?.floor ?? null
  if (self.elevator.moving) {
    tell(by, `You press ${from}. The car is already on its way somewhere.`)
    return
  }
  if (floor == null || self.holder == floor) {
    tell(by, `You press ${from}. The car is already here.`)
    return
  }
  tell(by, `You press ${from}.`)
  tell.here(by, `${by} presses ${from}.`, { except: by })
  const floors = Math.abs((self.holder?.floor?.order ?? 0) - (floor.floor?.order ?? 0))
  tell.here(self, "The car shudders and begins to move.")
  // While it rides, the car's way out leads nowhere: no exit joins it to
  // a floor, so the map draws the car alone.
  const out = self.elevator.out?.exit
  out?.door?.attach(Locked)
  if (out != null) {
    out.to = null
  }
  self.elevator.moving = true
  self.moveTo(null)
  await wait(floors * self.elevator.msPerFloor)
  self.moveTo(floor)
  self.elevator.moving = false
})

// Wherever the car isn't, its shaft stands in for it.
system("shafts", { on: Moved, at: Elevator }, (self) => {
  for (const s of query(Shaft).filter(s => s.shaft.car == self)) {
    s.moveTo(self.holder != null && self.holder == s.shaft.floor ? null : s.shaft.floor)
  }
})

// The grille on the car's floor opens onto the car; the others shut on
// the empty shaft.
system("grilles", { on: Moved, at: Elevator }, (self) => {
  const out = self.elevator.out
  for (const g of query(Grille, Exit).filter(g => g.grille.car == self)) {
    const shaft = g.grille.shaft
    if (self.holder != null && self.holder == shaft?.shaft?.floor) {
      g.exit.to = self
      g.detach(Locked)
      if (out?.exit != null) {
        out.exit.to = g.holder
        out.exit.door?.detach(Locked)
      }
      tell.here(g, "A bell chimes and the grille rattles open.", { style: "chime" })
      tell.here(self, `A bell chimes and the grille rattles open on ${g.holder}.`, { style: "chime" })
    } else {
      if (!g.has(Locked)) {
        tell.here(g, "The grille clatters shut and the car sinks out of sight.")
      }
      g.exit.to = shaft
      g.attach(Locked)
    }
  }
})
