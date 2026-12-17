// The story outline as beats: entities with the beat component, read into
// a shape the Story workspace lays out. Pure helpers, unit tested.
import type { EntityRow, FactIndex, PlaySnapshot, TryFrom } from "./api";
import { get, label } from "./model";
import { tryFact } from "./factsmodel";

export interface Strand {
  title: string;
  story: string;
}

export interface Turn {
  kind: "if" | "late" | "carry";
  when: string;
  then: string;
  /** For a carry: the later beat it changes. */
  to: string;
}

/** A turn shown at the beat it changes: "Because of beat 4…". */
export interface Because extends Turn {
  from: string;
}

export interface Reached {
  start: boolean;
  flag: string;
  conditions: { entity: string; state: string; in: string; unset: boolean }[];
  enters: string;
}

export interface Beat {
  id: string;
  title: string;
  /** 1 and up along the story; 0 on the side. */
  order: number;
  story: string;
  strands: Strand[];
  then: string;
  target: number;
  late: number;
  needs: string[];
  reached: Reached;
  turns: Turn[];
  ending: boolean;
  /** Carries from earlier beats that change this one. */
  because: Because[];
  /** Its number in the story, "" on the side. */
  number: string;
}

const str = (v: unknown) => (typeof v === "string" ? v : "");
const num = (v: unknown) => (typeof v === "number" ? v : typeof v === "string" ? Number(v) || 0 : 0);
const text = (v: unknown) => str(get(v, "value"));
const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);

function turnKind(v: unknown): Turn["kind"] {
  return v === "TURN_KIND_LATE" || v === 1 ? "late" : v === "TURN_KIND_CARRY" || v === 2 ? "carry" : "if";
}

/** The world's beats: the story in order, then the ones on the side. */
export function readBeats(entities: EntityRow[]): { story: Beat[]; side: Beat[]; all: Map<string, Beat> } {
  const beats: Beat[] = [];
  for (const r of entities) {
    if (!r.components.includes("beat")) continue;
    const b = get(r.entity, "beat");
    const reached = get(b, "reached");
    beats.push({
      id: r.id,
      title: label(r),
      order: num(get(b, "order")),
      story: text(get(b, "story")),
      strands: list(get(b, "strands")).map((s) => ({ title: text(get(s, "title")), story: text(get(s, "story")) })),
      then: text(get(b, "then")),
      target: num(get(b, "target_minutes")),
      late: num(get(b, "late_minutes")),
      needs: list(get(b, "needs")).map(str),
      reached: {
        start: get(reached, "start") === true,
        flag: str(get(reached, "flag")),
        conditions: list(get(reached, "conditions")).map((c) => ({ entity: str(get(c, "entity")), state: str(get(c, "state")), in: str(get(c, "in")), unset: get(c, "unset") === true })),
        enters: str(get(reached, "enters")),
      },
      turns: list(get(b, "turns")).map((t) => ({ kind: turnKind(get(t, "kind")), when: text(get(t, "when")), then: text(get(t, "then")), to: str(get(t, "to")) })),
      ending: get(b, "ending") === true,
      because: [],
      number: "",
    });
  }
  const all = new Map(beats.map((b) => [b.id, b]));
  for (const b of beats) {
    for (const t of b.turns) {
      if (t.kind === "carry") all.get(t.to)?.because.push({ ...t, from: b.id });
    }
  }
  const story = beats.filter((b) => b.order > 0).sort((a, b) => a.order - b.order || a.id.localeCompare(b.id));
  story.forEach((b, i) => (b.number = String(i + 1)));
  const side = beats.filter((b) => b.order <= 0).sort((a, b) => a.title.localeCompare(b.title));
  return { story, side, all };
}

/** m:ss for a number of minutes. */
export function clock(minutes: number): string {
  return `${Math.floor(minutes)}:${String(Math.round((minutes % 1) * 60)).padStart(2, "0")}`;
}

/** The fact a beat is reached by, as a fact id, if it is one. */
export function reachedFact(b: Beat): string {
  if (b.reached.flag) return "flag:" + b.reached.flag;
  const c = b.reached.conditions.find((c) => c.state && !c.unset);
  return c ? `state:${c.entity}.${c.state}` : "";
}

