import { adjacentTo, type Entity, system } from "bellweather"
import { Entered, Location } from "bellweather/components"

// A player has visited every room they have been in, and it is on their
// map. So are the rooms adjacent to it, unless their Mappable says
// visible: false.
system("remember rooms", { on: Entered, at: Location }, (self, { thing }) => {
  const map = thing?.mapView
  if (map == null) {
    return
  }
  if (!map.visited.some(r => r.id == self.id)) {
    map.visited = [...map.visited, self]
  }
  for (const room of [self, ...adjacentTo(self).filter(visible)]) {
    if (!map.revealed.some(r => r.id == room.id)) {
      map.revealed = [...map.revealed, room]
    }
  }
})

function visible(room: Entity): boolean {
  return room.mappable?.visible !== false
}
