import { type Entity, query, raise, system, tell } from "bellweather"
import {
  Attached, Breaker, Detached, Groups, LightSwitch, Lit, StateChanged, Transition, Use,
} from "bellweather/components"

// A room has power while every breaker on a circuit it is in is on. A
// room on no circuit always has power.
function powered(room: Entity | null): boolean {
  const circuits = room?.groups?.in ?? []
  return query(Breaker)
    .filter(b => circuits.includes(b.breaker.circuit))
    .every(b => b.stateMachine?.current == "on")
}

// The light is worked out again from its switch and its room's power,
// never toggled, so a light switched off before a power cut stays off
// when the power comes back.
function relight(light: Entity) {
  const on = light.stateMachine?.current == "on" && powered(light.here)
  // Attaching what is there, or detaching what isn't, changes nothing
  // and raises nothing.
  if (on) {
    light.attach(Lit)
  } else {
    light.detach(Lit)
  }
}

system("flip", { on: Use, at: LightSwitch }, self => {
  raise(Transition, self, { trigger: "flip" })
})

system("flipped", { on: StateChanged, at: LightSwitch }, (self, { by, to }) => {
  tell(by, `You flip ${self} ${to}.`)
  tell.here(self, `${by} flips ${self} ${to}.`, { except: by })
  relight(self)
  if (to == "on" && !self.has(Lit)) {
    tell(by, "Nothing happens.")
  }
})

system("throw", { on: Use, at: Breaker }, self => {
  raise(Transition, self, { trigger: "throw" })
})

system("thrown", { on: StateChanged, at: Breaker }, (self, { by, to }) => {
  const way = to == "on" ? "up" : "down"
  tell(by, `You throw ${self} ${way}. Somewhere down the corridor, a relay clunks.`)
  tell.here(self, `${by} throws ${self} ${way}.`, { except: by })
  for (const room of query(Groups).filter(r => r.groups.in.includes(self.breaker.circuit))) {
    for (const light of room.contents.filter(c => c.has(LightSwitch))) {
      relight(light)
    }
  }
})

// Only a light that really changes is news, so nobody in a room whose
// switch is already off hears about a power cut.
system("lights on", { on: Attached, at: LightSwitch }, (self, { component }) => {
  if (component == "Lit") tell.here(self, "The lights come on.")
})

system("lights off", { on: Detached, at: LightSwitch }, (self, { component }) => {
  if (component == "Lit") tell.here(self, "The lights go out.")
})
