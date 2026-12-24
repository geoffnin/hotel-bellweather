import { system, tell } from "bellweather"
import { Clock, Struck } from "bellweather/components"

system("strike", { on: Struck, at: Clock }, (self) => {
  self.clock.hour = self.clock.hour >= 12 ? 1 : self.clock.hour + 1
  tell.heard(self, 1, `The clock strikes ${self.clock.hour}.`)
})
