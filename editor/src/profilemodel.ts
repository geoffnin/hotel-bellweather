// A character's profile and tone matrix (Profile in world.proto). The
// matrix has one to four tone axes of five steps each, -2 to 2, so a topic
// has up to 625 points. The page shows it as 5×5 views: two axes across
// and down, the others held at one step, with small overviews of every
// pair of axes beside it.
import type { Entity, Json } from "./api";

export interface Axis {
  id: string;
  low: string;
  high: string;
  /** For a line axis, the step its lines sit at before mood and the
   * player push them; for a mood dial, the step it starts at and drifts
   * back to. */
  rest: number;
}

/** A mood dial: an axis of the character's mood. A fixed one never moves. */
export interface Mood extends Axis {
  fixed: boolean;
}

/** Pushes a line axis by a mood dial, or by the player's tone on a line
 * axis. Weight -2 to 2: 2 follows the source step for step. */
export interface Influence {
  axis: string;
  mood: string;
  player: string;
  weight: number;
}

export interface Text {
  value: string;
  provenance?: { origin?: string; author?: string; reviewed?: boolean; changed_at?: string; human_original?: string };
}

export interface Sample {
  /** Its index in the profile's samples. */
  index: number;
  on: string;
  topic: string;
  at: number[];
  line?: Text;
  instruction?: Text;
  variants: number;
  drafts: Text[];
  anchor: boolean;
  fit: number;
}

export interface Asks {
  topic: string;
  /** What players say about the topic. */
  says: Text[];
  /** Counter-examples: lines with the topic's words that aren't about it. */
  not: Text[];
}

export interface Profile {
  axes: Axis[];
  moods: Mood[];
  influences: Influence[];
  samples: Sample[];
  asks: Asks[];
  threshold: number;
  thresholdModel: string;
  /** Lines about none of the character's topics. */
  offTopic: Text[];
  /** How far the best topic must lead before the character stops asking
   * which was meant; 0 means the matcher's default. */
  margin: number;
}

/** The matcher's margin when a profile sets none. */
export const defaultMargin = 0.03;

export const steps = [-2, -1, 0, 1, 2];

/** Below this fit, an AI-written line is put to the author. */
export const unsureBelow = 0.5;

/** One block of a profile sheet, for reading it rendered. */
export type SheetBlock = { kind: "heading"; text: string } | { kind: "hint"; text: string } | { kind: "para"; text: string };

/** Splits a profile sheet into headings, the template's hints (HTML
 * comments) and paragraphs. Only what the template uses is understood;
 * anything else reads as a paragraph. */
