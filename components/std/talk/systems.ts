import { component, type Entity, entity, named, query, reach, type Run, system, tell, type With } from "bellweather"
import {
  Ask, Charm, DrawVocab, Exit, Names, Player, Press, Show, Speaker, Talk, Topics, VocabView, World,
  type std_description_Test, type std_talk_Line,
} from "bellweather/components"

type Tone = "ASK" | "CHARM" | "PRESS" | "SHOW"

// The topics the party has learned are words a player can complete, in
// the topic style, wherever they are.
system("known topics", { on: DrawVocab, at: VocabView }, self => {
  const known = query(World).next().value?.topics?.known ?? []
  const view = self.vocabView
  if (view.topics.length != known.length || view.topics.some((t, i) => t.id != known[i].id)) {
    view.topics = [...known]
  }
})

system("talk", { on: Talk, at: Player }, (self, { text }) => converse(self, text, "ASK", true))
system("ask", { on: Ask, at: Player }, (self, { text }) => converse(self, text, "ASK", false))
system("charm", { on: Charm, at: Player }, (self, { text }) => converse(self, text, "CHARM", false))
system("press", { on: Press, at: Player }, (self, { text }) => converse(self, text, "PRESS", false))

// show <thing> to <person>
system("show", { on: Show, at: Player }, (self, { text }) => {
  const [thing, who] = splitLast(text.toLowerCase(), " to ")
  if (who == "") {
    tell(self, "Show what to whom? show <thing> to <person>")
    return
  }
  const npc = speakerNamed(self, who)
  if (npc == null) {
    tell(self, "That person is not here.")
    return
  }
  const shown = reach(self).find(e => e.isIn(self) && named(e, thing))
  if (shown == null) {
    tell(self, "You aren't carrying that.")
    return
  }
  speak(self, npc, shown, "SHOW")
})

// The person is named by the first words, after an optional "to": the
// most words that name someone here. The rest is what is said.
function converse(by: Entity, text: string, tone: Tone, greet: boolean) {
  const words = text.trim().split(/\s+/)
  if (words[0]?.toLowerCase() == "to" && words.length > 1) {
    words.shift()
  }
  for (let n = Math.min(words.length, 4); n > 0; n--) {
    const npc = speakerNamed(by, words.slice(0, n).join(" "))
    if (npc == null) {
      continue
    }
    const said = words.slice(n).join(" ")
    if (greet || said.trim() == "") {
      speak(by, npc, null, tone)
      return
    }
    speak(by, npc, topicIn(by, npc, said) ?? "?", tone)
    return
  }
  tell(by, "That person is not here.")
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
  const pick = (on: string, about: string) => {
    let best = -1
    let bestScore = -1
    sp.lines.forEach((l, i) => {
      if (l.on != on || (l.topic || "") != about || !lineHolds(l, tone, sp.rapport)) {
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
    return
  }
  const line = sp.lines[i]
  const before = sp.rapport
  const times = heard(sp.heard, i)
  const text = times > 0 && line.again != "" ? line.again : line.text
  // Rapport moves the first time the party hears a line, so the same
  // compliment can't be repeated for more.
  if (times == 0 && line.rapport != 0) {
    sp.rapport = sp.rapport + line.rapport
  }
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
  const notes: string[] = []
  if (sp.rapport != before) {
    notes.push(`${speaker} ${sp.rapport > before ? "warms to you" : "cools toward you"}.`)
  }
  if (learned.length > 0) {
    notes.push(`New topic: ${learned.map(topicName).join(", ")}.`)
  }
  if (notes.length > 0) {
    tell(by, notes.join(" "), { style: "topics" })
  }
  const overheard = line.overheard || (sp.publicReplies ? text : "")
  if (overheard != "") {
    const runs = topicRuns(overheard, by, learned)
    tell.here(by, line.overheard == "" ? [{ text: `${speaker}: ` }, ...runs] : runs, { except: by, style: "npc" })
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
  return (w.rapportAtLeast != null ? 1 : 0) + (w.rapportAtMost != null ? 1 : 0) + (w.tones.length > 0 ? 1 : 0) + w.holds.length
}

function lineHolds(l: std_talk_Line, tone: Tone, rapport: number): boolean {
  const w = l.when
  if (w == null) {
    return true
  }
  return (w.rapportAtLeast == null || rapport >= w.rapportAtLeast) &&
    (w.rapportAtMost == null || rapport <= w.rapportAtMost) &&
    (w.tones.length == 0 || w.tones.includes(tone)) &&
    w.holds.every(t => holds(null, t))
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
  const padded = ` ${t} `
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

function capital(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1)
}

function splitLast(s: string, sep: string): [string, string] {
  const i = s.lastIndexOf(sep)
  return i < 0 ? [s, ""] : [s.slice(0, i).trim(), s.slice(i + sep.length).trim()]
}
