// The story as beats: entities with the beat component, read into a shape
// the Story workspace lays out. A beat is the author's intent: what
// happens, told as story; links to what in the world makes it happen; and,
// optionally, how a playtest can tell it has. Pure helpers, unit tested.
import type { EntityRow, FactIndex, PlaySnapshot, TryFrom } from "./api";
import { get, label } from "./model";
import { roomOf, roomsTouching, tryFact, type Touch } from "./factsmodel";

/** How a playtest can tell a beat has happened. At most one is set. */
export interface Observed {
  /** Players are in the lobby, before the game starts. */
  lobby: boolean;
  start: boolean;
  flag: string;
  conditions: { entity: string; state: string; in: string; unset: boolean }[];
  enters: string;
}

export interface Beat {
  id: string;
  title: string;
  story: string;
  /** Refs to what in the world makes it happen: an entity, a fact, a
   * dialogue file, or an action, handler or line by its id (`bell#ring`). */
  links: string[];
  observed: Observed;
  /** Its place in the story, from 1: the order of the world file. */
  number: number;
}

const str = (v: unknown) => (typeof v === "string" ? v : "");
const text = (v: unknown) => str(get(v, "value"));
const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);

/** The world's beats, in story order. */
export function readBeats(entities: EntityRow[]): { story: Beat[]; all: Map<string, Beat> } {
  const story: Beat[] = [];
  for (const r of entities) {
    if (!r.components.includes("beat")) continue;
    const b = get(r.entity, "beat");
    const o = get(b, "observed");
    story.push({
      id: r.id,
      title: label(r),
      story: text(get(b, "story")),
      links: list(get(b, "links")).map(str).filter(Boolean),
      observed: {
        lobby: get(o, "lobby") === true,
        start: get(o, "start") === true,
        flag: str(get(o, "flag")),
        conditions: list(get(o, "conditions")).map((c) => ({ entity: str(get(c, "entity")), state: str(get(c, "state")), in: str(get(c, "in")), unset: get(c, "unset") === true })),
        enters: str(get(o, "enters")),
      },
      number: story.length + 1,
    });
  }
  return { story, all: new Map(story.map((b) => [b.id, b])) };
}

