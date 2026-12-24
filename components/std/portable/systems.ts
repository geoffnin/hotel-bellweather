import { stop, system, tell } from "bellweather"
import { Drop, Portable, Take } from "bellweather/components"

system("take", { on: Take, at: Portable }, (self, { by }) => {
  if (self.isIn(by)) {
    tell(by, `You already have ${self}.`)
    return stop
  }
  self.moveTo(by)
  tell(by, `You take ${self}.`)
  tell.here(by, `${by} takes ${self}.`, { except: by })
})

system("drop", { on: Drop, at: Portable }, (self, { by }) => {
  if (self.holder !== by) {
    tell(by, `You don't have ${self}.`)
    return stop
  }
  self.moveTo(by.holder)
  tell(by, `You drop ${self}.`)
  tell.here(by, `${by} drops ${self}.`, { except: by })
})
