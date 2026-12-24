import { query, system, tell } from "bellweather"
import { Chime, Chimes, Player, World } from "bellweather/components"

// Only once the game has started: nobody hears it from the car.
system("chime", { on: Chime, at: Chimes }, (self) => {
  if (query(World).some(w => w.world.phase != "PLAYING")) {
    return
  }
  const room = self.here
  for (const p of query(Player)) {
    if (p.here == room) {
      tell(p, self.chimes.near, { stream: "world", style: "chime.near" })
    } else {
      tell(p, self.chimes.far, { stream: "world", style: "chime.distant" })
    }
  }
})
