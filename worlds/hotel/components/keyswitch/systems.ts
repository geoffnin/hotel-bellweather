import { stop, system, tell } from "bellweather"
import { KeySwitch, Powered, Turn } from "bellweather/components"

system("turn key", { on: Turn, at: KeySwitch }, (self, { by }) => {
  const k = self.keySwitch
  if (self.has(Powered)) {
    tell(by, k.already)
    return stop
  }
  if (k.key == null || !k.key.isIn(by)) {
    tell(by, k.blocked)
    return stop
  }
  self.attach(Powered)
  tell(by, k.text)
  tell.here(by, `${by} ${k.seen}`, { except: by })
})
