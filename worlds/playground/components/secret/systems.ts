import { adjacentTo, query, stop, system, tell } from "bellweather"
import { Description, Hidden, Lever, Look, Pull, Secret } from "bellweather/components"

// Pulling the lever reveals every Secret it owns: anything Hidden is
// shown, and anything kept off the map can be drawn.
system("pull", { on: Pull, at: Lever }, (self, { by }) => {
  if (self.lever.pulled) {
    tell(by, `${self} is already tilted back as far as it goes.`)
    return stop
  }
  self.lever.pulled = true
  const secrets = [...query(Secret).filter(s => s.secret.lever?.id == self.id)]
  for (const s of secrets) {
    if (s.has(Hidden)) {
      s.detach(Hidden)
    }
    if (s.mappable != null) {
      s.mappable.visible = true
    }
  }
  // Once everything is found, a secret exit with revealRoom puts its room
  // on the finder's map if they have been in a room adjacent to it.
  const map = by?.mapView
  if (map != null) {
    for (const s of secrets) {
      const room = s.exit?.to ?? null
      if (!s.secret.revealRoom || room == null || map.revealed.some(r => r.id == room.id)) {
        continue
      }
      if (adjacentTo(room).some(a => map.visited.some(v => v.id == a.id))) {
        map.revealed = [...map.revealed, room]
      }
    }
  }
  tell(by, `You tilt ${self}. With a click, the bookcase swings inward on a narrow stair going down.`)
  tell.here(by, `${by} tilts ${self}. With a click, the bookcase swings inward on a narrow stair going down.`, { except: by })
})

system("look-lever", { on: Look, at: [Lever, Description] }, (self, { by }) => {
  if (self.lever.pulled) {
    tell(by, `${self.description.text} It leans back on a hidden hinge.`)
    return stop
  }
})
