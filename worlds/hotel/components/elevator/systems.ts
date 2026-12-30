import { type Entity, query, system, tell, wait } from "bellweather"
import { Elevator, Exit, Grille, Locked, Moved, Powered, Pressed, Shaft } from "bellweather/components"

// A press sends the car to the button's floor: the grille on its floor
// shuts, the car leaves (moved offstage), takes msPerFloor for each floor,
// and arrives. A press while it rides, on a button whose keyhole isn't
// Powered, or for the floor it is on, only clicks.
system("call", { on: Pressed, for: Elevator, where: (self, { from }) => from.button?.car == self }, async (self, { from, by }) => {
  const floor = from.button?.floor ?? null
  tell(by, `You press ${from}.`)
  tell.here(by, `${by} presses ${from}.`, { except: by })
  if (self.elevator.moving) {
    return
  }
  const needs = from.button?.needs ?? null
  if (floor == null || self.holder == floor || needs != null && !needs.has(Powered)) {
    tell(by, self.elevator.nothing)
    return
  }
  if (from.here == self) {
    tell.here(self, self.elevator.leaving)
  } else {
    for (const g of grillesOf(self)) {
      if (g.holder == from.here) {
        tell.here(from, g.grille.chains)
      }
    }
    tell.here(self, self.elevator.called)
  }
  const floors = Math.abs((self.holder?.floor?.order ?? 0) - (floor.floor?.order ?? 0))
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
  tell.here(self, self.elevator.arriving, { style: "chime" })
})

function grillesOf(car: Entity) {
  return [...query(Grille, Exit).filter(g => g.grille.car == car)]
}

// Wherever the car isn't, its shaft stands in for it.
system("shafts", { on: Moved, at: Elevator }, (self) => {
  for (const s of query(Shaft).filter(s => s.shaft.car == self)) {
    s.moveTo(self.holder != null && self.holder == s.shaft.floor ? null : s.shaft.floor)
  }
})

const opposite: Record<string, string> = { north: "south", south: "north", east: "west", west: "east" }

// The grille on the car's floor opens onto the car, and the car's way out
// leads there; the others shut on the empty shaft. The car's shut grille
// turns to the other side.
system("grilles", { on: Moved, at: Elevator }, (self) => {
  const out = self.elevator.out
  const shut = self.elevator.shut
  for (const g of grillesOf(self)) {
    const shaft = g.grille.shaft
    if (self.holder != null && self.holder == shaft?.shaft?.floor) {
      g.exit.to = self
      g.detach(Locked)
      if (out?.exit != null && out.names != null) {
        out.exit.to = g.holder
        out.names.name = g.grille.back
        out.exit.door?.detach(Locked)
      }
      if (shut?.names != null) {
        shut.names.name = opposite[g.grille.back] ?? shut.names.name
      }
      tell.here(g, g.grille.opening, { style: "chime" })
    } else {
      if (!g.has(Locked)) {
        tell.here(g, g.grille.shutting)
      }
      g.exit.to = shaft
      g.attach(Locked)
    }
  }
})
