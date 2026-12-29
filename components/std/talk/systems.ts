import { component, type Entity, entity, named, query, raise, reach, type Run, system, tell, type With } from "bellweather"
import {
  Exit, Names, Player, Say, Show, Speaker, StateMachine, Talk, Topics, Transition, World,
  type std_description_Test, type std_talk_Line,
} from "bellweather/components"

type Tone = "ASK" | "SHOW"

// talk <person>: a greeting.
system("talk", { on: Talk, at: Player }, (self, { text }) => {
  const to = addressed(self, text)
  if (to == null) {
    tell(self, "That person is not here.")
    return
  }
  tell.here(self, `${self} turns to ${definite(to.npc.name)}.`, { except: self })
  speak(self, to.npc, null, "ASK")
})

// say [to] <person> <words>, and ask, tell and discuss, which mean the
// same: said aloud to the person, who answers. Said to no one here, it is
// said to the room (std/player's say, next in the chain).
system("say to", { on: Say, at: Player }, (self, { text }, next) => {
  const to = addressed(self, text)
  if (to == null) {
    return next()
  }
  const name = definite(to.npc.name)
  const about = to.said.match(/^about\s+(.+)$/i)
  if (to.said == "") {
    tell(self, `You turn to ${name}.`)
    tell.here(self, `${self} turns to ${name}.`, { except: self })
    speak(self, to.npc, null, "ASK")
    return
  }
  // In the speaker's voice, as std/player's say is.
  const voice = `speaker.${self.getComponent(Player)?.seat ?? 0}`
  const [you, they] = about != null
    ? [` ask ${name} about ${about[1]}.`, ` asks ${name} about ${about[1]}.`]
    : [` say to ${name}, "${to.said}"`, ` says to ${name}, "${to.said}"`]
  tell(self, [{ text: "You", style: `${voice}.name` }, { text: you }], { style: voice })
  tell.here(self, [{ text: `${self}`, style: `${voice}.name` }, { text: they }], { except: self, style: voice })
  speak(self, to.npc, topicIn(self, to.npc, to.said) ?? "?", "ASK")
})

// show <thing> to <person>, or show <person> <thing>.
system("show", { on: Show, at: Player }, (self, { text }) => {
  let [thing, who] = splitLast(text.toLowerCase(), " to ")
  let npc = who == "" ? null : speakerNamed(self, who)
  if (npc == null) {
    const to = addressed(self, text)
    if (to != null && to.said != "") {
      npc = to.npc
      thing = to.said.toLowerCase()
    }
  }
  if (npc == null) {
    tell(self, who == "" ? "Show what to whom? show <thing> to <person>" : "That person is not here.")
    return
  }
  const shown = reach(self).find(e => e.isIn(self) && named(e, thing))
  if (shown == null) {
    tell(self, "You aren't carrying that.")
    return
  }
  tell(self, `You show ${definite(npc.name)} ${definite(shown.name)}.`)
  tell.here(self, `${self} shows ${definite(npc.name)} ${definite(shown.name)}.`, { except: self })
  speak(self, npc, shown, "SHOW")
})

// The person a line is said to, named by its first words after an optional
// "to" (the most words that name someone here), or failing that by its
// last words after "with" or "to": "discuss the manager with alder", "say
// hello to alder". said is the rest, as "about ..." after "with".
function addressed(by: Entity, text: string): { npc: With<"speaker">, said: string } | null {
  const words = text.trim().split(/\s+/)
  if (words[0]?.toLowerCase() == "to" && words.length > 1) {
    words.shift()
  }
  for (let n = Math.min(words.length, 4); n > 0; n--) {
    const npc = speakerNamed(by, words.slice(0, n).join(" "))
    if (npc != null) {
      return { npc, said: words.slice(n).join(" ").trim() }
    }
  }
  for (const sep of [" with ", " to "]) {
    const [said, who] = splitLast(text, sep)
    const npc = who == "" ? null : speakerNamed(by, who.toLowerCase())
    if (npc != null && said != "") {
      return { npc, said: sep == " to " || /^about /i.test(said) ? said : `about ${said}` }
    }
  }
  return null
}

// A speaker in reach called phrase, or whose name ends with it: "alder"
// for "Mr. Alder".
function speakerNamed(by: Entity, phrase: string): With<"speaker"> | null {
  const p = bare(phrase)
  const speakers = reach(by).filter(e => e.has(Speaker)) as With<"speaker">[]
  return speakers.find(e => named(e, p)) ?? speakers.find(e => wordsOf(e).some(w => w.endsWith(" " + p))) ?? null
}

