import { type Entity, stop, system, tell } from "bellweather"
import { Dark, Entered, Lamp, Light, Lit, Look, Player, Snuff } from "bellweather/components"

system("light", { on: Light, at: Lamp }, (self, { by }) => {
  if (self.has(Lit)) {
    tell(by, `${self} is already lit.`)
    return stop
  }
  self.attach(Lit)
  tell(by, `You light ${self}. Warm yellow light spills out.`)
  tell.here(by, `${by} lights ${self}.`, { except: by })
})

system("snuff", { on: Snuff, at: Lamp }, (self, { by }) => {
  if (!self.has(Lit)) {
    tell(by, `${self} isn't lit.`)
    return stop
  }
  self.detach(Lit)
  tell(by, `You turn down the wick of ${self} until the flame goes out.`)
  tell.here(by, `${by} puts out ${self}.`, { except: by })
})

system("look-lamp", { on: Look, at: Lamp }, (self, { by }) => {
  tell(by, self.has(Lit) ? self.lamp.litText : self.lamp.darkText)
  return stop
})

// A dark room shows nothing unless its lamp is lit inside it, carried or
// set down. These run before the standard look and arrive, and stop them.
function lightIn(room: Entity, lamp: Entity | null): boolean {
  return lamp != null && lamp.has(Lit) && lamp.isIn(room)
}

system("dark-look", { on: Look, at: Dark }, (self, { by }) => {
  if (!lightIn(self, self.dark.lamp)) {
    tell(by, self.dark.unlitText)
    return stop
  }
})

system("dark-arrive", { on: Entered, at: Dark }, (self, { thing, via }) => {
  if (thing?.has(Player) && via != null && !lightIn(self, self.dark.lamp)) {
    tell(thing, self.dark.unlitText, { style: "room" })
    tell.here(self, "Someone shuffles in out of the dark.", { except: thing })
    return stop
  }
})
