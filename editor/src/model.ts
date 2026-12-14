// Pure helpers over the entity table. No React here, so they're unit tested.
import type { Entity, EntityRow, Field, Json, Kind, Schema, State } from "./api";

export const TEXT = "bellweather.world.v2.Text";

export function get(o: unknown, ...path: string[]): unknown {
  let v = o;
  for (const p of path) v = v && typeof v === "object" ? (v as Json)[p] : undefined;
  return v;
}

/** The name an author sees: the entity's name, else its id. */
export function label(row: EntityRow | undefined, rows?: Map<string, EntityRow>): string {
  if (!row) return "";
  const name = get(row.entity, "name", "value");
  if (typeof name === "string" && name.trim()) return name;
  if (row.kind === "exit" && rows) {
    const dir = get(row.entity, "exit", "direction") as string | undefined;
    const to = rows.get(get(row.entity, "exit", "to") as string);
    if (dir && to) return `${dir} to ${label(to)}`;
    if (dir) return dir;
  }
  return row.id;
}

/** Where an entity sits: its location, or for an exit the room it leaves. */
export function parentOf(row: EntityRow): string {
  if (row.kind === "exit") return (get(row.entity, "exit", "from") as string) ?? "";
  return (get(row.entity, "location", "in") as string) ?? "";
}

export interface Node {
  row: EntityRow;
  children: Node[];
}

export interface Outline {
  world: EntityRow[];
  zones: Node[];
  offstage: EntityRow[];
  /** Entities whose place doesn't exist or that have no valid kind, with
   * whatever is inside them. */
  unplaced: Node[];
}

const order: Record<string, number> = { room: 0, npc: 1, item: 2, exit: 3 };

export function outline(state: State): Outline {
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  const kids = new Map<string, EntityRow[]>();
  const out: Outline = { world: [], zones: [], offstage: [], unplaced: [] };
  const unplaced: EntityRow[] = [];
  for (const r of state.entities) {
    if (r.kind === "world") out.world.push(r);
    else if (r.kind === "zone") continue;
    else if (r.kind === "") unplaced.push(r);
    else {
      const p = parentOf(r);
      if (!p && (r.kind === "item" || r.kind === "npc")) out.offstage.push(r);
      else if (!rows.has(p)) unplaced.push(r);
      else kids.set(p, [...(kids.get(p) ?? []), r]);
    }
  }
  const build = (row: EntityRow, depth = 0): Node => ({
    row,
    children:
      depth > 8
        ? []
        : (kids.get(row.id) ?? [])
            .slice()
            .sort((a, b) => (order[a.kind] ?? 9) - (order[b.kind] ?? 9))
            .map((c) => build(c, depth + 1)),
  });
  out.zones = state.entities.filter((r) => r.kind === "zone").map((z) => build(z));
  out.unplaced = unplaced.map((r) => build(r));
  return out;
}

/** The components an author can still add to an entity. */
export function addable(row: EntityRow, schema: Schema): string[] {
  if (!row.kind) return [];
  return (schema.allowed[row.kind] ?? []).filter((c) => !schema.marks.includes(c) && !row.components.includes(c));
}

/** Entity kinds a ref field accepts, or [] for flag and dialogue refs. */
export function refKinds(ref: string | undefined): Kind[] {
  if (!ref || ref === "flag" || ref === "dialogue") return [];
  return ref.split(",") as Kind[];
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
        else if (refKinds(f.ref).length && item === id) out.push({ id: owner, path: p });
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
  if (value === undefined) {
    if (Array.isArray(o)) o.splice(last as number, 1);
    else delete (o as Json)[last as string];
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
  // File names such as hotel.textproto are not entity mentions.
  const text = problem.replace(/[\w./-]+\.textproto/g, " ");
  for (const word of text.split(/[^a-z0-9_-]+/)) if (ids.has(word) && !out.includes(word)) out.push(word);
  return out;
}

export const kindNames: Record<string, string> = {
  world: "World",
  zone: "Zone",
  room: "Room",
  exit: "Exit",
  item: "Item",
  npc: "NPC",
};

export function title(name: string): string {
  return name.charAt(0).toUpperCase() + name.slice(1).replace(/_/g, " ");
}
