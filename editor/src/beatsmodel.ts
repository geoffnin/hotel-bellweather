// The story outline as beats: entities with the beat component, read into
// a shape the Story workspace lays out. Pure helpers, unit tested.
import type { EntityRow, FactIndex, PlaySnapshot, TryFrom } from "./api";
import { get, label } from "./model";
import { roomsTouching, tryFact } from "./factsmodel";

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

/** One way a beat can turn out, and the beat it leads to. */
export interface Outcome {
  name: string;
  when: string;
  then: string;
  next: string;
}

/** A turn shown at the beat it changes: "Because of beat 4…". */
export interface Because extends Turn {
  from: string;
}

export interface Reached {
  /** Players are in the lobby, before the game starts: beat 0. */
  lobby: boolean;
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
  /** What pushes players on while the beat is open. */
  pressure: string;
  /** How it can turn out, best first. */
  outcomes: Outcome[];
  /** The path it is on: 0 the main one, more for each fork's other ways. */
  lane: number;
  /** For the first beat of a path off a fork: the beat that forks, and the
   * outcome that leads here. */
  forkFrom?: { beat: string; outcome: string };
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
        lobby: get(reached, "lobby") === true,
        start: get(reached, "start") === true,
        flag: str(get(reached, "flag")),
        conditions: list(get(reached, "conditions")).map((c) => ({ entity: str(get(c, "entity")), state: str(get(c, "state")), in: str(get(c, "in")), unset: get(c, "unset") === true })),
        enters: str(get(reached, "enters")),
      },
      turns: list(get(b, "turns")).map((t) => ({ kind: turnKind(get(t, "kind")), when: text(get(t, "when")), then: text(get(t, "then")), to: str(get(t, "to")) })),
      ending: get(b, "ending") === true,
      pressure: text(get(b, "pressure")),
      outcomes: list(get(b, "outcomes")).map((o) => ({ name: text(get(o, "name")), when: text(get(o, "when")), then: text(get(o, "then")), next: str(get(o, "next")) })),
      lane: 0,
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
  // Paths: a beat follows the path of the beats it needs; a fork's first
  // outcome carries its path on and each other one starts a new path.
  const lanes = new Map<string, number>();
  let fresh = 1;
  for (const b of story) {
    if (!lanes.has(b.id)) {
      const from = b.needs.map((n) => lanes.get(n)).filter((l): l is number => l !== undefined);
      lanes.set(b.id, from.length ? Math.min(...from) : 0);
    }
    const seen = new Set<string>();
    for (const o of b.outcomes) {
      if (!o.next || seen.has(o.next) || lanes.has(o.next) || !all.get(o.next) || all.get(o.next)!.order <= 0) continue;
      const first = seen.size === 0;
      seen.add(o.next);
      lanes.set(o.next, first ? lanes.get(b.id)! : fresh++);
      if (!first) all.get(o.next)!.forkFrom = { beat: b.id, outcome: o.name };
    }
  }
  // Numbers count the story's steps: beats on different paths at the same
  // order share a number, the other paths' with a letter. A lobby beat
  // opens the story as beat 0.
  const orders = [...new Set(story.map((b) => b.order))];
  const base = story[0]?.reached.lobby ? 0 : 1;
  for (const b of story) {
    b.lane = lanes.get(b.id) ?? 0;
    b.number = String(orders.indexOf(b.order) + base) + (b.lane ? String.fromCharCode(97 + b.lane) : "");
  }
  story.sort((a, b) => a.order - b.order || a.lane - b.lane || a.id.localeCompare(b.id));
  const side = beats.filter((b) => b.order <= 0).sort((a, b) => a.title.localeCompare(b.title));
  return { story, side, all };
}

