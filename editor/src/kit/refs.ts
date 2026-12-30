import type { Entity, Json, Obj, Schema } from "../api";
import { shortName } from "../model";

// A reference is a string field's value that names another value, such
// as "$self.description.text": from the entity itself, pairs of component
// (in snake case) and field, following fields that hold entity ids.
export function isRef(v: unknown): v is string {
  return typeof v === "string" && v.startsWith("$");
}

export function snake(name: string): string {
  return name.replace(/([a-z0-9])([A-Z])/g, "$1_$2").toLowerCase();
}

export function componentOf(e: Entity | undefined, snakeName: string): Obj | undefined {
  return e?.components.find((c) => snake(shortName(c.type)) === snakeName)?.value;
}

// resolveRef follows a reference from the entity, as the loader does; it
// gives undefined where the path leads nowhere.
export function resolveRef(path: string, self: Entity, entities: Entity[]): Json | undefined {
  const tokens = path.slice(1).split(".");
  if (tokens[0] !== "self" || (tokens.length - 1) % 2 !== 0) {
    return undefined;
  }
  const byId = new Map(entities.map((e) => [e.id, e]));
  byId.set(self.id, self);
  let v: Json | undefined = self.id;
  const step = (x: Json | undefined, comp: string, field: string): Json | undefined => {
    if (typeof x === "string") {
      return componentOf(byId.get(x), comp)?.[field];
    }
    if (Array.isArray(x)) {
      return x.flatMap((y) => {
        const r = step(y, comp, field);
        return r === undefined ? [] : Array.isArray(r) ? r : [r];
      });
    }
    return undefined;
  };
  for (let i = 1; i < tokens.length; i += 2) {
    v = step(v, tokens[i], tokens[i + 1]);
  }
  return v;
}

// The steps a reference can take next from an entity: its components'
// fields, and whether each holds an entity id to follow further.
export function stepsFrom(e: Entity | undefined, schema: Schema): { comp: string; field: string; entity: boolean }[] {
  const out: { comp: string; field: string; entity: boolean }[] = [];
  for (const c of e?.components ?? []) {
    const t = schema.components.find((x) => x.full_name === c.type);
    for (const f of t?.fields ?? []) {
      if (f.kind === "string" && !f.map) {
        out.push({ comp: snake(shortName(c.type)), field: f.name, entity: !!f.entity });
      }
    }
  }
  return out;
}
