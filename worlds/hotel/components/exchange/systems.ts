import { stop, system, tell } from "bellweather"
import { Connect, Live, Locked, On, Registered, Switchboard } from "bellweather/components"

system("connect", { on: Connect, at: Switchboard }, (self, { by }) => {
  const b = self.switchboard
  if (self.has(Live)) {
    tell(by, b.again)
    return stop
  }
  const ready = b.press?.has(Registered) && b.lit.every(s => s?.has(On)) && !b.dark.some(s => s?.has(On))
  if (!ready) {
    tell(by, b.blocked)
    tell.here(by, `${by} pulls the lever. Nothing connects.`, { except: by })
    return stop
  }
  self.attach(Live)
  for (const s of [...b.lit, ...b.dark]) {
    s?.attach(Locked)
  }
  tell(by, b.text)
  tell.here(by, `${by} ${b.seen}`, { except: by })
  tell.here(b.effectRoom, b.effect, { style: "effect" })
})
