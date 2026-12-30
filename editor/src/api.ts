// The editor server's API (internal/editor): the world as JSON, and
// writes of one entity at a time.

export type Json = null | boolean | number | string | Json[] | { [k: string]: Json };
export type Obj = { [k: string]: Json };

export type Component = { type: string; value: Obj };
export type Entity = { id: string; components: Component[] };
export type Problem = { entity?: string; text: string };

export type Field = {
  name: string;
  // string, bool, int, uint, float, enum, message, any or bytes.
  kind: string;
  list?: boolean;
  optional?: boolean;
  // A map's key kind; kind is then the value's.
  map?: string;
  message?: string;
  enum?: string;
  comment?: string;
  entity?: boolean;
  needs?: string[];
  among?: string;
  owned?: boolean;
  group?: boolean;
};
export type Message = { name: string; full_name: string; comment?: string; fields: Field[] };
export type ComponentType = Message & { package: string; many: boolean };
export type EnumVal = { name: string; number: number };
export type Schema = {
  components: ComponentType[];
  messages: Record<string, Message>;
  enums: Record<string, EnumVal[]>;
};

export type World = {
  id: string;
  file: string;
  entities: Entity[];
  schema: Schema | null;
  problems: Problem[];
  warnings: string[];
  // Packages with a card.tsx, each with a version that changes with it.
  cards: Record<string, string>;
};

async function send(method: string, url: string, body?: unknown): Promise<World> {
  const r = await fetch(url, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!r.ok) {
    throw new Error((await r.text()).trim() || `${r.status} ${r.statusText}`);
  }
  return (await r.json()) as World;
}

export const api = {
  world: () => send("GET", "/api/world"),
  save: (e: Entity) => send("PUT", `/api/entities/${encodeURIComponent(e.id)}`, { components: e.components }),
  create: (e: Entity, after: string) => send("POST", "/api/entities", { id: e.id, after, components: e.components }),
  remove: (id: string) => send("DELETE", `/api/entities/${encodeURIComponent(id)}`),
};
