import { stop, system, tell } from "bellweather"
import { Lamp, Light, Lit, Look, Snuff } from "bellweather/components"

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
