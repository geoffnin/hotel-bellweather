import { adjacentTo, type Entity, system } from "bellweather"
import { DrawRoom, Entered, Hidden, Room, RoomView } from "bellweather/components"

// A player has visited every room they have been in, and it is on their
// map. So are the rooms adjacent to it, unless their Mappable says
// visible: false.
system("remember rooms", { on: Entered, at: Room }, (self, { thing }) => {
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

// The room panel lists what is placed in the player's room and isn't
// Hidden. A system before this one can show something else, or nothing.
system("room view", { on: DrawRoom, at: RoomView }, self => {
  const room = self.here
  self.roomView.title = room?.name ?? ""
  self.roomView.shown = room?.contents.filter(e => !e.has(Hidden)) ?? []
})
