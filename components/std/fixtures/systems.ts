import { stop, system, tell } from "bellweather"
import { Hidden, Locked, On, Open, Openable, OpenIt, Switch, Use } from "bellweather/components"

system("open", { on: OpenIt, at: Openable }, (self, { by }) => {
  const o = self.openable
  if (self.has(Open)) {
    tell(by, o.already || `${self} is already open.`)
    return stop
  }
  self.attach(Open)
  for (const e of o.reveals) {
    if (e?.has(Hidden)) {
      e.detach(Hidden)
    }
  }
  tell(by, o.opened || `You open ${self}.`)
  tell.here(by, `${by} ${o.seen || `opens ${self}.`}`, { except: by })
})

system("switch", { on: Use, at: Switch }, (self, { by }) => {
  const s = self.switch
  if (self.has(Locked)) {
    tell(by, s.blocked || `${self} won't move.`)
    return stop
  }
  if (!self.has(On)) {
    self.attach(On)
    tell(by, s.onText || `You switch on ${self}.`)
    tell.here(by, `${by} ${s.onSeen || `switches on ${self}.`}`, { except: by })
    return
  }
  if (s.offText == "") {
    tell(by, s.already || `${self} is already on.`)
    return stop
  }
  self.detach(On)
  tell(by, s.offText)
  tell.here(by, `${by} ${s.offSeen || `switches off ${self}.`}`, { except: by })
})
