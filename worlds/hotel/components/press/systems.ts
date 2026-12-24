import { stop, system, tell } from "bellweather"
import { Portable, Registered, RegisterPress, Use } from "bellweather/components"

// The tag goes into the press's jaws, and stays there: it is no longer
// Portable, and sits in the press's room for anyone to look at.
system("register", { on: Use, at: RegisterPress }, (self, { by }) => {
  const p = self.registerPress
  if (self.has(Registered)) {
    tell(by, p.again)
    return stop
  }
  if (p.tag == null || !p.tag.isIn(by)) {
    tell(by, p.blocked)
    return stop
  }
  p.tag.moveTo(self.holder)
  p.tag.detach(Portable)
  self.attach(Registered)
  tell(by, p.text)
  tell.here(by, `${by} ${p.seen}`, { except: by })
  tell.here(p.effectRoom, p.effect, { style: "effect" })
})
