// Topic dialogue as the editor sees it: lines laid out by topic and rapport
// band, which line wins in a situation (the same rule as the game's
// world.Speech.Pick), and how a party can come to know each topic.
import type { Json } from "./api";
import { get } from "./model";

export const GREETING = "LINE_ON_GREETING";
export const ANYTHING = "LINE_ON_ANYTHING";
export const TONES = ["TONE_ASK", "TONE_CHARM", "TONE_PRESS", "TONE_SHOW"];

export interface Line {
  index: number;
  /** "" for a topic reply, else GREETING or ANYTHING. */
  on: string;
  topic: string;
  text: string;
  again: string;
  atLeast?: number;
  atMost?: number;
  flags: string[];
  notFlags: string[];
  tones: string[];
  rapport: number;
  sets: string;
  /** How specific the line is: one per condition. */
  score: number;
}

const text = (v: unknown) => String(get(v, "value") ?? "");
const num = (v: unknown) => (v === undefined || v === null ? undefined : Number(v));

export function lines(d: Json): Line[] {
  return ((d.lines as Json[] | undefined) ?? []).map((l, index) => {
    const w = (l.when as Json | undefined) ?? {};
    const on = String(l.on ?? "");
    const line: Line = {
      index,
      on: on === "LINE_ON_UNSPECIFIED" ? "" : on,
      topic: String(l.topic ?? ""),
      text: text(l.text),
      again: text(l.again),
      atLeast: num(w.rapport_at_least),
      atMost: num(w.rapport_at_most),
      flags: (w.flags as string[]) ?? [],
      notFlags: (w.not_flags as string[]) ?? [],
      tones: (w.tones as string[]) ?? [],
      rapport: Number(l.rapport ?? 0),
      sets: String(l.sets ?? ""),
      score: 0,
    };
    line.score = (line.atLeast !== undefined ? 1 : 0) + (line.atMost !== undefined ? 1 : 0) + line.flags.length + line.notFlags.length + (line.tones.length ? 1 : 0);
    return line;
  });
}

/** Whether a line can be said in a situation. */
export function holds(l: Line, tone: string, rapport: number, flags: Set<string>): boolean {
  if (l.atLeast !== undefined && rapport < l.atLeast) return false;
  if (l.atMost !== undefined && rapport > l.atMost) return false;
  if (l.flags.some((f) => !flags.has(f)) || l.notFlags.some((f) => flags.has(f))) return false;
  return !l.tones.length || l.tones.includes(tone);
}

/** The line the NPC says: the most specific that holds, then the first.
 * topic "" is a greeting; a topic with no line that holds falls back to
 * anything. The game also prefers lines the party has heard least. */
export function pick(ls: Line[], topic: string, tone: string, rapport: number, flags: Set<string>): Line | undefined {
  const best = (on: string, t: string) => {
    let out: Line | undefined;
    for (const l of ls) if (l.on === on && l.topic === t && holds(l, tone, rapport, flags) && (!out || l.score > out.score)) out = l;
    return out;
  };
  if (!topic) return best(GREETING, "");
  return best("", topic) ?? best(ANYTHING, "");
}

export interface Band {
  name: string;
  min: number;
  max: number;
  /** The rapport the grid uses to stand for the band. */
  at: number;
}

export const BANDS: Band[] = [
  { name: "Cold", min: -Infinity, max: -1, at: -1 },
  { name: "Neutral", min: 0, max: 1, at: 0 },
  { name: "Warm", min: 2, max: 3, at: 2 },
  { name: "Trusted", min: 4, max: Infinity, at: 4 },
];

export function bandLabel(b: Band): string {
  if (b.min === -Infinity) return `rapport ≤ ${b.max}`;
  if (b.max === Infinity) return `${b.min}+`;
  return `${b.min} – ${b.max}`;
}

/** A row of the grid: the greeting, a topic, or anything. */
export interface Row {
  key: string;
  on: string;
  topic: string;
}

export function rows(ls: Line[]): Row[] {
  const out: Row[] = [{ key: GREETING, on: GREETING, topic: "" }];
  for (const l of ls) if (!l.on && !out.some((r) => r.topic === l.topic)) out.push({ key: `t:${l.topic}`, on: "", topic: l.topic });
  out.push({ key: ANYTHING, on: ANYTHING, topic: "" });
  return out;
}

