// Story facts: the flags, entity states and carried things the world reads
// and sets, and the moments that do it. The server builds the index
// (internal/editor/facts.go); this file names, filters and lays it out.
import type { EntityRow, Fact, FactIndex, Moment } from "./api";
import { label } from "./model";

/** What a fact is called in the editor: `door-revealed`, `Switchboard: live`,
 * `carrying brass key`. */
export function factName(f: Pick<Fact, "kind" | "name" | "entity">, rows: Map<string, EntityRow>): string {
  if (f.kind === "state") return `${label(rows.get(f.entity ?? "")) || f.entity}: ${f.name}`;
  if (f.kind === "item") return `carrying ${label(rows.get(f.entity ?? "")) || f.entity}`;
  return f.name;
}

/** Splits a fact id into the fields factName needs, for ids not in the index. */
export function parseFact(id: string): Pick<Fact, "kind" | "name" | "entity"> {
  const [kind, rest = ""] = id.split(/:(.*)/s);
  if (kind === "state") {
    const dot = rest.indexOf(".");
    return { kind, entity: rest.slice(0, dot), name: rest.slice(dot + 1) };
  }
  if (kind === "item") return { kind, entity: rest, name: rest };
  return { kind: kind as Fact["kind"], name: rest };
}

/** Something wrong or worth a look about a fact, or "". */
export function factWarning(f: Fact): string {
  if (!f.sets.length && f.kind !== "item") return "Nothing sets it";
  if (!f.sets.length) return "Can't be had: nothing gives it and it isn't lying anywhere";
  if (!f.reads.length && !f.reads_not.length && !(f.tests ?? []).length) return "Nothing reads it";
  return "";
}

export interface FactUse {
  fact: string;
  /** text: the entity's own description changes with the fact. */
  role: "sets" | "clears" | "reads" | "reads_not" | "text";
}

/** The facts an entity touches through its own moments, and the facts
 * about it (its states, carrying it). */
export function factsOf(id: string, index: FactIndex): { uses: FactUse[]; about: Fact[] } {
  const uses: FactUse[] = [];
  const seen = new Set<string>();
  for (const m of index.moments) {
    if (m.entity !== id || m.file) continue;
    for (const role of ["sets", "clears", "reads", "reads_not"] as const) {
      for (const fact of m[role]) {
        const k = (m.kind === "text" ? "text" : role) + " " + fact;
        if (!seen.has(k)) {
          seen.add(k);
          uses.push({ fact, role: m.kind === "text" ? "text" : role });
        }
      }
    }
  }
  return { uses, about: index.facts.filter((f) => f.entity === id) };
}

/** The facts a dialogue file's lines read and set. */
export function factsOfFile(file: string, index: FactIndex): FactUse[] {
  const out: FactUse[] = [];
  const seen = new Set<string>();
  for (const m of index.moments) {
    if (m.file !== file) continue;
    for (const role of ["sets", "clears", "reads", "reads_not"] as const) {
      for (const fact of m[role]) {
        if (!seen.has(role + fact)) {
          seen.add(role + fact);
          out.push({ fact, role });
        }
      }
    }
  }
  return out;
}

/** Everything that must hold before a moment can happen: the facts it
 * reads, and the facts their first setters read, all the way back. Facts
 * it needs unset are left unset. Engine facts (started) are left out:
 * every try starts the game. */
export function upstream(momentId: string, index: FactIndex): string[] {
  const moments = new Map(index.moments.map((m) => [m.id, m]));
  const facts = new Map(index.facts.map((f) => [f.id, f]));
  const out: string[] = [];
  const seen = new Set<string>();
  const visit = (m: Moment | undefined) => {
    if (!m) return;
    for (const id of m.reads) {
      if (seen.has(id)) continue;
      seen.add(id);
      const f = facts.get(id);
      if (!f || f.engine) continue;
      // A fact this moment also clears is one it toggles: it holds the
      // other way round, so don't force it.
      if (m.clears.includes(id)) continue;
      // Needed by a setter means it must hold first.
      const setter = f.sets.map((s) => moments.get(s)).find((s) => s && s.id !== m.id);
      visit(setter);
      out.push(id);
    }
  };
  const root = moments.get(momentId);
  visit(root);
  // Never set what the moment itself needs unset, even when a setter
  // further back needed it: it can be cleared again before the moment.
  return out.filter((id) => !root?.reads_not.includes(id));
}

/** Whether a fact matters beyond its own entity: something else sets or
 * reads it. A switch that only changes its own description is local. */
