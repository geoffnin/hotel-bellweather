import { system, tell } from "bellweather"
import { FloorPlan, Read } from "bellweather/components"

// Each room on the plan is revealed on the reader's map, unvisited.
// Nobody else's map changes.
system("read-plan", { on: Read, at: FloorPlan }, (self, { by }) => {
  tell(by, self.floorPlan.reading)
  tell.here(by, `${by} studies ${self}.`, { except: by })
  const map = by?.mapView
  if (map == null) {
    return
  }
  for (const room of self.floorPlan.rooms) {
    if (!map.revealed.some(r => r.id == room.id)) {
      map.revealed = [...map.revealed, room]
    }
  }
})