export type Cell =
  /** Lines written for this band: their rapport bounds overlap it. */
  | { kind: "own"; lines: Line[] }
  /** No line is aimed at this band; lines with no rapport bounds apply. */
  | { kind: "shared"; lines: Line[] }
  /** Nothing in the row can be said here: the NPC falls back to anything. */
  | { kind: "gap" };

/** What a row holds in a band. */
export function cell(ls: Line[], row: Row, band: Band): Cell {
  const mine = ls.filter((l) => l.on === row.on && l.topic === row.topic);
  const banded = mine.filter((l) => (l.atLeast !== undefined || l.atMost !== undefined) && (l.atLeast ?? -Infinity) <= band.max && (l.atMost ?? Infinity) >= band.min);
  if (banded.length) return { kind: "own", lines: banded };
  const open = mine.filter((l) => l.atLeast === undefined && l.atMost === undefined);
  if (open.length) return { kind: band.name === "Neutral" ? "own" : "shared", lines: open };
  return { kind: "gap" };
}

/** Topic marks ({id}) in a text. */
export function mentions(t: string): string[] {
  return [...t.matchAll(/\{([a-z][a-z0-9_-]*)\}/g)].map((m) => m[1]).filter((id) => id !== "asker");
}

/** How the party first hears of each topic: the line ("greeting" or a
 * topic id) that mentions it on the shortest path from the greeting.
 * Topics with lines that nothing mentions map to "". */
export function reach(ls: Line[]): Map<string, string> {
  const out = new Map<string, string>();
  const queue: [string, Line[]][] = [["greeting", ls.filter((l) => l.on === GREETING || l.on === ANYTHING)]];
  const seen = new Set<string>();
  while (queue.length) {
    const [from, said] = queue.shift()!;
    for (const l of said) {
      for (const id of mentions(l.text + " " + l.again)) {
        if (out.has(id)) continue;
        out.set(id, from === "greeting" ? (l.on === GREETING ? "greeting" : "anything") : from);
        if (!seen.has(id)) {
          seen.add(id);
          queue.push([id, ls.filter((x) => !x.on && x.topic === id)]);
        }
      }
    }
  }
  for (const l of ls) if (!l.on && !out.has(l.topic)) out.set(l.topic, "");
  return out;
}

/** The conditions of a line in words, for chips. */
export function conditions(l: Line): string[] {
  const out: string[] = [];
  if (l.atLeast !== undefined && l.atMost !== undefined) out.push(`rapport ${l.atLeast}–${l.atMost}`);
  else if (l.atLeast !== undefined) out.push(`rapport ≥ ${l.atLeast}`);
  else if (l.atMost !== undefined) out.push(`rapport ≤ ${l.atMost}`);
  for (const f of l.flags) out.push(f);
  for (const f of l.notFlags) out.push(`not ${f}`);
  if (l.tones.length) out.push(l.tones.map((t) => t.replace("TONE_", "").toLowerCase()).join("/"));
  return out;
}

/** The flags a file's lines test or set. */
export function flagsUsed(ls: Line[]): string[] {
  const out = new Set<string>();
  for (const l of ls) for (const f of [...l.flags, ...l.notFlags, l.sets]) if (f) out.add(f);
  return [...out].sort();
}

const bareName = (n: string) => n.toLowerCase().trim().replace(/^(the|a|an) /, "").trim();

/** What players can type to bring a topic up, as the game hears names:
 * its id, its names (the first one, the one it is introduced by) and
 * aliases without an article, and the last word of a longer name ("key"
 * for "brass key"). */
export function sayWords(id: string, e: Json | undefined): string[] {
  const out: string[] = [id];
  const names = [get(e, "name", "value"), get(e, "introduction", "name", "value"), ...((get(e, "aliases", "words") as string[] | undefined) ?? [])]
    .filter((n): n is string => typeof n === "string" && n.trim() !== "")
    .map(bareName);
  for (const n of names) {
    if (!out.includes(n)) out.push(n);
    const words = n.split(/\s+/);
    const last = words[words.length - 1];
    if (words.length > 1 && last.length > 2 && !out.includes(last)) out.push(last);
  }
  return out;
}
