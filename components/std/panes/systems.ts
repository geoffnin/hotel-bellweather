import { adjacentTo, type Entity, now, query, system } from "bellweather"
import { DrawReport, DrawRoom, Entered, Hidden, Player, ReportView, Room, RoomView, World } from "bellweather/components"

// A player has visited every room they have been in, and it is on their
// map. So are the rooms adjacent to it, unless their Mappable says
// visible: false.
system("remember rooms", { on: Entered, at: Room }, (self, { thing }) => {
  if (thing != null) {
    remember(thing, self)
  }
})

function remember(player: Entity, room: Entity) {
  const map = player.mapView
  if (map == null || !room.has(Room)) {
    return
  }
  if (!map.visited.some(r => r.id == room.id)) {
    map.visited = [...map.visited, room]
  }
  for (const r of [room, ...adjacentTo(room).filter(visible)]) {
    if (!map.revealed.some(m => m.id == r.id)) {
      map.revealed = [...map.revealed, r]
    }
  }
}

function visible(room: Entity): boolean {
  return room.mappable?.visible !== false
}

// The room panel lists what is placed in the player's room and isn't
// Hidden. A system before this one can show something else, or nothing.
// A room the panel shows is a visited room, so one first seen by a light
// lit after arriving in the dark goes on the map too.
system("room view", { on: DrawRoom, at: RoomView }, self => {
  const room = self.here
  if (room != null) {
    remember(self, room)
  }
  self.roomView.title = room?.name ?? ""
  self.roomView.shown = room?.contents.filter(e => !e.has(Hidden)) ?? []
})

// The final report: the World's verdict, then figures about the game and
// the player. A system before this one can add to them or change them.
system("report view", { on: DrawReport, at: ReportView }, self => {
  const w = [...query(World)][0]?.world
  const r = self.reportView
  r.won = w?.won ?? false
  r.title = w?.outcome || (r.won ? "Victory" : "Defeat")
  r.summary = w?.ending ?? ""
  const seconds = Math.floor(Math.max(0, now() - (w?.startedMs ?? 0)) / 1000)
  r.stats = [
    `Party size   ${[...query(Player)].length}`,
    `Time   ${pad(Math.floor(seconds / 60))}:${pad(seconds % 60)}`,
    `Rooms on your map   ${self.mapView?.visited.length ?? 0}`,
    `Items carried   ${self.contents.filter(e => !e.has(Hidden)).length}`,
  ]
})

function pad(n: number): string {
  return String(n).padStart(2, "0")
}