export function crosses(f: Fact, index: FactIndex): boolean {
  if (f.engine && f.reads.length) return true;
  const moments = new Map(index.moments.map((m) => [m.id, m]));
  const owners = new Set<string>();
  if (f.entity) owners.add(f.entity);
  for (const id of [...f.sets, ...f.clears, ...f.reads, ...f.reads_not, ...(f.tests ?? [])]) {
    const m = moments.get(id);
    if (m && m.kind !== "engine") owners.add(m.entity || m.file || "");
  }
  return owners.size > 1;
}

const kindWord: Record<string, string> = {
  action: "action",
  exit: "passage",
  text: "text",
  name: "name",
  line: "dialogue",
  question: "dialogue",
  handler: "behaviour",
  activity: "behaviour",
  clock: "clock",
  button: "button",
  take: "pick up",
  engine: "engine",
};

/** A short word for what a moment is. */
export function momentKind(m: Pick<Moment, "kind">): string {
  return kindWord[m.kind] ?? m.kind;
}

/** Where try-from-here should start for a moment: its room, the facts it
 * needs, and the things it needs carried. */
export function tryMoment(momentId: string, index: FactIndex): { room: string; facts: string[]; carry: string[] } {
  const m = index.moments.find((x) => x.id === momentId);
  const need = upstream(momentId, index);
  return {
    room: m?.room ?? "",
    facts: need.filter((f) => !f.startsWith("item:")),
    carry: need.filter((f) => f.startsWith("item:")).map((f) => f.slice(5)),
  };
}

/** Where try-from-here should start for a fact: set, with what its first
 * setter needed, in the room of the first moment that reads it. */
export function tryFact(factId: string, index: FactIndex): { room: string; facts: string[]; carry: string[] } {
  const f = index.facts.find((x) => x.id === factId);
  const moments = new Map(index.moments.map((m) => [m.id, m]));
  // Start where something acts on it; text that only mentions it is the
  // last resort, after where it was set.
  const readers = f?.reads.map((id) => moments.get(id)).filter((m): m is Moment => !!m?.room) ?? [];
  const reader = readers.find((m) => m.kind !== "text");
  const setter = f?.sets[0];
  const fallback = (setter ? moments.get(setter)?.room : "") || readers[0]?.room || "";
  const before = setter ? tryMoment(setter, index) : { facts: [], carry: [] };
  const facts = [...before.facts];
  const carry = [...before.carry];
  if (factId.startsWith("item:")) carry.push(factId.slice(5));
  else if (!f?.engine) facts.push(factId);
  return { room: reader?.room || fallback, facts: [...new Set(facts)], carry: [...new Set(carry)] };
}

/** The room an entity is in or is: its own id for a room, the room an exit
 * leads from, else the room its locations lead up to. */
export function roomOf(id: string, rows: Map<string, EntityRow>): string {
  for (let i = 0; i < 32 && id; i++) {
    const r = rows.get(id);
    if (!r) return "";
    if (r.components.includes("room")) return id;
    const e = r.entity as { exit?: { from?: string }; location?: { in?: string } };
    id = r.components.includes("exit") ? e.exit?.from ?? "" : e.location?.in ?? "";
  }
  return "";
}

/** Try from here for an entity: right before its first moment that needs
 * something, else simply in its room. */
export function tryEntity(id: string, index: FactIndex, rows: Map<string, EntityRow>): { room: string; facts: string[]; carry: string[] } {
  const m = index.moments.find((x) => x.entity === id && !x.file && (x.reads.length > 0) && x.kind !== "text");
  const from = m ? tryMoment(m.id, index) : { room: "", facts: [], carry: [] };
  return { ...from, room: from.room || roomOf(id, rows) };
}

/** What a room does to a fact: sets it, clears it, or needs it (set or
 * unset). Setting and clearing stay apart: a room that undoes a fact is
 * not where it happens. */
export interface Touch {
  sets: boolean;
  clears: boolean;
  reads: boolean;
}

/** The rooms where a fact is set, cleared or needed, for the Map's story
 * lens. */
export function roomsTouching(factId: string, index: FactIndex): Map<string, Touch> {
  const out = new Map<string, Touch>();
  for (const m of index.moments) {
    if (!m.room) continue;
    const sets = m.sets.includes(factId);
    const clears = m.clears.includes(factId);
    const reads = m.reads.includes(factId) || m.reads_not.includes(factId) || (m.tests ?? []).includes(factId);
    if (!sets && !clears && !reads) continue;
    const cur = out.get(m.room) ?? { sets: false, clears: false, reads: false };
    out.set(m.room, { sets: cur.sets || sets, clears: cur.clears || clears, reads: cur.reads || reads });
  }
  return out;
}
