import { stop, system, tell } from "bellweather"
import { Hidden, Knock, Knocker, Matinee } from "bellweather/components"

system("knock", { on: Knock, at: Knocker }, (self, { by }) => {
  const k = self.knocker
  if (self.has(Matinee)) {
    tell(by, k.again)
    return stop
  }
  for (const e of [self, ...k.with]) {
    if (e != null && !e.has(Matinee)) {
      e.attach(Matinee)
    }
  }
  for (const exit of k.reveals) {
    if (exit?.has(Hidden)) {
      exit.detach(Hidden)
    }
  }
  tell(by, k.text)
  tell.here(by, `${by} ${k.seen}`, { except: by })
})
