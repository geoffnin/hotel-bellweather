import type { Component, ComponentType, Entity, Field, Json, Obj, Schema } from "./api";

// Short names of the standard components the tree and cards read.
export const NAMES = "std.names.Names";
export const PLACED = "std.placed.Placed";

export function comp(e: Entity | undefined, type: string): Obj | undefined {
  return e?.components.find((c) => c.type === type)?.value;
}

// What an entity is called in the editor: its Names name, else its id.
export function label(e: Entity | undefined): string {
  const n = comp(e, NAMES)?.name;
  return typeof n === "string" && n !== "" ? n : (e?.id ?? "");
}

export function placedIn(e: Entity): string {
  const v = comp(e, PLACED)?.in;
  return typeof v === "string" ? v : "";
}

export function shortName(type: string): string {
  return type.slice(type.lastIndexOf(".") + 1);
}

export type Node = { e: Entity; children: Node[] };
export type Group = { name: string; entities: Entity[] };
export type Tree = { roots: Node[]; offstage: Group[]; count: number };

// Components that say nothing about what kind of thing an entity is, so
// offstage entities aren't grouped by them.
const PLAIN = new Set([NAMES, "std.description.Description", PLACED, "std.listed.Listed"]);

// tree nests every entity under what it is Placed in, in file order. An
// entity that is Placed nowhere is a root if something is placed in it;
// otherwise it is offstage, grouped by its first telling component.
export function tree(entities: Entity[]): Tree {
  const byId = new Map(entities.map((e) => [e.id, e]));
  const kids = new Map<string, Entity[]>();
  for (const e of entities) {
    const p = placedIn(e);
    if (p !== "" && byId.has(p) && p !== e.id) {
      kids.set(p, [...(kids.get(p) ?? []), e]);
    }
  }
  const seen = new Set<string>();
  const node = (e: Entity): Node => {
    seen.add(e.id);
    return { e, children: (kids.get(e.id) ?? []).filter((c) => !seen.has(c.id)).map(node) };
  };
  const roots: Node[] = [];
  const groups = new Map<string, Entity[]>();
  for (const e of entities) {
    const p = placedIn(e);
    if (p !== "" && byId.has(p)) {
      continue;
    }
    if (kids.has(e.id)) {
      roots.push(node(e));
      continue;
    }
    const kind = e.components.find((c) => !PLAIN.has(c.type))?.type ?? "";
    const g = kind === "" ? "Other" : shortName(kind);
    groups.set(g, [...(groups.get(g) ?? []), e]);
  }
  // A cycle of Placed leaves entities unreached: show them at the top.
  for (const e of entities) {
    if (!seen.has(e.id) && placedIn(e) !== "" && byId.has(placedIn(e))) {
      roots.push(node(e));
    }
  }
  const offstage = [...groups].map(([name, es]) => ({ name, entities: es }));
  return { roots, offstage, count: entities.length };
}

// matches says whether an entity passes the filter: words match its id or
// name, and has:Name needs a component of that name.
export function matches(e: Entity, filter: string): boolean {
  for (const word of filter.toLowerCase().split(/\s+/).filter(Boolean)) {
    if (word.startsWith("has:")) {
      const want = word.slice(4);
      if (!e.components.some((c) => shortName(c.type).toLowerCase().startsWith(want))) {
        return false;
      }
    } else if (!e.id.toLowerCase().includes(word) && !label(e).toLowerCase().includes(word)) {
      return false;
    }
  }
  return true;
}

// keep filters a tree to the matching entities and the path to each.
export function keep(nodes: Node[], filter: string): Node[] {
  if (filter.trim() === "") {
    return nodes;
  }
  const out: Node[] = [];
  for (const n of nodes) {
    const children = keep(n.children, filter);
    if (children.length > 0 || matches(n.e, filter)) {
      out.push({ e: n.e, children });
    }
  }
  return out;
}

export function typeOf(schema: Schema, type: string): ComponentType | undefined {
  return schema.components.find((c) => c.full_name === type);
}

// The colour a component shows in, by its name; others take one from
// their package.
const COLOURS: Record<string, string> = {
  Names: "#a1a1aa", Description: "#94a3b8", Room: "#a78bfa", Location: "#71717a", Placed: "#d4d4d8",
  Mappable: "#2dd4bf", Exit: "#5eead4", Speaker: "#f472b6", StateMachine: "#60a5fa", Inventory: "#f59e0b",
  Listed: "#a3a3a3", Portable: "#fbbf24", Beat: "#c084fc", Glyph: "#14b8a6", World: "#34d399", Timer: "#4ade80",
};
const SPARE = ["#fb923c", "#f87171", "#e879f9", "#38bdf8", "#a3e635", "#facc15"];

export function colour(type: string): string {
  const n = shortName(type);
  if (COLOURS[n]) {
    return COLOURS[n];
  }
  const pkg = type.split(".").slice(0, -1).join(".");
  let h = 0;
  for (const ch of pkg) {
    h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  }
  return SPARE[h % SPARE.length];
}

// The value a field shows when the component doesn't set it.
export function zero(f: Field, schema: Schema): Json {
  if (f.map) {
    return {};
  }
  if (f.list) {
    return [];
  }
  switch (f.kind) {
    case "string":
    case "bytes":
      return "";
    case "bool":
      return false;
    case "int":
    case "uint":
    case "float":
      return 0;
    case "enum":
      return schema.enums[f.enum ?? ""]?.[0]?.name ?? "";
    default:
      return null;
  }
}

// summary is one line that says what a message holds, for a folded item.
export function summary(v: Json, max = 90): string {
  const parts: string[] = [];
  const walk = (x: Json) => {
    if (typeof x === "string" && x !== "") {
      parts.push(x);
    } else if (Array.isArray(x)) {
      x.forEach(walk);
    } else if (x && typeof x === "object") {
      for (const [k, y] of Object.entries(x)) {
        if (k !== "@type") {
          walk(y);
        }
      }
    }
  };
  walk(v);
  const s = parts.join(" · ");
  return s.length > max ? s.slice(0, max - 1) + "…" : s;
}

// valuesAt reads the strings at a dotted path in a component (an among
// field's list, such as states.name).
export function valuesAt(v: Json, path: string): string[] {
  let cur: Json[] = [v];
  for (const key of path.split(".")) {
    const next: Json[] = [];
    for (const x of cur) {
      const y = x && typeof x === "object" && !Array.isArray(x) ? x[key] : undefined;
      if (Array.isArray(y)) {
        next.push(...y);
      } else if (y !== undefined) {
        next.push(y);
      }
    }
    cur = next;
  }
  return cur.filter((x): x is string => typeof x === "string" && x !== "");
}

// The entities a field may name: those with every component it needs.
export function candidates(entities: Entity[], needs: string[] | undefined): Entity[] {
  if (!needs || needs.length === 0) {
    return entities;
  }
  return entities.filter((e) => needs.every((n) => e.components.some((c) => shortName(c.type) === n)));
}

export function sameEntity(a: Entity, b: Entity): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

export function newComponent(t: ComponentType): Component {
  return { type: t.full_name, value: {} };
}
