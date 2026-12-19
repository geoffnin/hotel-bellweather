// What the Playtest workspace shows of a game's log: the transcript a player
// would read, and the full message log beside it.
import type { PlayEntry } from "./api";

export interface Line {
  seq: number;
  /** typed: the player's command; command and world: the game's two text
   * streams, as the client splits them; error: a refused command. */
  kind: "typed" | "command" | "world" | "error" | "setup";
  text: string;
}

/** The lines a player reads, in order: events and refusals, not panes. */
export function transcript(entries: PlayEntry[]): Line[] {
  const out: Line[] = [];
  for (const e of entries) {
    if (e.typed !== undefined) out.push({ seq: e.seq, kind: "typed", text: e.typed });
    else if (e.note) out.push({ seq: e.seq, kind: "setup", text: e.note });
    else if (e.error) out.push({ seq: e.seq, kind: "error", text: e.error.message });
    else if (e.message?.type === "event" && e.message.text) {
      out.push({ seq: e.seq, kind: e.message.stream === "world" ? "world" : "command", text: e.message.text });
    }
  }
  return out;
}

export interface LogRow {
  seq: number;
  time: string;
  /** What the entry is: "typed", "error", a pane's type, or event's stream and kind. */
  label: string;
  /** "event", "pane", "typed" or "error", for filtering and colour. */
  group: "event" | "pane" | "typed" | "error";
  text: string;
}

export function logRow(e: PlayEntry): LogRow {
  const time = clock(e.at);
  if (e.typed !== undefined) return { seq: e.seq, time, label: "typed", group: "typed", text: e.typed };
  if (e.note) return { seq: e.seq, time, label: "editor", group: "typed", text: e.note };
  if (e.error) return { seq: e.seq, time, label: e.error.code, group: "error", text: e.error.message };
  const m = e.message ?? { type: "?" };
  const to = e.to?.length ? `→ ${e.to.join(", ")} · ` : "";
  if (m.type === "event") {
    const label = to + ([m.stream, m.kind].filter(Boolean).join(" · ") || "event");
    return { seq: e.seq, time, label, group: "event", text: m.text ?? "" };
  }
  return { seq: e.seq, time, label: to + m.type, group: "pane", text: paneSummary(m) };
}

/** A one-line summary of a pane message. */
function paneSummary(m: Record<string, unknown>): string {
  switch (m.type) {
    case "room": {
      const names = (xs: unknown) => (Array.isArray(xs) ? xs.map((x) => (x as { name?: string; dir?: string }).name ?? (x as { dir?: string }).dir).join(", ") : "");
      return [m.name as string, names(m.exits) && `exits ${names(m.exits)}`, names(m.people) && `people ${names(m.people)}`, names(m.things) && `things ${names(m.things)}`].filter(Boolean).join(" · ");
    }
    case "map":
      return `${m.map ?? ""}${m.floor ? ` / ${m.floor}` : ""} · here ${m.here ?? ""} · ${Object.keys((m.nodes as object) ?? {}).length} rooms known`;
    case "vocab":
      return `${Object.keys((m.verbs as object) ?? {}).length} verbs · ${Object.keys((m.targets as object) ?? {}).join(", ")}`;
    default:
      return "";
  }
}

/** m:ss from milliseconds. */
export function clock(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** Appends newer entries to a log, ignoring ones it already has. */
export function merge<T extends { seq: number }>(log: T[], more: T[], cap = 5000): T[] {
  const last = log.at(-1)?.seq ?? -1;
  const fresh = more.filter((e) => e.seq > last);
  if (!fresh.length) return log;
  const out = [...log, ...fresh];
  return out.length > cap ? out.slice(out.length - cap) : out;
}

/** "in 2.5s", "now" or "2.5s ago", from a time and the clock. */
export function relative(at: number, clockMs: number): string {
  const d = at - clockMs;
  if (Math.abs(d) < 50) return "now";
  const s = Math.abs(d) / 1000;
  const text = s < 60 ? `${s.toFixed(s < 10 ? 1 : 0)}s` : clock(Math.abs(d));
  return d > 0 ? `in ${text}` : `${text} ago`;
}

/** The subjects the newest history entry changed, to highlight them. */
export function lately(history: { changes: { subject: string }[] }[]): Set<string> {
  return new Set(history.at(-1)?.changes.map((c) => c.subject).filter(Boolean) ?? []);
}

/** Where things are: each placed entity with its place, players first,
 * then by place and id. Players are named by their names. */
export function placements(locations: Record<string, string>, players: { id: string; name: string }[]): { id: string; name?: string; in: string }[] {
  const names = new Map(players.map((p) => [p.id, p.name]));
  return Object.entries(locations)
    .map(([id, at]) => ({ id, name: names.get(id), in: at }))
    .sort((a, b) => Number(!a.name) - Number(!b.name) || a.in.localeCompare(b.in) || a.id.localeCompare(b.id));
}

/** Adds or removes a breakpoint. */
export function toggle(list: string[], subject: string): string[] {
  return list.includes(subject) ? list.filter((x) => x !== subject) : [...list, subject];
}
