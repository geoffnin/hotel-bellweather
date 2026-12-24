import { component, type Entity, entity, system, tell } from "bellweather"
import { Description, Look, Room, type std_description_Test } from "bellweather/components"

// Looking shows the description, and each addition whose tests hold.
// A room's name heads it.
system("look", { on: Look, at: Description }, (self, { by }) => {
  if (self.has(Room)) {
    tell(by, [{ text: self.name, style: "room.title" }, { text: "\n" + described(self) }])
    return
  }
  tell(by, described(self))
})

// The same in std/room's systems.ts, which shows it on arriving.
function described(e: Entity): string {
  const d = e.description
  if (d == null) {
    return ""
  }
  const added = d.additions.filter(a => a.when.every(t => holds(e, t))).map(a => a.text)
  return [d.text, ...added].filter(t => t != "").join(" ")
}

function holds(self: Entity, t: std_description_Test): boolean {
  const e = t.on == "" ? self : entity(t.on)
  if (e == null) {
    return false
  }
  const has = (name: string) => {
    const c = component(name)
    return c != null && e.has(c)
  }
  return t.has.every(has) && !t.lacks.some(has) &&
    (t.in == "" || e.holder?.id == t.in) &&
    (t.notIn == "" || e.holder?.id != t.notIn) &&
    (!t.nowhere || e.holder == null)
}
