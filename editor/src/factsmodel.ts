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
  if (!f.reads.length && !f.reads_not.length) return "Nothing reads it";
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
  visit(moments.get(momentId));
  return out;
}

/** Whether a fact matters beyond its own entity: something else sets or
 * reads it. A switch that only changes its own description is local. */
export function crosses(f: Fact, index: FactIndex): boolean {
  if (f.engine && f.reads.length) return true;
  const moments = new Map(index.moments.map((m) => [m.id, m]));
  const owners = new Set<string>();
  if (f.entity) owners.add(f.entity);
  for (const id of [...f.sets, ...f.clears, ...f.reads, ...f.reads_not]) {
    const m = moments.get(id);
    if (m && m.kind !== "engine") owners.add(m.entity || m.file || "");
  }
  return owners.size > 1;
}

export interface GraphNode {
  id: string;
  kind: "fact" | "moment" | "text";
  label: string;
  sub: string;
  x: number;
  y: number;
  w: number;
  /** For a moment, its kind (action, exit, line…); for a fact, its kind. */
  type: string;
  /** For a text node, the fact whose text readers it stands for. */
  fact?: string;
  warn?: string;
}

export interface GraphEdge {
  from: string;
  to: string;
  role: "sets" | "clears" | "reads" | "reads_not";
  /** Goes back against the flow, closing a loop. */
  back: boolean;
}

export const COL = 228;
export const ROW = 58;
export const NODE_H = 40;

/** Lays out the story graph: moments that set facts, the facts, and the
 * moments that need them, flowing left to right. Text a fact changes is
 * gathered into one node per fact. Local facts are left out unless all. */
