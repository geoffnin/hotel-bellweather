// The editor's API, served by cmd/world-editor (internal/editor/server.go).

/** An entity as protojson with the schema's field names. */
export type Json = { [key: string]: unknown };
export type Entity = Json & { id: string };

export interface EntityRow {
  id: string;
  /** The first template the components match, for the icon; "" if none. */
  template: string;
  components: string[];
  /** Why the components aren't a supported combination, if they aren't. */
  issue?: string;
  entity: Entity;
}

export interface State {
  world: string;
  author: string;
  revision: number;
  problem: string;
  dirty: boolean;
  entities: EntityRow[];
  dialogues: string[];
  textTables?: string[];
  dialogueViews?: Record<string, {
    questions?: { id: string; reply?: { value: string }; variant?: { when_flag: string; reply?: { value: string } }; sets?: string }[];
    clarifications?: { questions?: string[]; phrasings?: { value: string }[] }[];
  }>;
  flags: string[];
}

export interface Template {
  name: string;
  label: string;
  icon: string;
  match: string[];
  /** Components the place a new one goes must have; "" goes nowhere. */
  in?: string;
  in_label?: string;
  offstage?: boolean;
  create: boolean;
  /** Components a new entity from it starts with. */
  starts: string[];
  hint: string;
}

export interface NewEntityRequest {
  template: string;
  id: string;
  name: string;
  in: string;
  /** A room drawn on the Map: its cell. */
  plot?: { x: number; y: number };
  /** An exit drawn on the Map: where it leads and its words. */
  exit?: { to: string; direction: string; back: string };
}

export interface Field {
  name: string;
  type: "string" | "bool" | "int" | "float" | "enum" | "message";
  repeated?: boolean;
  optional?: boolean;
  message?: string;
  enum?: string;
  ref?: string;
}

export interface Schema {
  components: { name: string; message: string }[];
  rules: Record<string, { with: string[]; requires: string[] }>;
  templates: Template[];
  messages: Record<string, { fields: Field[] }>;
  enums: Record<string, string[]>;
}

export interface Removed {
  index: number;
  entity: Entity;
}

export class ApiError extends Error {
  constructor(message: string, readonly state?: State) {
    super(message);
  }
}

/** The revision of the last state this page received. Entity changes send
 * it, so the server refuses one made from a view another tab has
 * outdated. */
let seen: number | undefined;

function noteRevision(data: unknown) {
  const d = data as { revision?: unknown; state?: { revision?: unknown } } | null;
  const rev = d?.revision ?? d?.state?.revision;
  if (typeof rev === "number") seen = rev;
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const entityChange = method !== "GET" && path.startsWith("/api/entities");
  const res = await fetch(path, {
    method,
    headers: {
      "X-Bellweather-Editor": "1",
      ...(body === undefined ? {} : { "Content-Type": "application/json" }),
      ...(entityChange && seen !== undefined ? { "X-Bellweather-Revision": String(seen) } : {}),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  let data: unknown = text;
  try {
    data = JSON.parse(text);
  } catch {
    // Plain text, such as an entity's textproto.
  }
  noteRevision(data);
  if (!res.ok) {
    const d = data as { error?: string; state?: State };
    throw new ApiError(d?.error ?? `${res.status} ${res.statusText}`, d?.state);
  }
  return data as T;
}

export const api = {
  schema: () => call<Schema>("GET", "/api/schema"),
  state: () => call<State>("GET", "/api/state"),
  /** Replaces entities, all or none. */
  update: (es: Entity[]) => call<State>("PUT", "/api/entities", { entities: es }),
  /** Puts back exact earlier versions (undo, redo): no provenance stamp. */
  restoreVersions: (es: Entity[]) => call<State>("PUT", "/api/entities", { entities: es, restore: true }),
  create: (req: NewEntityRequest) => call<State>("POST", "/api/entities", req),
  /** Puts deleted entities back, all or none, in the order given. */
  restore: (rs: Removed[]) => call<State>("POST", "/api/entities", { restore: rs }),
  /** Deletes entities, all or none; removed is in the order they came out. */
  remove: (ids: string[]) => call<{ state: State; removed: Removed[] }>("POST", "/api/entities/delete", { ids }),
  text: (ids: string[]) => call<string>("GET", `/api/text?${ids.map((id) => `id=${encodeURIComponent(id)}`).join("&")}`),
  /** Suggested plots for unplaced rooms, from their exits. Changes nothing. */
  placement: () => call<{ plots: Record<string, { x: number; y: number }> }>("GET", "/api/placement"),
  save: () => call<State>("POST", "/api/save"),
  revert: () => call<State>("POST", "/api/revert"),
};
