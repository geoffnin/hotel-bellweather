// The editor's API, served by cmd/world-editor (internal/editor/server.go).

/** An entity as protojson with the schema's field names. */
export type Json = { [key: string]: unknown };
export type Entity = Json & { id: string };

export interface EntityRow {
  id: string;
  file: string;
  kind: Kind | "";
  kind_error?: string;
  components: string[];
  entity: Entity;
}

export type Kind = "world" | "zone" | "room" | "exit" | "item" | "npc";

export interface State {
  world: string;
  author: string;
  revision: number;
  problem: string;
  files: { path: string; dirty: boolean }[];
  entities: EntityRow[];
  dialogues: string[];
  flags: string[];
}

export interface Field {
  name: string;
  type: "string" | "bool" | "int" | "float" | "enum" | "message";
  repeated?: boolean;
  message?: string;
  enum?: string;
  ref?: string;
}

export interface Schema {
  components: { name: string; message: string }[];
  marks: string[];
  allowed: Record<string, string[]>;
  messages: Record<string, { fields: Field[] }>;
  enums: Record<string, string[]>;
}

export interface Removed {
  file: string;
  index: number;
  entity: Entity;
}

export class ApiError extends Error {
  constructor(message: string, readonly state?: State) {
    super(message);
  }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: { "X-Bellweather-Editor": "1", ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  let data: unknown = text;
  try {
    data = JSON.parse(text);
  } catch {
    // Plain text, such as an entity's textproto.
  }
  if (!res.ok) {
    const d = data as { error?: string; state?: State };
    throw new ApiError(d?.error ?? `${res.status} ${res.statusText}`, d?.state);
  }
  return data as T;
}

export const api = {
  schema: () => call<Schema>("GET", "/api/schema"),
  state: () => call<State>("GET", "/api/state"),
  update: (e: Entity) => call<State>("PUT", `/api/entities/${encodeURIComponent(e.id)}`, e),
  /** Puts back an exact earlier version (undo, redo): no provenance stamp. */
  restoreVersion: (e: Entity) => call<State>("PUT", `/api/entities/${encodeURIComponent(e.id)}?restore=1`, e),
  create: (req: { kind: string; id: string; name: string; in: string }) => call<State>("POST", "/api/entities", req),
  restore: (r: Removed) => call<State>("POST", "/api/entities", { restore: r }),
  remove: (id: string) => call<{ state: State; removed: Removed }>("DELETE", `/api/entities/${encodeURIComponent(id)}`),
  text: (id: string) => call<string>("GET", `/api/entities/${encodeURIComponent(id)}/text`),
  save: () => call<State>("POST", "/api/save"),
  revert: () => call<State>("POST", "/api/revert"),
};
