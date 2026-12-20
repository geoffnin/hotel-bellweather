// Pure helpers over the entity table. No React here, so they're unit tested.
import type { Entity, EntityRow, Field, Json, Schema, State } from "./api";

export const TEXT = "bellweather.world.v2.Text";

export function get(o: unknown, ...path: string[]): unknown {
  let v = o;
  for (const p of path) v = v && typeof v === "object" ? (v as Json)[p] : undefined;
  return v;
}

/** The name an author sees: the entity's name, else for an exit its
 * direction and target, else its id. */
export function label(row: EntityRow | undefined, rows?: Map<string, EntityRow>): string {
  if (!row) return "";
  const name = get(row.entity, "name", "value");
  if (typeof name === "string" && name.trim()) return name;
  if (row.components.includes("exit")) {
    const dir = get(row.entity, "exit", "direction") as string | undefined;
    const to = rows?.get(get(row.entity, "exit", "to") as string);
    if (dir && to) return `${dir} to ${label(to)}`;
    if (dir) return dir;
  }
  return row.id;
}

/** Where an entity sits: its location, or for an exit the room it leaves. */
export function placeOf(row: EntityRow): string {
  if (row.components.includes("exit")) return (get(row.entity, "exit", "from") as string) ?? "";
  return (get(row.entity, "location", "in") as string) ?? "";
}

/** The icon of the entity's template, or a plain box. */
export function iconOf(row: EntityRow, schema: Schema): string {
  return schema.templates.find((t) => t.name === row.template)?.icon ?? "box";
}

/** Components that can join an entity's current ones. */
export function addable(row: { components: string[] }, schema: Schema): string[] {
  return schema.components
    .map((c) => c.name)
    .filter((c) => !row.components.includes(c) && row.components.every((have) => schema.rules[c]?.with.includes(have)));
}

/** Components a ref field accepts (an entity with any of them), ["*"] for
 * any entity, or [] for flag and dialogue refs. */
export function refAccepts(ref: string | undefined): string[] {
  if (!ref || ref === "flag" || ref === "dialogue") return [];
  if (ref === "entity") return ["*"];
  return ref.split(",");
}

/** Entities a ref field can point at. */
export function refOptions(state: State, ref: string | undefined): EntityRow[] {
  const accepts = refAccepts(ref);
  if (accepts.includes("*")) return state.entities;
  return state.entities.filter((r) => r.components.some((c) => accepts.includes(c)));
}

/** A spreadsheet query: has:x and -has:x filter by component, is:x by
 * template, anything else matches ids and names. */
export interface Query {
  has: string[];
  not: string[];
  /** Templates; "none" matches entities that match no template. */
  is: string[];
  /** is:problem: entities with an issue or named in the load error. */
  problem: boolean;
  /** is:unreviewed: entities with AI text no person has reviewed. */
  unreviewed: boolean;
  words: string[];
}

export function parseQuery(q: string): Query {
  const out: Query = { has: [], not: [], is: [], problem: false, unreviewed: false, words: [] };
  for (const t of q.trim().toLowerCase().split(/\s+/).filter(Boolean)) {
    if (t === "is:problem") out.problem = true;
    else if (t === "is:unreviewed") out.unreviewed = true;
    else if (t.startsWith("has:")) out.has.push(t.slice(4));
    else if (t.startsWith("-has:")) out.not.push(t.slice(5));
    else if (t.startsWith("is:")) out.is.push(t.slice(3));
    else out.words.push(t);
  }
  return out;
}

export function matches(row: EntityRow, q: Query, rows?: Map<string, EntityRow>, broken: string[] = []): boolean {
  if (!q.has.every((c) => row.components.includes(c))) return false;
  if (q.not.some((c) => row.components.includes(c))) return false;
  if (q.is.length && !q.is.includes(row.template || "none")) return false;
  if (q.problem && !row.issue && !broken.includes(row.id)) return false;
  if (q.unreviewed && !hasUnreviewedAI(row.entity)) return false;
  const hay = `${row.id} ${label(row, rows)}`.toLowerCase();
  return q.words.every((w) => hay.includes(w));
}

/** How many entities have each component. */
export function componentCounts(state: State): Record<string, number> {
  const out: Record<string, number> = {};
  for (const r of state.entities) for (const c of r.components) out[c] = (out[c] ?? 0) + 1;
  return out;
}

/** Text whose provenance says AI wrote or edited it and no human has
 * reviewed it, anywhere in an entity. */
export function hasUnreviewedAI(value: unknown): boolean {
  if (!value || typeof value !== "object") return false;
  if (Array.isArray(value)) return value.some(hasUnreviewedAI);
  const o = value as Json;
  const p = o.provenance as Json | undefined;
  if (p && typeof o.value === "string") {
    const origin = String(p.origin ?? "");
    if (origin.includes("AI") && !p.reviewed) return true;
  }
  return Object.values(o).some(hasUnreviewedAI);
}

