import { adjacentTo, component, type Entity, play, system } from "bellweather"
import * as all from "bellweather/components"
import { Player, Sound } from "bellweather/components"
import { chance } from "bellweather/rng"

type SoundData = NonNullable<Entity["sound"]>

// A Sound names its signal in data, so a "sound" system stands on every
// signal there is, and runs only where the entity has a Sound for it.
// A system ahead of it that ends the chain, such as a dark room on
// entered, would silence it, so std/chains.textproto puts it first where
// that matters.
for (const s of Object.values(all)) {
  if (s.kind != "signal") {
    continue
  }
  const name = s.name
  system("sound", {
    on: s,
    at: Sound,
    where: self => self.getComponents(Sound).some(d => d.on == name || d.loop && d.until == name),
  }, (self, e) => {
    const args = e as unknown as Record<string, unknown>
    for (const d of self.getComponents(Sound)) {
      if (d.on == name && (d.oneIn <= 1 || chance(1 / d.oneIn))) {
        cue(self, d, args, false)
      }
      if (d.loop && d.until == name) {
        cue(self, d, args, true)
      }
    }
  })
}

function cue(self: Entity, d: SoundData, args: Record<string, unknown>, stop: boolean) {
  const about = d.about ? args[d.about] : self
  if (about == null || typeof about != "object" || !("has" in about)) {
    return
  }
  const subject = about as Entity
  for (const n of d.needs) {
    const c = component(n)
    if (c == null) {
      throw new Error(`${self}'s sound ${d.play} needs ${n}, which is no component`)
    }
    if (!subject.has(c)) {
      return
    }
  }
  for (const [player, db] of hearers(subject, d)) {
    play(player, d.play, { volumeDb: d.volumeDb + db, loop: d.loop && !stop, stop })
  }
}

// The players who hear it, each with how much quieter it is for them.
function hearers(subject: Entity, d: SoundData): [Entity, number][] {
  if (d.to == "ABOUT") {
    return subject.has(Player) ? [[subject, 0]] : []
  }
  const out: [Entity, number][] = []
  const start = subject.here
  if (start == null) {
    return out
  }
  const seen = new Set<string>([start.id])
  let ring = [start]
  for (let away = 0; ring.length > 0 && away <= Math.max(0, d.within); away++) {
    const next: Entity[] = []
    for (const room of ring) {
      for (const p of room.contents) {
        if (p.has(Player)) {
          out.push([p, -6 * away])
        }
      }
      for (const r of adjacentTo(room)) {
        if (!seen.has(r.id)) {
          seen.add(r.id)
          next.push(r)
        }
      }
    }
    ring = next
  }
  return out
}