/** "Reached when …" in words. */
export function reachedText(b: Beat, rows: Map<string, EntityRow>): string {
  const r = b.reached;
  const name = (id: string) => label(rows.get(id)) || id;
  if (r.start) return "the game starts";
  if (r.enters) return `someone walks into ${name(r.enters)}`;
  if (r.flag) return `the ${r.flag.replaceAll("-", " ")} flag is set`;
  if (r.conditions.length) {
    return r.conditions
      .map((c) => (c.in ? `${name(c.entity)} is in ${name(c.in)}` : `${name(c.entity)} is ${c.unset ? "not " : ""}${c.state}`))
      .join(" and ");
  }
  return "";
}

/** Every beat a beat needs, nearest first, without repeats. */
export function needsAll(id: string, all: Map<string, Beat>): string[] {
  const out: string[] = [];
  const walk = (b: string) => {
    for (const n of all.get(b)?.needs ?? []) {
      if (n === id || out.includes(n)) continue;
      out.push(n);
      walk(n);
    }
  };
  walk(id);
  return out;
}

/** Where to start a game at the beginning of a beat: every beat it needs
 * already reached, in the room where the nearest one was reached. */
export function playFrom(id: string, all: Map<string, Beat>, index: FactIndex): TryFrom {
  const facts: string[] = [];
  const carry: string[] = [];
  let room = "";
  for (const n of needsAll(id, all)) {
    const b = all.get(n);
    if (!b) continue;
    const f = reachedFact(b);
    if (f) {
      const t = tryFact(f, index);
      facts.push(...t.facts);
      carry.push(...t.carry);
      room ||= t.room;
    }
    room ||= b.reached.enters;
  }
  return { room, facts: [...new Set(facts)], carry: [...new Set(carry)] };
}

/** The pace strip's scale: the latest time any beat mentions, rounded up
 * to ten minutes, with room to spare. */
export function paceEnd(beats: Beat[]): number {
  const last = Math.max(10, ...beats.map((b) => Math.max(b.target, b.late)));
  return Math.ceil((last + 5) / 10) * 10;
}

/** The facts a beat's world side touches, for "How the world does it". */
export function worldFacts(b: Beat): string[] {
  const out: string[] = [];
  if (b.reached.flag) out.push("flag:" + b.reached.flag);
  for (const c of b.reached.conditions) if (c.state) out.push(`state:${c.entity}.${c.state}`);
  return out;
}

/** A fresh id for a new beat. */
export function newBeatId(all: Map<string, Beat>, rows: Map<string, EntityRow>): string {
  for (let i = all.size + 1; ; i++) {
    const id = `beat-${i}`;
    if (!rows.has(id)) return id;
  }
}

/** Whether a beat holds in a running game: the snapshot's flags, states
 * and where the players are. */
export function beatHolds(b: Beat, snap: Pick<PlaySnapshot, "started" | "flags" | "states" | "locations" | "players">): boolean {
  const r = b.reached;
  if (r.start) return snap.started;
  if (r.flag) return snap.flags.includes(r.flag);
  if (r.enters) return snap.players.some((p) => snap.locations[p.id] === r.enters);
  if (r.conditions.length) {
    return r.conditions.every((c) => (c.in ? snap.locations[c.entity] === c.in : snap.states.includes(`${c.entity}.${c.state}`) !== c.unset));
  }
  return false;
}

/** Keeps when each beat was first seen reached, in game milliseconds. */
export function markReached(seen: Map<string, number>, beats: Iterable<Beat>, snap: PlaySnapshot): boolean {
  let changed = false;
  for (const b of beats) {
    if (!seen.has(b.id) && beatHolds(b, snap)) {
      seen.set(b.id, snap.elapsedMs);
      changed = true;
    }
  }
  return changed;
}

/** How a beat went in a game: reached on time or late, not yet, or overdue. */
export function beatPace(b: Beat, at: number | undefined, nowMs: number): "on-time" | "late" | "waiting" | "overdue" {
  const due = (b.late || b.target) * 60000;
  if (at !== undefined) return due && b.number && at > due ? "late" : "on-time";
  return due && b.number && nowMs > due ? "overdue" : "waiting";
}