/** A one-line summary of a component's settings for a spreadsheet cell. */
export function summary(entity: Entity, component: string, rows?: Map<string, EntityRow>): string {
  const v = entity[component] as Json | undefined;
  if (!v) return "";
  const name = (id: unknown) => label(rows?.get(id as string)) || String(id ?? "");
  switch (component) {
    case "location":
      return name(v.in);
    case "description":
      return String(get(v, "text", "value") ?? "");
    case "exit":
      return [v.from && name(v.from), v.direction && `${v.direction} →`, v.to && name(v.to)].filter(Boolean).join(" ");
    case "speech":
      return String(v.dialogue ?? "");
    case "usable":
      return ((v.actions as Json[]) ?? []).map((a) => String(a.command || a.verb || "").replace(/^VERB_/, "").toLowerCase()).join(", ");
    case "button":
      return String(v.value ?? "");
    case "state_machine":
      return ((v.states as Json[]) ?? []).map((s) => String(s.id ?? "")).join(" · ");
    case "behaviour":
      return ((v.handlers as Json[]) ?? []).map((h) => `on ${h.event}`).join(", ");
    case "clock":
      return String(get(v, "near", "value") ?? "");
    case "intro":
      return `${((v.lines as unknown[]) ?? []).length} lines`;
    case "spawn":
      return [v.start && `start ${name(v.start)}`, v.entry && `entry ${name(v.entry)}`].filter(Boolean).join(", ");
    default: {
      const n = Object.keys(v).length;
      return n ? `${n} setting${n === 1 ? "" : "s"}` : "";
    }
  }
}

export interface Usage {
  id: string;
  path: string;
}

/** Every place another entity points at id through a ref field. */
export function usages(state: State, schema: Schema, id: string): Usage[] {
  const out: Usage[] = [];
  const walk = (value: unknown, message: string, path: string, owner: string) => {
    const shape = schema.messages[message];
    if (!shape || !value || typeof value !== "object") return;
    for (const f of shape.fields) {
      const v = (value as Json)[f.name];
      if (v === undefined) continue;
      const each = f.repeated ? (v as unknown[]) : [v];
      each.forEach((item, i) => {
        const p = `${path}${path ? "." : ""}${f.name}${f.repeated ? `[${i}]` : ""}`;
        if (f.type === "message") walk(item, f.message!, p, owner);
        else if (refAccepts(f.ref).length && item === id) out.push({ id: owner, path: p });
      });
    }
  };
  for (const r of state.entities) if (r.id !== id) walk(r.entity, "bellweather.world.v2.Entity", "", r.id);
  return out;
}

/** An id made from a name: lower case, words joined by hyphens, unique. */
export function slug(name: string, taken: Set<string>): string {
  let base = name
    .toLowerCase()
    .normalize("NFKD")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  if (!/^[a-z]/.test(base)) base = `e-${base}`.replace(/-$/, "");
  let id = base;
  for (let n = 2; taken.has(id); n++) id = `${base}-${n}`;
  return id;
}

export const ID = /^[a-z][a-z0-9_-]*$/;

/** Sets a value at a path in a copy of an entity; undefined deletes it. */
/** A list index that setIn reads as "after the last entry", so an add made
 * while another is queued lands after it instead of on the same slot. */
export const APPEND = -1;

/** Marks a list entry for removal: setIn(entity, [...list, i], new Removal()). */
export class Removal {}

// List entries removed so far, in order, so a path made before a removal
// (an edit or another removal still queued behind it) can be moved to where
// its entry is now. Entries only move when an earlier one is removed: edits
// change contents, and adds go at the end.
let clock = 0;
const removals: { id: string; list: (string | number)[]; index: number; at: number }[] = [];

/**
 * Returns a mutation that sets path to value, for an entity edited through
 * the queue. Made now, it may run after earlier queued list removals; it
 * follows its entry to its new index, and does nothing if the entry is gone.
 */
export function edit(path: (string | number)[], value: unknown): (e: Entity) => Entity {
  const since = clock;
  return (e) => {
    const p = rebase(e.id, path, since);
    return p ? setIn(e, p, value) : e;
  };
}

/** Moves a path past list removals made after since; undefined if one of
 * them removed its entry. */
export function rebase(id: string, path: (string | number)[], since: number): (string | number)[] | undefined {
  const p = [...path];
  for (const r of removals) {
    if (r.at <= since || r.id !== id) continue;
    const n = r.list.length;
    if (p.length <= n || !r.list.every((k, i) => p[i] === k)) continue;
    const k = p[n];
    if (typeof k !== "number" || k === APPEND) continue;
    if (k === r.index) return undefined;
    if (k > r.index) p[n] = k - 1;
  }
  return p;
}

