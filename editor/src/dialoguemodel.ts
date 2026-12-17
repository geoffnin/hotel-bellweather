// What the Dialogue workspace works out from a dialogue file: each
// question's keywords, and which of the NPC's lines mention them. A player
// learns what to ask from the words an NPC uses, so a question no line
// mentions can only be found by guessing.
import type { EntityRow, Json } from "./api";
import { get } from "./model";

/** Words too common to hint at anything. */
const common = new Set(
  ("a an the and or but if of to in on at by for with from about into over under this that these those it its is are was were be been am do does did " +
    "have has had can could would should will shall may might must i me my you your we our they them their he she him her his what who whom whose " +
    "where when why how which there here any some anything something tell know say said please just still now then not no yes get got go going " +
    "want need like find ok okay hello hi hey thanks thank").split(" "),
);

/** The keyword a word counts as: lowercase, a plural s dropped. */
export function stem(word: string): string {
  const w = word.toLowerCase().replace(/'s$/, "");
  return w.length > 3 && w.endsWith("s") && !w.endsWith("ss") ? w.slice(0, -1) : w;
}

/** The words of a text worth matching. */
function words(text: string): string[] {
  return (text.toLowerCase().match(/[a-z][a-z']*/g) ?? []).filter((w) => w.length > 2 && !common.has(w));
}

const text = (v: unknown) => String(get(v, "value") ?? "");

export interface Question {
  index: number;
  id: string;
  label: string;
  reply: string;
  keywords: string[];
}

/** The questions of a dialogue, with the keywords their phrasings and label
 * use. Patterns are read as words: (a|b) gives both, [x] and * are dropped
 * as brackets and wildcards. */
export function questions(d: Json): Question[] {
  const qs = (d.questions as Json[] | undefined) ?? [];
  return qs.map((q, index) => {
    const id = String(q.id ?? "");
    const label = text(q.label);
    const phrasings = ((q.phrasings as unknown[]) ?? []).map(text);
    const keys = new Set<string>();
    for (const t of [...phrasings, label]) for (const w of words(t)) keys.add(stem(w));
    return { index, id, label: label || id, reply: text(q.reply), keywords: [...keys] };
  });
}

/** One line the NPC says: the greeting, the fallback, or a reply. */
export interface Line {
  /** "greeting", "fallback", or the question id it answers. */
  from: string;
  text: string;
}

export function lines(d: Json): Line[] {
  const out: Line[] = [];
  if (text(d.greeting)) out.push({ from: "greeting", text: text(d.greeting) });
  if (text(d.fallback)) out.push({ from: "fallback", text: text(d.fallback) });
  for (const q of (d.questions as Json[] | undefined) ?? []) {
    const id = String(q.id ?? "");
    if (text(q.reply)) out.push({ from: id, text: text(q.reply) });
    const v = text(get(q, "variant", "reply"));
    if (v) out.push({ from: id, text: v });
  }
  return out;
}

/** A piece of a line: plain text, or a word that hints at questions. */
export interface Span {
  text: string;
  hints?: string[];
}

/** Splits a line into plain text and the words in it that are another
 * question's keywords. A reply mentioning its own question's words is not
 * a hint: the player already asked it. */
export function spans(line: string, qs: Question[], own = ""): Span[] {
  const out: Span[] = [];
  let at = 0;
  for (const m of line.matchAll(/[A-Za-z][A-Za-z']*/g)) {
    const w = m[0].toLowerCase();
    if (w.length <= 2 || common.has(w)) continue;
    const k = stem(w);
    const hints = qs.filter((q) => q.id !== own && q.keywords.includes(k)).map((q) => q.id);
    if (!hints.length) continue;
    if (m.index > at) out.push({ text: line.slice(at, m.index) });
    out.push({ text: m[0], hints });
    at = m.index + m[0].length;
  }
  if (at < line.length) out.push({ text: line.slice(at) });
  return out;
}

/** For each question, the lines that hint at it: "greeting", "fallback" or
 * the ids of the questions whose replies mention one of its keywords. */
export function hintedBy(d: Json): Map<string, string[]> {
  const qs = questions(d);
  const out = new Map<string, string[]>(qs.map((q) => [q.id, []]));
  for (const l of lines(d)) {
    for (const s of spans(l.text, qs, l.from)) {
      for (const id of s.hints ?? []) {
        const list = out.get(id)!;
        if (!list.includes(l.from)) list.push(l.from);
      }
    }
  }
  return out;
}

/** The NPCs whose Speech uses a dialogue file. */
export function speakers(rows: EntityRow[], file: string): EntityRow[] {
  return rows.filter((r) => get(r.entity, "speech", "dialogue") === file);
}

/** How many entries a list field of a question has. */
export function count(q: Json | undefined, field: string): number {
  return ((q?.[field] as unknown[]) ?? []).length;
}