export function sheetBlocks(md: string): SheetBlock[] {
  const out: SheetBlock[] = [];
  const rest = md.replace(/<!--([\s\S]*?)-->/g, (_, hint: string) => `\n\u0000${hint.trim()}\n`);
  let para: string[] = [];
  const flush = () => {
    if (para.length) out.push({ kind: "para", text: para.join(" ") });
    para = [];
  };
  for (const raw of rest.split("\n")) {
    const line = raw.trim();
    if (line.startsWith("\u0000")) {
      flush();
      out.push({ kind: "hint", text: line.slice(1) });
    } else if (/^#{1,6} /.test(line)) {
      flush();
      out.push({ kind: "heading", text: line.replace(/^#+ /, "") });
    } else if (!line) flush();
    else para.push(line);
  }
  flush();
  return out;
}

/** Line axes and mood dials to pick from. Authors can add their own. */
export const axisSuggestions: Axis[] = [
  { id: "composure", low: "panicked", high: "calm", rest: 0 },
  { id: "formality", low: "casual", high: "formal", rest: 0 },
  { id: "warmth", low: "annoyed", high: "friendly", rest: 0 },
  { id: "politeness", low: "rude", high: "polite", rest: 0 },
  { id: "openness", low: "evasive", high: "forthcoming", rest: 0 },
  { id: "energy", low: "weary", high: "lively", rest: 0 },
];
export const moodSuggestions: Mood[] = [
  { id: "composure", low: "panicked", high: "calm", rest: 0, fixed: false },
  { id: "warmth", low: "hostile", high: "close", rest: 0, fixed: false },
  { id: "patience", low: "impatient", high: "patient", rest: 0, fixed: false },
  { id: "trust", low: "suspicious", high: "trusting", rest: 0, fixed: false },
  { id: "openness", low: "evasive", high: "forthcoming", rest: 0, fixed: false },
  { id: "energy", low: "weary", high: "lively", rest: 0, fixed: false },
  { id: "courage", low: "afraid", high: "bold", rest: 0, fixed: false },
  { id: "pride", low: "humble", high: "proud", rest: 0, fixed: false },
];

/** What a new profile starts with, as the Character template does. */
export const defaultAxes: Axis[] = ["composure", "formality", "warmth"].map((id) => axisSuggestions.find((a) => a.id === id)!);
export const defaultMoods: Mood[] = ["composure", "warmth", "patience"].map((id) => moodSuggestions.find((a) => a.id === id)!);
export const defaultInfluences: Influence[] = [
  { axis: "composure", mood: "composure", player: "", weight: 2 },
  { axis: "warmth", mood: "warmth", player: "", weight: 2 },
  { axis: "warmth", mood: "patience", player: "", weight: 1 },
  { axis: "warmth", mood: "", player: "warmth", weight: 1 },
  { axis: "formality", mood: "", player: "formality", weight: 1 },
];

/** The steps a mood dial can be at: its resting step if fixed. */
export function moodAtRest(p: Profile): Record<string, number> {
  return Object.fromEntries(p.moods.map((m) => [m.id, m.rest]));
}

/** The point of the line matrix a mood picks, with the player's tone read
 * on the line axes (exact steps, or none). Each line axis starts at its
 * resting step; every influence adds half its weight times its source's
 * step. `cell` rounds that onto the matrix. */
export function pick(p: Profile, mood: Record<string, number>, player?: number[]): { exact: number[]; cell: number[] } {
  const exact = p.axes.map((a) => {
    let v = a.rest;
    for (const inf of p.influences) {
      if (inf.axis !== a.id) continue;
      const fixed = p.moods.find((m) => m.id === inf.mood);
      const src = inf.mood ? (fixed?.fixed ? fixed.rest : (mood[inf.mood] ?? fixed?.rest ?? 0)) : (player?.[p.axes.findIndex((b) => b.id === inf.player)] ?? 0);
      v += (inf.weight / 2) * src;
    }
    return Math.max(-2, Math.min(2, v));
  });
  return { exact, cell: exact.map((v) => Math.max(-2, Math.min(2, Math.round(v)))) };
}

const text = (v: unknown): Text | undefined => (v && typeof v === "object" && typeof (v as Text).value === "string" && (v as Text).value !== "" ? (v as Text) : undefined);

export function readProfile(e: Entity | undefined): Profile | undefined {
  const p = e?.profile as Json | undefined;
  if (!p) return undefined;
  const axes = ((p.axes as Json[]) ?? []).map((a) => ({ id: String(a.id ?? ""), low: String(a.low ?? ""), high: String(a.high ?? ""), rest: Number(a.rest ?? 0) }));
  const moods = ((p.moods as Json[]) ?? []).map((a) => ({ id: String(a.id ?? ""), low: String(a.low ?? ""), high: String(a.high ?? ""), rest: Number(a.rest ?? 0), fixed: Boolean(a.fixed) }));
  const influences = ((p.influences as Json[]) ?? []).map((a) => ({ axis: String(a.axis ?? ""), mood: String(a.mood ?? ""), player: String(a.player ?? ""), weight: Number(a.weight ?? 0) }));
  const samples = ((p.samples as Json[]) ?? []).map((s, index) => ({
    index,
    on: String(s.on ?? ""),
    topic: String(s.topic ?? ""),
    at: ((s.at as number[]) ?? []).map(Number),
    line: text(s.line),
    instruction: text(s.instruction),
    variants: Number(s.variants ?? 0),
    drafts: ((s.drafts as Text[]) ?? []).filter((d) => text(d)),
    anchor: Boolean(s.anchor),
    fit: Number(s.fit ?? 0),
  }));
  const asks = ((p.asks as Json[]) ?? []).map((a) => ({ topic: String(a.topic ?? ""), says: ((a.says as Text[]) ?? []).filter((t) => text(t)), not: ((a.not as Text[]) ?? []).filter((t) => text(t)) }));
  return {
    axes, moods, influences, samples, asks, threshold: Number(p.topic_threshold ?? 0), thresholdModel: String(p.threshold_model ?? ""),
    offTopic: ((p.off_topic as Text[]) ?? []).filter((t) => text(t)), margin: Number(p.topic_margin ?? 0),
  };
}

/** A step on an axis in words, as the server says it to models. */
export function stepWord(a: Axis, step: number): string {
  if (step <= -2) return `very ${a.low}`;
  if (step === -1) return a.low;
  if (step === 0) return "neutral";
  if (step === 1) return a.high;
  return `very ${a.high}`;
}

/** A point in words, leaving out neutral axes: "polite, very casual". */
export function pointWords(axes: Axis[], at: number[]): string {
  const parts = axes.flatMap((a, i) => (at[i] ? [stepWord(a, at[i])] : []));
  return parts.length ? parts.join(", ") : "neutral";
}

/** What a sample is about: a greeting, a fallback, or a topic. */
export interface Subject {
  on: string;
  topic: string;
}

export const greeting: Subject = { on: "LINE_ON_GREETING", topic: "" };
export const fallback: Subject = { on: "LINE_ON_ANYTHING", topic: "" };

export const subjectKey = (s: Subject) => (s.on ? s.on : `topic:${s.topic}`);

export function subjectLabel(s: Subject, name: (id: string) => string): string {
  if (s.on === "LINE_ON_GREETING") return "Greeting";
  if (s.on === "LINE_ON_ANYTHING") return "Anything else";
  return name(s.topic);
}

/** The subjects a character has samples, asks or game lines about, plus
 * the greeting and fallback. */
export function subjects(p: Profile, lineTopics: string[]): Subject[] {
  const topics = new Set<string>(lineTopics);
  for (const s of p.samples) if (!s.on && s.topic) topics.add(s.topic);
  for (const a of p.asks) topics.add(a.topic);
  return [greeting, fallback, ...[...topics].sort().map((topic) => ({ on: "", topic }))];
}

const same = (a: number[], b: number[]) => a.length === b.length && a.every((v, i) => v === b[i]);
const about = (s: Sample, sub: Subject) => s.on === sub.on && (s.on !== "" || s.topic === sub.topic);

export function samplesOf(p: Profile, sub: Subject): Sample[] {
  return p.samples.filter((s) => about(s, sub));
}

export function sampleAt(p: Profile, sub: Subject, at: number[]): Sample | undefined {
  return p.samples.find((s) => about(s, sub) && same(s.at, at));
}

/** Points worth an anchor: neutral, and each axis alone at both ends. */
export function suggestedAnchors(n: number): number[][] {
  const out = [Array(n).fill(0)];
  for (let i = 0; i < n; i++)
    for (const end of [-2, 2]) {
      const p = Array(n).fill(0);
      p[i] = end;
      out.push(p);
    }
  return out;
}

export type Status = "anchor" | "described" | "marked" | "filled" | "unsure" | "suggested" | "empty";

/** What a point holds. An anchor is the author's: a line, a description
 * waiting for a pick, or a bare mark. Points between are AI-written, and
 * unsure when the judge doubts they sit where they were written for. */
export function status(s: Sample | undefined, at: number[]): Status {
  if (s?.anchor) return s.line ? "anchor" : s.instruction ? "described" : "marked";
  if (s?.line) return s.fit < unsureBelow && !s.line.provenance?.reviewed ? "unsure" : "filled";
  return suggestedAnchors(at.length).some((p) => same(p, at)) ? "suggested" : "empty";
}

/** Has a line players could hear. */
export const said = (s: Sample) => Boolean(s.line);

export function distance(a: number[], b: number[]): number {
  return Math.sqrt(a.reduce((d, v, i) => d + (v - (b[i] ?? 0)) ** 2, 0));
}

/** The nearest sample with a line to a point, which may lie between steps. */
export function nearest(samples: Sample[], at: number[]): { sample: Sample; distance: number } | undefined {
  let best: { sample: Sample; distance: number } | undefined;
  for (const s of samples) {
    if (!said(s)) continue;
    const d = distance(s.at, at);
    if (!best || d < best.distance) best = { sample: s, distance: d };
  }
  return best;
}

/** A 5×5 view: which axes run across and down, and where the others sit. */
export interface View {
  x: number;
  y: number;
  /** One step per axis; x and y are ignored. */
  hold: number[];
}

export function defaultView(n: number): View {
  return { x: 0, y: n > 1 ? 1 : -1, hold: Array(n).fill(0) };
}

/** The point a cell of a view stands for. Down runs from high to low, so
 * the top row is the axis' high end. */
export function pointIn(v: View, col: number, row: number): number[] {
  const p = [...v.hold];
  if (v.x >= 0) p[v.x] = steps[col];
  if (v.y >= 0) p[v.y] = steps[4 - row];
  return p;
}

/** Every point of a view, in reading order. */
export function viewPoints(v: View): number[][] {
  const rows = v.y >= 0 ? 5 : 1;
  const out: number[][] = [];
  for (let r = 0; r < rows; r++) for (let c = 0; c < 5; c++) out.push(pointIn(v, c, v.y >= 0 ? r : 2));
  return out;
}

/** How much of each cell of a pair of axes has lines, over every step of
 * the other axes: 0 to 1, for the overview maps. */
export function coverage(p: Profile, sub: Subject, x: number, y: number): number[][] {
  const n = p.axes.length;
  const others = n - 2;
  const total = 5 ** Math.max(0, others);
  const grid = Array.from({ length: 5 }, () => Array(5).fill(0));
  for (const s of samplesOf(p, sub)) {
    if (!said(s)) continue;
    grid[4 - (s.at[y] + 2)][s.at[x] + 2] += 1 / total;
  }
  return grid;
}

export function pairs(n: number): [number, number][] {
  const out: [number, number][] = [];
  for (let i = 0; i < n; i++) for (let j = i + 1; j < n; j++) out.push([i, j]);
  return out;
}

/** Counts for a subject: anchors, AI lines, unsure ones, and points. */
export function counts(p: Profile, sub: Subject) {
  const ss = samplesOf(p, sub);
  return {
    anchors: ss.filter((s) => s.anchor && (s.line || s.instruction)).length,
    filled: ss.filter((s) => !s.anchor && s.line).length,
    unsure: ss.filter((s) => status(s, s.at) === "unsure").length,
    suggested: suggestedAnchors(p.axes.length).filter((at) => !sampleAt(p, sub, at)?.anchor).length,
    points: 5 ** p.axes.length,
  };
}

/** The unsure lines of a subject, least sure first: the review queue. */
export function unsure(p: Profile, sub: Subject): Sample[] {
  return samplesOf(p, sub)
    .filter((s) => status(s, s.at) === "unsure")
    .sort((a, b) => a.fit - b.fit);
}

/** A judge's reading as a point: each axis' mean step, and rounded. */
export function fromScores(axes: { at: number }[]): { exact: number[]; cell: number[] } {
  const exact = axes.map((a) => a.at);
  return { exact, cell: exact.map((v) => Math.max(-2, Math.min(2, Math.round(v)))) };
}

// Edits. Each returns a new entity.

type SampleJson = Json & { at: number[] };

function samplesJson(e: Entity): SampleJson[] {
  return [...(((e.profile as Json)?.samples as SampleJson[]) ?? [])];
}

function withSamples(e: Entity, samples: SampleJson[]): Entity {
  return { ...e, profile: { ...((e.profile as Json) ?? {}), samples } };
}

/** Changes the sample at a point, making it if missing. A sample left with
 * nothing to say and no anchor mark is removed. */
export function editSample(e: Entity, sub: Subject, at: number[], mutate: (s: Json) => Json): Entity {
  const all = samplesJson(e);
  const i = all.findIndex((s) => String(s.on ?? "") === sub.on && (sub.on !== "" || String(s.topic ?? "") === sub.topic) && same((s.at ?? []).map(Number), at));
  const base: Json = i >= 0 ? all[i] : { ...(sub.on ? { on: sub.on } : { topic: sub.topic }), at };
  const next = mutate({ ...base });
  const empty = !text(next.line) && !text(next.instruction) && !((next.drafts as unknown[]) ?? []).length && !next.anchor;
  if (i >= 0) {
    if (empty) all.splice(i, 1);
    else all[i] = next as SampleJson;
  } else if (!empty) all.push(next as SampleJson);
  return withSamples(e, all);
}

/** Puts AI-written lines at points, as samples that aren't anchors. Points
 * that already hold an anchor or a line are left alone. */
export function putFilled(e: Entity, sub: Subject, filled: { at: number[]; text: Text; fit: number }[]): Entity {
  let out = e;
  const p = readProfile(e);
  for (const f of filled) {
    const s = p && sampleAt(p, sub, f.at);
    if (s?.anchor || s?.line) continue;
    out = editSample(out, sub, f.at, (j) => ({ ...j, line: f.text, fit: f.fit }));
  }
  return out;
}

export function editProfile(e: Entity, mutate: (p: Json) => Json): Entity {
  return { ...e, profile: mutate({ ...((e.profile as Json) ?? {}) }) };
}

/** Changes a topic's asks ("says") or counter-examples ("not"). A topic
 * with neither is dropped. */
export function editAsks(e: Entity, topic: string, lines: Text[], field: "says" | "not" = "says"): Entity {
  return editProfile(e, (p) => {
    const asks = [...((p.asks as Json[]) ?? [])];
    const i = asks.findIndex((a) => a.topic === topic);
    const next: Json = { ...(i >= 0 ? asks[i] : { topic }), [field]: lines };
    if (!lines.length) delete next[field];
    const empty = !((next.says as Text[]) ?? []).length && !((next.not as Text[]) ?? []).length;
    if (empty) {
      if (i >= 0) asks.splice(i, 1);
    } else if (i >= 0) asks[i] = next;
    else asks.push(next);
    return { ...p, asks };
  });
}

/** Changes the lines that are about none of a character's topics. */
export function editOffTopic(e: Entity, lines: Text[]): Entity {
  return editProfile(e, (p) => {
    const { off_topic: _, ...rest } = p;
    return lines.length ? { ...rest, off_topic: lines } : rest;
  });
}

/** The suggested threshold's mistakes at a threshold: matches it would
 * miss and rejects it would let through. */
export function mistakesAt(t: number, match: number[], reject: number[]): number {
  return match.filter((m) => m < t).length + reject.filter((r) => r >= t).length;
}

/** One test sentence's result, as the matcher's scoreboard needs it. */
export interface Tested {
  topic: string;
  between?: string[];
  got: string;
  score: number;
  outcome: "answer" | "clarify" | "none";
  choices?: string[];
  blocked?: string;
  expects: "match" | "clarify" | "nothing";
  pass: boolean;
}

/** How a run of test sentences did, by what each expects. */
export function scoreboard(rs: Tested[]) {
  const of = (k: Tested["expects"]) => rs.filter((r) => r.expects === k);
  const tally = (k: Tested["expects"]) => ({ total: of(k).length, pass: of(k).filter((r) => r.pass).length });
  const m = of("match").filter((r) => !r.pass);
  return {
    total: rs.length,
    pass: rs.filter((r) => r.pass).length,
    match: { ...tally("match"), wrong: m.filter((r) => r.outcome === "answer").length, asked: m.filter((r) => r.outcome === "clarify").length, missed: m.filter((r) => r.outcome === "none").length },
    nothing: tally("nothing"),
    clarify: tally("clarify"),
  };
}

/** What a test sentence did, in words, so a failure says why. */
export function outcomeWords(r: Tested, name: (id: string) => string, threshold: number): string {
  if (r.outcome === "answer") return `answered ${name(r.got)}`;
  if (r.outcome === "clarify") return `asked: ${(r.choices ?? []).map(name).join(" or ")}?`;
  if (r.blocked) return `fallback: “${r.blocked}” scored higher`;
  return `fallback: ${r.score.toFixed(2)} < ${threshold.toFixed(2)}`;
}