// What a person says to a player about a topic (null for a greeting, "?"
// for one they can't take up). Of the lines that hold, the most specific
// wins; then the one heard least; then the first.
function speak(by: Entity, npc: With<"speaker">, topic: Entity | "?" | null, tone: Tone) {
  const sp = npc.speaker
  const state = stateOf(npc)
  const pick = (on: string, about: string) => {
    let best = -1
    let bestScore = -1
    sp.lines.forEach((l, i) => {
      if (l.on != on || (l.topic || "") != about || !lineHolds(l, tone, state)) {
        return
      }
      const s = score(l)
      if (s > bestScore || s == bestScore && heard(sp.heard, i) < heard(sp.heard, best)) {
        best = i
        bestScore = s
      }
    })
    return best
  }
  let i: number
  if (topic == null) {
    i = pick("GREETING", "")
  } else {
    i = topic == "?" ? -1 : pick("TOPIC", topic.id)
    if (i < 0) {
      i = pick("ANYTHING", "")
    }
  }
  if (i < 0) {
    tell(by, `${capital(npc.name)} has nothing to say.`)
    tell.here(by, `${capital(npc.name)} has nothing to say.`, { except: by })
    return
  }
  const line = sp.lines[i]
  const times = heard(sp.heard, i)
  const text = times > 0 && line.again != "" ? line.again : line.text
  const counts = [...sp.heard]
  while (counts.length <= i) {
    counts.push(0)
  }
  counts[i]++
  sp.heard = counts
  // The speaker speaks under the name they had when they began.
  const speaker = capital(npc.name)
  if (line.introduces && npc.names?.revealed && npc.names.revealed != npc.names.name) {
    npc.names.aliases = [...npc.names.aliases, npc.names.name]
    npc.names.name = npc.names.revealed
  }
  const learned: Entity[] = []
  tell(by, [{ text: `${speaker}: ` }, ...topicRuns(text, by, learned)], { style: "npc" })
  const heardOf = line.names.map(id => reveal(entity(id), world())).filter(s => s != "")
  const notes: string[] = []
  if (learned.length > 0) {
    notes.push(`New topic: ${learned.map(topicName).join(", ")}.`)
  }
  if (heardOf.length > 0) {
    notes.push(`New name: ${heardOf.join(", ")}.`)
  }
  if (notes.length > 0) {
    tell(by, notes.join(" "), { style: "topics" })
  }
  // The others in the room hear the reply, or the line's overheard.
  const runs = topicRuns(line.overheard || text, by, learned)
  tell.here(by, line.overheard == "" ? [{ text: `${speaker}: ` }, ...runs] : runs, { except: by, style: "npc" })
  if (line.then != "") {
    raise(Transition, npc, { machine: "", trigger: line.then })
  }
}

function heard(counts: readonly number[], i: number): number {
  return i < 0 ? Infinity : counts[i] ?? 0
}

function score(l: std_talk_Line): number {
  const w = l.when
  if (w == null) {
    return 0
  }
  return (w.state != "" ? 1 : 0) + (w.tones.length > 0 ? 1 : 0) + w.holds.length
}

function lineHolds(l: std_talk_Line, tone: Tone, state: string): boolean {
  const w = l.when
  if (w == null) {
    return true
  }
  return (w.state == "" || w.state == state) &&
    (w.tones.length == 0 || w.tones.includes(tone)) &&
    w.holds.every(t => holds(null, t))
}

// The party learns what someone is called from another person's line: the
// revealed name becomes an alias, and they become a known topic. Returns
// "Mr. Voss (the manager)" for the note, or "" when nothing is new.
function reveal(e: Entity | null, w: Entity | null): string {
  const n = e?.names
  if (e == null || n == null || n.revealed == "") {
    return ""
  }
  // A topic even when the name was known already.
  if (w != null) {
    if (!w.has(Topics)) {
      w.attach(Topics)
    }
    if (!w.topics!.known.some(k => k.id == e.id)) {
      w.topics!.known = [...w.topics!.known, e]
    }
  }
  const known = [n.name, ...n.aliases].map(s => s.toLowerCase())
  if (known.includes(n.revealed.toLowerCase())) {
    return ""
  }
  n.aliases = [...n.aliases, n.revealed]
  return `${n.revealed} (${n.name})`
}

function world(): Entity | null {
  return query(World).next().value ?? null
}

// The state of the speaker's StateMachine with no name, or "" without one.
function stateOf(npc: Entity): string {
  const m = npc.getComponents(StateMachine).find(m => m.name == "")
  return m == null ? "" : m.current || m.states[0]?.name || ""
}

