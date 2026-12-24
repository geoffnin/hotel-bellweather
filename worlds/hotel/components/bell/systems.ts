import { stop, system, tell } from "bellweather"
import { Bell, Hidden, Ring } from "bellweather/components"

system("ring", { on: Ring, at: Bell }, (self, { by }) => {
  const b = self.bell
  if (b.rungOnce) {
    tell(by, b.again)
    tell.here(by, `${by} rings ${self}.`, { except: by })
    return stop
  }
  b.rungOnce = true
  tell(by, b.rung)
  tell.here(by, `${by} ${b.seen}`, { except: by })
  for (const exit of b.reveals) {
    if (exit?.has(Hidden)) {
      exit.detach(Hidden)
    }
  }
  tell.here(b.effectRoom, b.effect, { style: "effect" })
})
