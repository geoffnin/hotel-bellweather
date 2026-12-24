import { query, stop, system, tell } from "bellweather"
import { Proclamation, SealIt, World } from "bellweather/components"

// Sealing either proclamation settles the matter for good: the game ends,
// won or lost.
system("seal", { on: SealIt, at: Proclamation }, (self, { by }) => {
  const p = self.proclamation
  if (p.seal == null || !p.seal.isIn(by)) {
    tell(by, p.blocked)
    return stop
  }
  tell(by, p.text)
  tell.here(by, `${by} ${p.seen}`, { except: by })
  for (const w of query(World)) {
    w.world.phase = "FINISHED"
    w.world.won = p.wins
    w.world.ending = `${by} ${p.seen}`
  }
})
