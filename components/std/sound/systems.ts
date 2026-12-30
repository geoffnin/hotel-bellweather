import { adjacentTo, component, type Entity, entity, play, query, system } from "bellweather"
import * as all from "bellweather/components"
import {
  Ambient, Attached, Detached, Entered, Joined, Left, Location, Moved, Player, Sound, World,
  type std_description_Test,
} from "bellweather/components"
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

// Ambient: a loop for everyone in a room while its tests hold. Its
// playing field is what the room hears now; sync brings it in line with
// the tests, and starts or stops the sound for the players there.

type AmbientData = NonNullable<Entity["ambient"]>

function players(room: Entity | null): Entity[] {
  return room?.contents.filter(p => p.has(Player)) ?? []
}

function active(self: Entity, a: AmbientData): boolean {
  return a.when.every(t => holds(self, t))
}

function stale(self: Entity): boolean {
  return self.getComponents(Ambient).some(a => active(self, a) != a.playing)
}

function sync(self: Entity) {
  for (const a of self.getComponents(Ambient)) {
    const on = active(self, a)
    if (on == a.playing) {
      continue
    }
    a.playing = on
    for (const p of players(self.here)) {
      play(p, a.play, on ? { volumeDb: a.volumeDb, loop: true } : { volumeDb: a.volumeDb, stop: true })
    }
  }
}

// The ambients a room's players hear: on the room or anything in it.
function around(room: Entity): Entity[] {
  return [...query(Ambient)].filter(e => e.here?.id == room.id)
}

// Anything attached, detached or moved may change a test. Only the
// entities whose tests changed run.
system("ambient", { on: Attached, for: Ambient, where: self => stale(self) }, self => sync(self))
system("ambient", { on: Detached, for: Ambient, where: self => stale(self) }, self => sync(self))
system("ambient", { on: Moved, for: Ambient, where: self => stale(self) }, self => sync(self))

// An ambient carried to another room goes with it: the room it left stops
// hearing it, the room it reached starts.
system("carry ambient", { on: Moved, at: Ambient }, (self, { was, to }) => {
  const from = was?.here ?? null
  const into = to?.here ?? null
  if (from?.id == into?.id) {
    return
  }
  for (const a of self.getComponents(Ambient)) {
    if (!a.playing) {
      continue
    }
    for (const p of players(from)) {
      play(p, a.play, { volumeDb: a.volumeDb, stop: true })
    }
    for (const p of players(into)) {
      play(p, a.play, { volumeDb: a.volumeDb, loop: true })
    }
  }
})

// Before a player's first move, every ambient's playing matches its
// tests, so walking into the entry plays each sound for them once.
system("ambient", { on: Joined, at: World }, () => {
  for (const e of query(Ambient)) {
    sync(e)
  }
})

// A player walking in hears what plays there. sync first, in case nothing
// has checked the tests since the game began: what it starts, it starts
// for the newcomer too.
system("ambient", { on: Entered, at: Location, where: (_self, { thing }) => thing?.has(Player) ?? false }, (self, { thing }) => {
  for (const e of around(self)) {
    const before = e.getComponents(Ambient).map(a => a.playing)
    sync(e)
    for (const [i, a] of e.getComponents(Ambient).entries()) {
      if (a.playing && before[i]) {
        play(thing, a.play, { volumeDb: a.volumeDb, loop: true })
      }
    }
  }
})

system("ambient", { on: Left, at: Location, where: (_self, { thing }) => thing?.has(Player) ?? false }, (self, { thing }) => {
  for (const e of around(self)) {
    for (const a of e.getComponents(Ambient)) {
      if (a.playing) {
        play(thing, a.play, { volumeDb: a.volumeDb, stop: true })
      }
    }
  }
})

// As in std/description's systems.ts.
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
