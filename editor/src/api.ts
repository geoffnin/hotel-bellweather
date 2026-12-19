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
  flags: string[];
  /** The story state the world reads and sets, and where. */
  facts: FactIndex;
}

/** One piece of story state: a flag, a state key on an entity, or carrying
 * a thing (internal/editor/facts.go). */
export interface Fact {
  /** flag:NAME, state:ENTITY.KEY or item:ENTITY. */
  id: string;
  kind: "flag" | "state" | "item";
  name: string;
  entity?: string;
  /** What the engine does with it, such as setting `started`. */
  engine?: string;
  sets: string[];
  clears: string[];
  reads: string[];
  reads_not: string[];
  /** Moments that check it inside one branch of a workflow. */
  tests?: string[];
}

/** A place in the world that sets, clears or reads facts. */
export interface Moment {
  id: string;
  kind: string;
  label: string;
  entity?: string;
  file?: string;
  path?: string;
  room?: string;
  sets: string[];
  clears: string[];
  reads: string[];
  reads_not: string[];
  /** Facts checked inside a workflow's branches: they pick which way the
   * run goes, but the moment can start without them. */
  tests?: string[];
}

export interface FactIndex {
  facts: Fact[];
  moments: Moment[];
}

/** Where try-from-here starts a game. */
export interface TryFrom {
  room: string;
  facts: string[];
  carry: string[];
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
  /** The oneof the field belongs to: at most one of its fields is set. */
  oneof?: string;
}

