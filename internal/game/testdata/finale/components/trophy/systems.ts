import { query, system } from "bellweather"
import { Take, Trophy, World } from "bellweather/components"

system("win", { on: Take, at: Trophy, after: ["take"] }, (self, { by }) => {
  for (const w of query(World)) {
    w.world.phase = "FINISHED"
    w.world.won = true
    w.world.ending = `${by} lifts ${self}.`
  }
})
