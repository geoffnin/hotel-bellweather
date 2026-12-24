import { stop, system, tell } from "bellweather"
import { Hidden, Lever, Pull } from "bellweather/components"

system("pull", { on: Pull, at: Lever }, (self, { by }) => {
  const l = self.lever
  if (l.pulledOnce) {
    tell(by, l.again)
    return stop
  }
  l.pulledOnce = true
  tell(by, l.pulled)
  tell.here(by, `${by} ${l.seen}`, { except: by })
  for (const exit of l.reveals) {
    if (exit?.has(Hidden)) {
      exit.detach(Hidden)
    }
  }
  tell.here(l.effectRoom, l.effect, { style: "effect" })
})