/** m:ss for a number of minutes. */
export function clock(minutes: number): string {
  const seconds = Math.round(minutes * 60);
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/** Every fact that must hold for a beat to be reached, as fact ids. */
export function reachFacts(b: Beat): string[] {
  if (b.reached.flag) return ["flag:" + b.reached.flag];
  return b.reached.conditions.filter((c) => c.state && !c.in && !c.unset).map((c) => `state:${c.entity}.${c.state}`);
}

/** The first fact a beat is reached by, if any: for the map lens. */
export function reachedFact(b: Beat): string {
  return reachFacts(b)[0] ?? "";
}

/** The beat a fact reaches, if any: the story's own name for that fact. */
export function beatOfFact(fact: string, all: Map<string, Beat>): Beat | undefined {
  for (const b of all.values()) if (reachFacts(b).includes(fact)) return b;
  // The engine sets `started` when the game starts.
  if (fact === "flag:started") for (const b of all.values()) if (b.reached.start) return b;
  return undefined;
}

/** "Beat 2 · The door" for a beat in the story, "Side · …" for one beside it. */
export function beatLabel(b: Pick<Beat, "number" | "title">): string {
  return `${b.number ? `Beat ${b.number}` : "Side"} · ${b.title}`;
}

/** A flag a line tests, in story time: "after beat 2" or "before beat 2". */
export function flagWhen(flag: string, not: boolean, all: Map<string, Beat>): string {
  const b = beatOfFact("flag:" + flag, all);
  if (!b) return (not ? "not " : "") + flag;
  return `${not ? "before" : "after"} ${b.number ? `beat ${b.number}` : b.title.toLowerCase()}`;
}

/** The rooms a beat touches: where it is reached, and where something waits
 *  for it. */
export function beatRooms(b: Beat, index: FactIndex): Map<string, { sets: boolean; reads: boolean }> {
  const out = new Map<string, { sets: boolean; reads: boolean }>();
  // Every state it tests, set or unset: a room that clears one matters too.
  const refs = b.reached.start ? ["flag:started"] : b.reached.flag ? ["flag:" + b.reached.flag] : b.reached.conditions.filter((c) => c.state && !c.in).map((c) => `state:${c.entity}.${c.state}`);
  for (const f of new Set(refs)) {
    for (const [room, u] of roomsTouching(f, index)) {
      const cur = out.get(room) ?? { sets: false, reads: false };
      out.set(room, { sets: cur.sets || u.sets, reads: cur.reads || u.reads });
    }
  }
  if (b.reached.enters) out.set(b.reached.enters, { reads: out.get(b.reached.enters)?.reads ?? false, sets: true });
  return out;
}

/** "Reached when …" in words. */
export function reachedText(b: Beat, rows: Map<string, EntityRow>): string {
  const r = b.reached;
  const name = (id: string) => label(rows.get(id)) || id;
  if (r.lobby) return "players are in the lobby, before the game starts";
  if (r.start) return "the game starts";
  if (r.enters) return `someone walks into ${name(r.enters)}`;
  if (r.flag) return `the ${r.flag.replaceAll("-", " ")} flag is set`;
  if (r.conditions.length) {
    return r.conditions
      .map((c) => `${name(c.entity)} is ${c.unset ? "not " : ""}${c.in ? `in ${name(c.in)}` : c.state}`)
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
 * already reached, in the room where the nearest one was reached. missing
 * lists what a setup can't arrange, such as a thing being in a place. */
export function playFrom(id: string, all: Map<string, Beat>, index: FactIndex): { from: TryFrom; missing: string[] } {
  const moments = new Map(index.moments.map((m) => [m.id, m]));
  const setterRoom = (fact: string) => moments.get(index.facts.find((f) => f.id === fact)?.sets[0] ?? "")?.room ?? "";
  const facts: string[] = [];
  const unset: string[] = [];
  const carry: string[] = [];
  const missing: string[] = [];
  let room = "";
  for (const n of needsAll(id, all)) {
    const b = all.get(n);
    if (!b) continue;
    for (const f of reachFacts(b)) {
      const t = tryFact(f, index);
      facts.push(...t.facts);
      carry.push(...t.carry);
      room ||= setterRoom(f) || t.room;
    }
    room ||= b.reached.enters;
    for (const c of b.reached.conditions) {
      if (c.in) missing.push(`${b.title}: ${c.entity} ${c.unset ? "not " : ""}in ${c.in}`);
      else if (c.unset) unset.push(`state:${c.entity}.${c.state}`);
    }
  }
  // A setup starts in one room, so a needed beat reached by walking into
  // another one isn't reached at the start: say so.
  for (const n of needsAll(id, all)) {
    const e = all.get(n)?.reached.enters;
    if (e && e !== room) missing.push(`${all.get(n)!.title}: someone in ${e}`);
  }
  // One needed beat waiting on a state and another on it being unset
  // can't both hold at the start: leave it unset and say so.
  for (const f of new Set(facts)) if (unset.includes(f)) missing.push(`${f.slice(6)} both set and unset`);
  return { from: { room, facts: [...new Set(facts)].filter((f) => !unset.includes(f)), carry: [...new Set(carry)] }, missing };
}

/** Tick marks for the pace strip: at most about eight, on round minutes. */
export function paceTicks(end: number): number[] {
  const step = [10, 15, 30, 60, 120, 240, 480, 1440].find((s) => end / s <= 8) ?? Math.ceil(end / 8);
  const out: number[] = [];
  for (let t = 0; t <= end; t += step) out.push(t);
  return out;
}

/** Rows for pace markers, so beats due at the same time don't cover each
 * other: the nth beat at a time goes on row n. */
export function paceRows(beats: Beat[]): Map<string, number> {
  const used = new Map<number, number>();
  const out = new Map<string, number>();
  for (const b of beats) {
    const n = used.get(b.target) ?? 0;
    used.set(b.target, n + 1);
    out.set(b.id, n);
  }
  return out;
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
  if (r.lobby) return true;
  if (r.start) return snap.started;
  if (r.flag) return snap.flags.includes(r.flag);
  if (r.enters) return snap.players.some((p) => snap.locations[p.id] === r.enters);
  if (r.conditions.length) {
    return r.conditions.every((c) => (c.in ? snap.locations[c.entity] === c.in : snap.states.includes(`${c.entity}.${c.state}`)) !== c.unset);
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

/** Whether a beat has a place on the clock: a target, or the start. */
export function onClock(b: Beat): boolean {
  return b.target > 0 || b.reached.start;
}

/** Whether a beat pushes players on: every story beat but the lobby one. */
export function pressured(b: Beat): boolean {
  return !!b.number && !b.reached.lobby;
}

/** The beats an outcome list leads to that differ: two or more is a fork. */
export function forks(b: Beat): string[] {
  return [...new Set(b.outcomes.map((o) => o.next).filter(Boolean))];
}

/** For each row of the sheet (beats in story order), the paths that run
 * past it: from the beat a path forks at down to its last beat. */
export function laneRuns(story: Beat[]): { lanes: number; through: number[][] } {
  const first = new Map<number, number>();
  const last = new Map<number, number>();
  story.forEach((b, i) => {
    const start = b.forkFrom ? story.findIndex((x) => x.id === b.forkFrom!.beat) : i;
    if (!first.has(b.lane) || start < first.get(b.lane)!) first.set(b.lane, start);
    last.set(b.lane, i);
  });
  const lanes = Math.max(0, ...story.map((b) => b.lane)) + 1;
  const through = story.map((_, i) => [...first.keys()].filter((l) => first.get(l)! <= i && last.get(l)! >= i).sort());
  return { lanes, through };
}
