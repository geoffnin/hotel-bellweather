import { query, stop, system, tell } from "bellweather"
import { Answer, Answered, Live, Phone, World } from "bellweather/components"

system("answer", { on: Answer, at: Phone }, (self, { by }) => {
  const p = self.phone
  if (self.has(Answered)) {
    tell(by, p.again)
    return stop
  }
  if (!p.board?.has(Live)) {
    tell(by, p.blocked)
    return stop
  }
  self.attach(Answered)
  tell(by, p.text)
  tell.here(by, `${by} ${p.seen}`, { except: by })
  tell.here(p.effectRoom, p.effect, { style: "effect" })
  for (const w of query(World)) {
    w.world.phase = "FINISHED"
    w.world.won = true
    w.world.ending = `${by} ${p.seen}`
  }
})