export function storyGraph(index: FactIndex, rows: Map<string, EntityRow>, all = false): { nodes: GraphNode[]; edges: GraphEdge[]; width: number; height: number } {
  const facts = index.facts.filter((f) => all || crosses(f, index));
  const shown = new Set(facts.map((f) => f.id));
  const momentById = new Map(index.moments.map((m) => [m.id, m]));
  const nodes = new Map<string, GraphNode>();
  const edges: Omit<GraphEdge, "back">[] = [];
  const momentNode = (m: Moment) => {
    if (!nodes.has(m.id)) {
      const where = m.room && m.room !== m.entity ? label(rows.get(m.room)) || m.room : "";
      nodes.set(m.id, { id: m.id, kind: "moment", type: m.kind, label: m.label, sub: [kindWord[m.kind] ?? m.kind, where].filter(Boolean).join(" · "), x: 0, y: 0, w: 188 });
    }
    return m.id;
  };
  for (const f of facts) {
    nodes.set(f.id, { id: f.id, kind: "fact", type: f.kind, label: factName(f, rows), sub: f.engine ?? "", x: 0, y: 0, w: 168, warn: factWarning(f) || undefined });
    for (const role of ["sets", "clears"] as const) {
      for (const id of f[role]) {
        const m = momentById.get(id);
        if (m) edges.push({ from: momentNode(m), to: f.id, role });
      }
    }
    const texts: Moment[] = [];
    for (const role of ["reads", "reads_not"] as const) {
      for (const id of f[role]) {
        const m = momentById.get(id);
        if (!m) continue;
        if (m.kind === "text") {
          if (!texts.includes(m)) texts.push(m);
          continue;
        }
        edges.push({ from: f.id, to: momentNode(m), role });
      }
    }
    if (texts.length) {
      const id = "text:" + f.id;
      const names = [...new Set(texts.map((m) => label(rows.get(m.entity ?? "")) || m.entity))];
      nodes.set(id, { id, kind: "text", type: "text", fact: f.id, label: names.slice(0, 3).join(", ") + (names.length > 3 ? ` +${names.length - 3}` : ""), sub: `text changes · ${texts.length}`, x: 0, y: 0, w: 188 });
      edges.push({ from: f.id, to: id, role: "reads" });
    }
  }
  // Moments only reached through hidden facts still show if they touch a
  // shown one; drop edges to hidden facts.
  const kept = edges.filter((e) => (nodes.has(e.from) && nodes.has(e.to)) && (shown.has(e.from) || shown.has(e.to)));

  // Break loops with a depth-first search: an edge to a node still on the
  // stack goes back.
  const out = new Map<string, string[]>();
  for (const e of kept) out.set(e.from, [...(out.get(e.from) ?? []), e.to]);
  const state = new Map<string, 1 | 2>();
  const back = new Set<string>();
  const ids = [...nodes.keys()];
  const visit = (id: string) => {
    state.set(id, 1);
    for (const to of out.get(id) ?? []) {
      if (state.get(to) === 1) back.add(id + ">" + to);
      else if (!state.has(to)) visit(to);
    }
    state.set(id, 2);
  };
  for (const id of ids) if (!state.has(id)) visit(id);
  const flow = kept.filter((e) => !back.has(e.from + ">" + e.to));

  // Longest path from the sources gives each node its column.
  const rank = new Map<string, number>(ids.map((id) => [id, 0]));
  for (let pass = 0; pass < ids.length; pass++) {
    let moved = false;
    for (const e of flow) {
      const r = rank.get(e.from)! + 1;
      if (r > rank.get(e.to)!) {
        rank.set(e.to, r);
        moved = true;
      }
    }
    if (!moved) break;
  }
  // Pull each source right, next to what it feeds, so setters sit beside
  // their facts rather than all in the first column.
  for (const id of ids) {
    const next = flow.filter((e) => e.from === id).map((e) => rank.get(e.to)!);
    const prev = flow.some((e) => e.to === id);
    if (!prev && next.length) rank.set(id, Math.max(0, Math.min(...next) - 1));
  }
  const columns: string[][] = [];
  for (const id of ids) (columns[rank.get(id)!] ??= []).push(id);
  // Order each column by where its inputs sit, then place.
  const y = new Map<string, number>();
  columns.forEach((col, c) => {
    const key = (id: string) => {
      const ins = flow.filter((e) => e.to === id).map((e) => y.get(e.from)).filter((v): v is number => v !== undefined);
      return ins.length ? ins.reduce((a, b) => a + b, 0) / ins.length : Number.MAX_SAFE_INTEGER;
    };
    if (c > 0) col.sort((a, b) => key(a) - key(b) || a.localeCompare(b));
    col.forEach((id, i) => {
      y.set(id, i);
      const n = nodes.get(id)!;
      n.x = 16 + c * COL;
      n.y = 16 + i * ROW;
    });
  });
  const list = [...nodes.values()];
  const width = Math.max(320, ...list.map((n) => n.x + n.w + 16));
  const height = Math.max(200, ...list.map((n) => n.y + NODE_H + 16));
  return { nodes: list, edges: kept.map((e) => ({ ...e, back: back.has(e.from + ">" + e.to) })), width, height };
}

const kindWord: Record<string, string> = {
  action: "action",
  exit: "passage",
  text: "text",
  name: "name",
  line: "dialogue",
  question: "dialogue",
  handler: "workflow",
  activity: "workflow",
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

/** The rooms where a fact is set or needed, for the Map's story lens. */
export function roomsTouching(factId: string, index: FactIndex): Map<string, { sets: boolean; reads: boolean }> {
  const out = new Map<string, { sets: boolean; reads: boolean }>();
  for (const m of index.moments) {
    if (!m.room) continue;
    const sets = m.sets.includes(factId) || m.clears.includes(factId);
    const reads = m.reads.includes(factId) || m.reads_not.includes(factId);
    if (!sets && !reads) continue;
    const cur = out.get(m.room) ?? { sets: false, reads: false };
    out.set(m.room, { sets: cur.sets || sets, reads: cur.reads || reads });
  }
  return out;
}
