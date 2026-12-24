import { query, system, tell, wait } from "bellweather"
import { Elevator, Exit, Grille, Locked, Moved, Pressed, Shaft } from "bellweather/components"

system("call", { on: Pressed, for: Elevator, where: (self, { from }) => from.button?.car == self }, async (self, { from, by }) => {
  const floor = from.button?.floor ?? null
  if (self.elevator.moving) {
    tell(by, "The car is already moving.")
    return
  }
  if (floor == null || self.holder == floor) {
    tell(by, "Nothing happens.")
    return
  }
  const floors = Math.abs((self.holder?.floor?.order ?? 0) - (floor.floor?.order ?? 0))
  tell.here(self, "The car lurches into motion.")
  self.elevator.moving = true
  self.moveTo(null)
  await wait(floors * 4000)
  self.moveTo(floor)
  self.elevator.moving = false
})

system("shafts", { on: Moved, at: Elevator }, (self) => {
  for (const s of query(Shaft).filter(s => s.shaft.car == self)) {
    s.moveTo(self.holder != null && self.holder == s.shaft.floor ? null : s.shaft.floor)
  }
})

system("grilles", { on: Moved, at: Elevator }, (self) => {
  for (const g of query(Grille, Exit).filter(g => g.grille.car == self)) {
    const shaft = g.grille.shaft
    if (self.holder != null && self.holder == shaft?.shaft?.floor) {
      g.exit.to = self
      g.detach(Locked)
      const out = self.elevator.out?.exit
      if (out != null) {
        out.to = g.holder
      }
      tell.here(g, "A bell chimes and the grille rattles open.")
      tell.here(self, "A bell chimes and the grille rattles open.")
    } else {
      g.exit.to = shaft
      g.attach(Locked)
    }
  }
})
