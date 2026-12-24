import { stop, system, tell } from "bellweather"
import { Clock, Look, Struck } from "bellweather/components"

// The clock's Timer raises Struck at it; it moves on an hour and strikes.
system("strike", { on: Struck, at: Clock }, (self) => {
  self.clock.hour = self.clock.hour >= 12 ? 1 : self.clock.hour + 1
  tell.heard(self, 2, `The grandfather clock in ${self.holder} strikes ${self.clock.hour}.`, { style: "chime" })
})

system("look-clock", { on: Look, at: Clock }, (self, { by }) => {
  tell(by, `${self.description?.text ?? ""} Its hands stand at ${self.clock.hour} o'clock.`)
  return stop
})