// As in std/description's systems.ts.
function holds(self: Entity | null, t: std_description_Test): boolean {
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

// The line's text in runs, each {id} as its entity's name in the topic
// style, or the asker's name for {asker}. Topics new to the party are
// learned, and added to learned.
function topicRuns(text: string, asker: Entity, learned: Entity[]): Run[] {
  const runs: Run[] = []
  const world = query(World).next().value ?? null
  let at = 0
  for (const m of text.matchAll(/\{([a-z][a-z0-9_-]*)\}/g)) {
    if (m.index > at) {
      runs.push({ text: text.slice(at, m.index) })
    }
    at = m.index + m[0].length
    if (m[1] == "asker") {
      runs.push({ text: asker.name })
      continue
    }
    const e = entity(m[1])
    if (e == null) {
      runs.push({ text: m[1] })
      continue
    }
    runs.push({ text: topicName(e), style: "topic" })
    if (world != null) {
      if (!world.has(Topics)) {
        world.attach(Topics)
      }
      if (!world.topics!.known.some(k => k.id == e.id)) {
        world.topics!.known = [...world.topics!.known, e]
        learned.push(e)
      }
    }
  }
  if (at < text.length) {
    runs.push({ text: text.slice(at) })
  }
  return runs
}

// A name as it reads mid-sentence, after the line's own article: "the
// {key}" reads "the brass key", and a room or zone whose name is a title,
// such as "the Lounge", reads "lounge"; "the Penny Cinema" keeps its
// capitals.
function topicName(e: Entity): string {
  const name = bare(e.name)
  if (e.location == null || e.has(Exit)) {
    return name
  }
  const words = name.split(" ")
  if (words.slice(1).some(w => w != w.toLowerCase())) {
    return name
  }
  return name.charAt(0).toLowerCase() + name.slice(1)
}

// The topic a player means: of the entities the party can bring up, the
// one whose id or name is the whole phrase (id first, then a name, then
// the end of a name), or failing that the longest name inside the phrase
// ("where's the key?"), a name's last word counting too, or failing that
// the person themselves when asked "who are you".
function topicIn(by: Entity, npc: With<"speaker">, said: string): Entity | null {
  const t = bare(said.toLowerCase().replace(/^[\s?!.]+|[\s?!.]+$/g, "").replace(/^about\s+/, ""))
  if (t == "") {
    return null
  }
  const can = candidates(by, npc)
  let best: Entity | null = null
  let rank = 0
  for (const e of can) {
    const r = e.id == t ? 3 : wordsOf(e).includes(t) ? 2 : wordsOf(e).some(w => w.endsWith(" " + t)) ? 1 : 0
    if (r > rank) {
      best = e
      rank = r
    }
  }
  if (best != null) {
    return best
  }
  const padded = ` ${t.replace(/[,.?!;:]+/g, " ").replace(/\s+/g, " ")} `
  let length = 0
  for (const e of can) {
    for (const w of wordsOf(e)) {
      const parts = w.split(" ")
      const names = parts.length > 1 && parts[parts.length - 1].length > 2 ? [w, parts[parts.length - 1]] : [w]
      for (const n of names) {
        if (n.length > length && padded.includes(` ${n} `)) {
          best = e
          length = n.length
        }
      }
    }
  }
  if (best != null) {
    return best
  }
  if (t == "you" || ["who are you", "your name", "yourself"].some(a => padded.includes(` ${a} `))) {
    return npc
  }
  return null
}

// What the party can bring up: topics it has learned, what is in reach
// (but not exits), rooms this player has visited, and what this person
// has lines about. Sorted by id, so ties go the same way every time.
function candidates(by: Entity, npc: With<"speaker">): Entity[] {
  const out = new Map<string, Entity>()
  const add = (e: Entity | null) => {
    if (e != null && e.has(Names) && !e.has(Exit)) {
      out.set(e.id, e)
    }
  }
  const world = query(World).next().value ?? null
  world?.topics?.known.forEach(add)
  reach(by).forEach(add)
  by.mapView?.visited.forEach(add)
  for (const l of npc.speaker.lines) {
    if (l.topic != "") {
      add(entity(l.topic))
    }
  }
  return [...out.values()].sort((a, b) => a.id < b.id ? -1 : a.id > b.id ? 1 : 0)
}

// The names a player can call an entity by, lower case, with and without
// a leading article.
function wordsOf(e: Entity): string[] {
  const out: string[] = []
  for (const n of [e.names?.name ?? "", ...(e.names?.aliases ?? [])]) {
    const s = n.toLowerCase()
    if (s != "" && !out.includes(s)) {
      out.push(s)
      const b = bare(s)
      if (b != s && !out.includes(b)) {
        out.push(b)
      }
    }
  }
  return out
}

function bare(s: string): string {
  return s.trim().replace(/\s+/g, " ").replace(/^(the|a|an) /, "")
}

// "a clerk" as "the clerk", once the player has named them.
function definite(s: string): string {
  return s.replace(/^(a|an) /i, "the ")
}

function capital(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1)
}

function splitLast(s: string, sep: string): [string, string] {
  const i = s.lastIndexOf(sep)
  return i < 0 ? [s, ""] : [s.slice(0, i).trim(), s.slice(i + sep.length).trim()]
}
