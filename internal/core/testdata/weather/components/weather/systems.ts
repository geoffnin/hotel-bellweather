import { system, tell } from "bellweather"
import { Burning, Fog, Look } from "bellweather/components"

// Looking at a room runs a chain, in the order chains.textproto gives:
// fog, then fire, then std's dark room, then std's look. Each takes next.
//
// Fog adjusts the event and yields: the systems after it read e.veiled.
// It adds its own line after the rest, since you feel fog even in the
// dark.
system("fog", { on: Look, at: Fog }, (_self, e, next) => {
  next({ ...e, veiled: true })
  tell(e.by, "Cold fog clings to your skin.")
})

// Fire yields, then adds a line after whatever the rest showed. The chain
// puts it before the dark room, so the dark doesn't hide the smoke.
system("fire", { on: Look, at: Burning }, (_self, e, next) => {
  next()
  tell(e.by, e.veiled ? "Smoke thickens the fog and stings your eyes." : "Smoke stings your eyes.")
})