export interface Schema {
  components: { name: string; message: string }[];
  rules: Record<string, { with: string[]; requires: string[] }>;
  templates: Template[];
  messages: Record<string, { fields: Field[] }>;
  enums: Record<string, string[]>;
  /** The markdown template a character's profile starts from. */
  profileSheet?: string;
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
  const entityChange = method !== "GET" && (path.startsWith("/api/entities") || path.startsWith("/api/dialogue"));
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

/** One line of a playtest's log: a command the player typed, a message the
 * game sent them, or why the game refused the command before it. */
export interface PlayEntry {
  seq: number;
  /** Milliseconds since the game started. */
  at: number;
  typed?: string;
  message?: PlayMessage;
  error?: { code: string; message: string };
  /** Who a message went to, when the editor only watches the game. */
  to?: string[];
  /** The editor's own line, such as how try-from-here started. */
  note?: string;
}

/** A message as the game sends it to a client (internal/protocol). */
export type PlayMessage = Json & { type: string; stream?: string; kind?: string; text?: string };

export interface PlayItem {
  id: string;
  name: string;
}

/** A picture of the running game (internal/game.Snapshot). */
export interface PlaySnapshot {
  now: number;
  elapsedMs: number;
  started: boolean;
  ending?: string;
  won?: boolean;
  /** Each placed entity and the entity it is in. */
  locations: Record<string, string>;
  players: { id: string; name: string; connected: boolean }[];
  flags: string[];
  /** States that hold, as "entity.state". */
  states: string[];
  runs: { owner: string; fibers: { id: number; steps: string[]; waiting?: string }[] }[];
  queued: Record<string, string[]>;
  timers: { at: number; entity: string; what: string }[];
  rapport: Record<string, number>;
  /** When the clock next has something to do, or 0. */
  next?: number;
}

/** One change the game made, and what caused it. */
export interface PlayHistory {
  seq: number;
  label: string;
  now: number;
  elapsedMs: number;
  /** subject is what a breakpoint watches: an entity id, flag:<name> or player:<id>. */
  changes: { subject: string; text: string }[];
  hit?: string[];
}

export interface PlayStatus {
  running: boolean;
  paused: boolean;
  /** Counts games started, so a new game's log replaces the old one's. */
  generation: number;
  world?: string;
  /** The revision of the working copy the game was started from. */
  revision?: number;
  game?: {
    phase: string;
    elapsedMs: number;
    self: { name: string };
    players: { id: string; name: string; room?: string }[];
    room: { id: string };
    items: PlayItem[] | null;
    inventory: PlayItem[] | null;
  };
  state?: PlaySnapshot;
  /** The game clock now, Unix milliseconds. */
  clock?: number;
  entries: PlayEntry[];
  history: PlayHistory[];
  breakpoints: string[];
  /** The history entry a breakpoint paused on, or -1. */
  hit: number;
  /** The game's invite code, and where the Godot client joins it. */
  code?: string;
  server?: string;
  /** The command that opens the Godot client (BELLWEATHER_CLIENT), or "". */
  client: string;
  /** The game is played in the Godot client; watching once the editor's
   * own player has left it to the client. */
  spectate: boolean;
  watching: boolean;
}

/** A change to the running game (not the world file). */
export interface PlayEdit {
  flag?: string;
  on?: boolean;
  entity?: string;
  set?: string;
  clear?: string;
  moveTo?: string;
  remove?: boolean;
}

/** A run file in the repository's playtest/runs folder. */
export interface BotProvider {
  name: string;
  keyEnv: string;
  hasKey: boolean;
  /** The key can come from a Connect button (OAuth) instead of .env. */
  connect?: boolean;
  /** The user is approving a Connect in the browser now. */
  connecting?: boolean;
}

export interface Settings {
  providers: BotProvider[];
  /** Where keys are saved. */
  envFile?: string;
  problem?: string;
}

export interface BotRunFile {
  file: string;
  name: string;
  groups: number;
  budget: number;
  speed: number;
  personas: string[];
  problem?: string;
  /** Some persona has a model to play with: a script, or a provider whose key is set. */
  ready: boolean;
}

export interface BotRow {
  group: number;
  name: string;
  persona: string;
  /** provider/model */
  model: string;
  turns: number;
  commands: number;
  refused: number;
  interrupts: number;
  notes: number;
  cost: number;
  stopped?: string;
  /** The bot's newest line. */
  last?: string;
}

export interface BotFeedLine {
  seq: number;
  /** Milliseconds since the run started. */
  at: number;
  group: number;
  bot: string;
  line: string;
}

export interface BotRun {
  id: number;
  file: string;
  started: string;
  /** The revision of the working copy the run plays. */
  revision: number;
  running: boolean;
  budget: number;
  spent: number;
  /** Models left out because their key isn't set. */
  skipped?: string[];
  bots: BotRow[];
  feed: BotFeedLine[];
  /** The results folder, once the run has finished. */
  dir?: string;
  /** report.md, once the run has finished. */
  report?: string;
  error?: string;
}

export interface BotStatus {
  setup: {
    /** The playtest folder found above the world, if any. */
    folder?: string;
    runs: BotRunFile[];
    /** Whether each provider's key is set; keys themselves never leave the editor. */
    providers: BotProvider[];
    problem?: string;
  };
  run?: BotRun;
}

export interface BotStart {
  file: string;
  /** 0 keeps the run file's value. */
  groups: number;
  budget: number;
  speed: number;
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
  /** A dialogue file's working copy. */
  dialogue: (file: string) => call<{ dialogue: Json }>("GET", `/api/dialogue?file=${encodeURIComponent(file)}`),
  /** Replaces a dialogue file's working copy; restore puts back an exact
   * earlier version (undo, redo). */
  updateDialogue: (file: string, dialogue: Json, restore = false) => call<State>("PUT", "/api/dialogue", { file, dialogue, restore }),
  /** Tries a phrase on the NPC who speaks a dialogue file: the topic the
   * game hears in it, and why. */
  hear: (file: string, phrase: string, known: string[], all: boolean) => call<Hearing>("POST", "/api/hear", { file, phrase, known, all }),
  /** Makes a starter dialogue file in the working copy; Save writes it. */
  newDialogue: (file: string) => call<State>("POST", "/api/dialogue/new", { file }),
  dialogueText: (file: string) => call<string>("GET", `/api/dialogue/text?file=${encodeURIComponent(file)}`),
  save: () => call<State>("POST", "/api/save"),
  /** The game being playtested, and its log after seq. */
  playtest: (after: number, history: number) => call<PlayStatus>("GET", `/api/playtest?after=${after}&history=${history}`),
  /** Starts a game of the working copy, unsaved edits included. */
  playStart: (name: string, breakpoints: string[], how: { paused?: boolean; lobby?: boolean; from?: TryFrom } = {}) => call<PlayStatus>("POST", "/api/playtest/start", { name, breakpoints, ...how }),
  /** Opens the Godot client, joined to the game. */
  playClient: (name: string) => call<PlayStatus>("POST", "/api/playtest/client", { name }),
  playPause: (paused: boolean) => call<PlayStatus>("POST", "/api/playtest/pause", { paused }),
  playStep: () => call<PlayStatus>("POST", "/api/playtest/step"),
  playEdit: (edit: PlayEdit) => call<PlayStatus>("POST", "/api/playtest/edit", edit),
  playBreakpoints: (breakpoints: string[]) => call<PlayStatus>("PUT", "/api/playtest/breakpoints", { breakpoints }),
  playCommand: (text: string) => call<{ ok: boolean }>("POST", "/api/playtest/command", { text }),
  playStop: () => call<PlayStatus>("POST", "/api/playtest/stop"),
  /** LLM bot runs: setup, and the current run with feed lines after seq. */
  bots: (after: number) => call<BotStatus>("GET", `/api/bots?after=${after}`),
  /** Starts bots playing the working copy, unsaved edits included. */
  botsStart: (req: BotStart) => call<BotStatus>("POST", "/api/bots/start", req),
  /** Stops the run; it still writes its report. */
  botsStop: () => call<BotStatus>("POST", "/api/bots/stop"),
  /** The editor's settings: for now, which AI providers have a key. */
  settings: () => call<Settings>("GET", "/api/settings"),
  /** Saves a provider's key to .env, or removes it when empty. The key is
   * never sent back. */
  settingsKey: (provider: string, key: string) => call<Settings>("POST", "/api/settings/key", { provider, key }),
  /** Starts a provider's Connect flow: the URL where the user approves it,
   * and whether the editor (the desktop app) already opened it. */
  settingsConnect: (provider: string) => call<{ url: string; opened: boolean }>("POST", "/api/settings/connect", { provider }),
  revert: () => call<State>("POST", "/api/revert"),
  /** A hosted judge's reading of a line's tone (editor only). */
  judge: (entity: string, text: string, player = false) => call<Judgment>("POST", "/api/profile/judge", { entity, text, player }),
  /** The local topic matcher the server ships with. */
  match: (entity: string, text: string) => call<TopicMatch>("POST", "/api/profile/match", { entity, text }),
  calibrate: (entity: string, cases: TopicCase[]) => call<Calibration>("POST", "/api/profile/calibrate", { entity, cases }),
  topicCases: (entity: string) => call<{ cases: TopicCase[]; file: string }>("GET", `/api/profile/cases?entity=${encodeURIComponent(entity)}`),
  saveTopicCases: (entity: string, cases: TopicCase[]) => call<{ cases: TopicCase[] }>("PUT", "/api/profile/cases", { entity, cases }),
  writeVariants: (req: WriteRequest) => call<{ drafts: Json[]; model: string }>("POST", "/api/profile/write", req),
  fill: (req: { entity: string; on: string; topic: string; points: number[][] }) => call<{ filled: Filled[]; model: string; judge: string }>("POST", "/api/profile/fill", req),
};

/** How an NPC took a phrase (game.Heard). rule is "id", "name", "name
 * end", "in phrase", "about you", or "" when it named nothing known. */
export interface Heard {
  phrase: string;
  topic: string;
  rule: string;
  word: string;
}

export interface Hearing extends Heard {
  speaker: string;
  /** The topic if the party knew every name, when that differs. */
  unknown?: Heard;
}

export interface AxisScore {
  axis: string;
  probabilities: number[];
  at: number;
  confidence: number;
}

export interface Judgment {
  axes: AxisScore[];
  model: string;
}

export interface TopicMatch {
  /** What the character does: answer the topic, ask which of choices was
   * meant, or answer with its fallback. */
  outcome: "answer" | "clarify" | "none";
  choices?: string[];
  topic: string;
  score: number;
  closest: string;
  /** How far the best topic is ahead of the next one. */
  margin: number;
  /** The counter-example or off-topic line that beat every topic. */
  blocked?: string;
  blockedScore?: number;
  others: { topic: string; score: number; example: string }[];
  matched: boolean;
  threshold: number;
  marginMin: number;
}

export interface TopicCase {
  says: string;
  topic: string;
  /** Topics the character must ask between. */
  between?: string[];
}

export type Expects = "match" | "clarify" | "nothing";

export interface CaseResult extends TopicCase {
  got: string;
  score: number;
  closest: string;
  outcome: TopicMatch["outcome"];
  choices?: string[];
  blocked?: string;
  expects: Expects;
  pass: boolean;
}

export interface Calibration {
  results: CaseResult[];
  model: string;
  match: number[];
  reject: number[];
  wrong: number;
  suggested: number;
  mistakes: number;
  passed: number;
}

export interface WriteRequest {
  entity: string;
  on: string;
  topic: string;
  at: number[];
  line: string;
  instruction: string;
  count: number;
  avoid: string[];
}

export interface Filled {
  at: number[];
  text: Json & { value: string };
  fit: number;
  axes?: AxisScore[];
  error?: string;
}