export function setIn(entity: Entity, path: (string | number)[], value: unknown): Entity {
  const copy = structuredClone(entity);
  let o: Json | unknown[] = copy;
  for (let i = 0; i < path.length - 1; i++) {
    const k = path[i];
    const next = (o as Json)[k as string];
    if (next === undefined || next === null) {
      (o as Json)[k as string] = typeof path[i + 1] === "number" ? [] : {};
    }
    o = (o as Json)[k as string] as Json;
  }
  const last = path[path.length - 1];
  if (Array.isArray(o) && typeof last === "number" && last !== APPEND && (value === undefined || value instanceof Removal)) {
    if (last < o.length) {
      o.splice(last, 1);
      removals.push({ id: entity.id, list: path.slice(0, -1), index: last, at: ++clock });
      if (removals.length > 500) removals.splice(0, removals.length - 500);
    }
  } else if (value instanceof Removal) {
    return copy;
  } else if (value === undefined) {
    delete (o as Json)[last as string];
  } else if (last === APPEND && Array.isArray(o)) {
    o.push(value);
  } else {
    (o as Json)[last as string] = value;
  }
  return copy;
}

/** The empty value a new field of this shape starts with. */
export function blank(f: Field, schema: Schema): unknown {
  if (f.type === "message") {
    const shape = schema.messages[f.message!];
    if (f.message === TEXT) return { value: "" };
    const o: Json = {};
    for (const sub of shape?.fields ?? []) if (sub.type === "message" && sub.message === TEXT && !sub.repeated) o[sub.name] = { value: "" };
    return o;
  }
  if (f.type === "bool") return false;
  if (f.type === "enum") return schema.enums[f.enum!]?.[1] ?? schema.enums[f.enum!]?.[0];
  if (f.type === "int" || f.type === "float") return 0;
  return "";
}

/** Entity ids mentioned in a loader error, so the UI can link them. */
export function mentioned(problem: string, state: State): string[] {
  const ids = new Set(state.entities.map((e) => e.id));
  const out: string[] = [];
  // File names such as world.textproto are not entity mentions.
  const text = problem.replace(/[\w./-]+\.textproto/g, " ");
  for (const word of text.split(/[^a-z0-9_-]+/)) if (ids.has(word) && !out.includes(word)) out.push(word);
  return out;
}

export function title(name: string): string {
  return name.charAt(0).toUpperCase() + name.slice(1).replace(/_/g, " ");
}

/** What several values have in common: the value where all are equal, and
 * for objects the common part of each key. Anything else (lists or scalars
 * that differ) is left out, so a form shows it empty. */
export function common(values: unknown[]): unknown {
  if (values.length === 0) return undefined;
  const first = JSON.stringify(values[0]);
  if (values.every((v) => JSON.stringify(v) === first)) return values[0];
  const isObj = (v: unknown) => v !== null && typeof v === "object" && !Array.isArray(v);
  if (!values.every(isObj)) return undefined;
  const out: Record<string, unknown> = {};
  const keys = new Set(values.flatMap((v) => Object.keys(v as object)));
  for (const k of keys) {
    const c = common(values.map((v) => (v as Record<string, unknown>)[k]));
    if (c !== undefined) out[k] = c;
  }
  return out;
}

/** A node of the hierarchy: an entity and what is in it. */
export interface TreeNode {
  row: EntityRow;
  children: TreeNode[];
}

/** The location hierarchy. Entities sit under the entity their location
 * names, exits under the room they lead from. roots holds what has no
 * place by nature (the world, zones); offstage what has no place yet;
 * lost what names a place that doesn't exist. */
export function hierarchy(state: State): { roots: TreeNode[]; offstage: TreeNode[]; lost: TreeNode[] } {
  const ids = new Set(state.entities.map((r) => r.id));
  const kids = new Map<string, EntityRow[]>();
  const roots: EntityRow[] = [];
  const offstage: EntityRow[] = [];
  const lost: EntityRow[] = [];
  for (const r of state.entities) {
    const parent = (get(r.entity, "location", "in") as string) || (get(r.entity, "exit", "from") as string) || "";
    if (parent && ids.has(parent) && parent !== r.id) kids.set(parent, [...(kids.get(parent) ?? []), r]);
    else if (parent) lost.push(r);
    else if (r.components.some((c) => c === "world" || c === "zone")) roots.push(r);
    else offstage.push(r);
  }
  const seen = new Set<string>();
  const node = (r: EntityRow): TreeNode => {
    seen.add(r.id);
    return { row: r, children: (kids.get(r.id) ?? []).filter((c) => !seen.has(c.id)).map(node) };
  };
  const out = { roots: roots.map(node), offstage: offstage.map(node), lost: lost.map(node) };
  // Anything in a loop of locations is reachable from no root: show it as lost.
  for (const r of state.entities) if (!seen.has(r.id)) out.lost.push(node(r));
  return out;
}

/** Entity ids in the order the tree shows them, skipping collapsed parts. */
export function flatten(nodes: TreeNode[], collapsed: Set<string>, out: string[] = []): string[] {
  for (const n of nodes) {
    out.push(n.row.id);
    if (!collapsed.has(n.row.id)) flatten(n.children, collapsed, out);
  }
  return out;
}