/** m:ss for a number of minutes. */
export function clock(minutes: number): string {
  const seconds = Math.round(minutes * 60);
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/** The facts whose being set marks a beat as happened, as fact ids. */
export function observedFacts(b: Beat): string[] {
  if (b.observed.flag) return ["flag:" + b.observed.flag];
  if (b.observed.start) return ["flag:started"];
  return b.observed.conditions.filter((c) => c.state && !c.in && !c.unset).map((c) => `state:${c.entity}.${c.state}`);
}

/** The beat a fact marks, if any: the story's own name for that fact. */
export function beatOfFact(fact: string, all: Map<string, Beat>): Beat | undefined {
  for (const b of all.values()) if (observedFacts(b).includes(fact)) return b;
  return undefined;
}

/** "Beat 2 · The door". */
export function beatLabel(b: Pick<Beat, "number" | "title">): string {
  return `Beat ${b.number} · ${b.title}`;
}

/** A flag a line tests, in story time: "after beat 2" or "before beat 2". */
export function flagWhen(flag: string, not: boolean, all: Map<string, Beat>): string {
  const b = beatOfFact("flag:" + flag, all);
  if (!b) return (not ? "not " : "") + flag;
  return `${not ? "before" : "after"} beat ${b.number}`;
}

/** Whether a playtest can tell when a beat happens. A beat without is
 * still the author's intent, only not tracked. */
export function tracked(b: Beat): boolean {
  const o = b.observed;
  return o.lobby || o.start || !!o.flag || !!o.enters || o.conditions.length > 0;
}

/** "Observed when …" in words. */
export function observedText(b: Beat, rows: Map<string, EntityRow>): string {
  const o = b.observed;
  const name = (id: string) => label(rows.get(id)) || id;
  if (o.lobby) return "players are in the lobby, before the game starts";
  if (o.start) return "the game starts";
  if (o.enters) return `someone walks into ${name(o.enters)}`;
  if (o.flag) return `the ${o.flag.replaceAll("-", " ")} flag is set`;
  if (o.conditions.length) {
    return o.conditions.map((c) => `${name(c.entity)} is ${c.unset ? "not " : ""}${c.in ? `in ${name(c.in)}` : c.state}`).join(" and ");
  }
  return "";
}

/** The entity or file a link belongs to: `bell#ring` belongs to `bell`. */
export function linkOwner(ref: string): string {
  return ref.split("#")[0];
}

/** The rooms where a beat happens: the rooms of what it links to, and
 * where what marks it is set or undone. */
export function beatRooms(b: Beat, index: FactIndex, rows: Map<string, EntityRow>): Map<string, Touch> {
  const out = new Map<string, Touch>();
  const add = (room: string, t: Partial<Touch>) => {
    if (!room) return;
    const cur = out.get(room) ?? { sets: false, clears: false, reads: false };
    out.set(room, { sets: cur.sets || !!t.sets, clears: cur.clears || !!t.clears, reads: cur.reads || !!t.reads });
  };
  for (const l of b.links) add(roomOf(linkOwner(l), rows), { reads: true });
  // A beat observed when a state is unset is moved toward by clearing it.
  const refs: { fact: string; unset: boolean }[] = b.observed.flag
    ? [{ fact: "flag:" + b.observed.flag, unset: false }]
    : b.observed.conditions.filter((c) => c.state && !c.in).map((c) => ({ fact: `state:${c.entity}.${c.state}`, unset: c.unset }));
  for (const { fact, unset } of refs) {
    for (const [room, u] of roomsTouching(fact, index)) add(room, { sets: unset ? u.clears : u.sets, clears: unset ? u.sets : u.clears, reads: u.reads });
  }
  if (b.observed.enters) add(b.observed.enters, { sets: true });
  return out;
}

/** Where to start a game at a beat: every tracked beat before it
 * observed, in the room of the nearest one. missing lists what a setup
 * can't arrange, such as a thing being in a place. */
export function playFrom(id: string, all: Map<string, Beat>, index: FactIndex): { from: TryFrom; missing: string[] } {
  const moments = new Map(index.moments.map((m) => [m.id, m]));
  const setterRoom = (fact: string) => moments.get(index.facts.find((f) => f.id === fact)?.sets[0] ?? "")?.room ?? "";
  const before = [...all.values()].filter((b) => b.number < (all.get(id)?.number ?? 0)).reverse();
  const facts: string[] = [];
  const unset: string[] = [];
  const carry: string[] = [];
  const missing: string[] = [];
  let room = "";
  for (const b of before) {
    for (const f of observedFacts(b)) {
      if (f === "flag:started") continue;
      const t = tryFact(f, index);
      facts.push(...t.facts);
      carry.push(...t.carry);
      room ||= setterRoom(f) || t.room;
    }
    room ||= b.observed.enters;
    for (const c of b.observed.conditions) {
      if (c.in) missing.push(`${b.title}: ${c.entity} ${c.unset ? "not " : ""}in ${c.in}`);
      else if (c.unset) unset.push(`state:${c.entity}.${c.state}`);
    }
  }
  // A setup starts in one room, so an earlier beat observed by walking
  // into another one isn't observed at the start: say so.
  for (const b of before) if (b.observed.enters && b.observed.enters !== room) missing.push(`${b.title}: someone in ${b.observed.enters}`);
  for (const f of new Set(facts)) if (unset.includes(f)) missing.push(`${f.slice(6)} both set and unset`);
  return { from: { room, facts: [...new Set(facts)].filter((f) => !unset.includes(f)), carry: [...new Set(carry)] }, missing };
}

/** The words on a beat's Play button. */
export function playWords(b: Beat): { text: string; title: string } {
  if (b.number === 1) return { text: "Play from the start", title: "The first beat: starts a game from the start." };
  return { text: `Play from beat ${b.number}`, title: "Starts with every beat before it observed, as far as the world can tell." };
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
  const o = b.observed;
  if (o.lobby) return true;
  if (o.start) return snap.started;
  if (o.flag) return snap.flags.includes(o.flag);
  if (o.enters) return snap.players.some((p) => snap.locations[p.id] === o.enters);
  if (o.conditions.length) {
    return o.conditions.every((c) => (c.in ? snap.locations[c.entity] === c.in : snap.states.includes(`${c.entity}.${c.state}`)) !== c.unset);
  }
  return false;
}

/** Keeps when each beat was first seen, in game milliseconds. */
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

/** The warnings the loader gives about a beat, without the "beat id: ". */
export function beatWarnings(id: string, warnings: string[] | undefined): string[] {
  const head = `beat ${id}: `;
  return (warnings ?? []).filter((w) => w.startsWith(head)).map((w) => w.slice(head.length));
}
