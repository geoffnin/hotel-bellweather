// The Dialogue workspace's chat: what the author sets up, how a message in
// the chat box becomes the command a player would type, and the flags and
// topics a dialogue file can use. The game itself answers (POST /api/talk).
import type { Json, TalkTurn } from "./api";

/** How a chat message is said: a tone the game knows, or a raw command. */
export type Mode = "talk" | "ask" | "charm" | "press" | "show" | "command";
export const MODES: Mode[] = ["talk", "ask", "charm", "press", "show", "command"];

export interface Setup {
  npc: string;
  rapport: number;
  flags: string[];
  carrying: string[];
  topics: string[];
}

export interface Chat {
  setup: Setup;
  typed: string[];
}

/** The command a player would type to say text to the NPC in a mode. */
export function compose(mode: Mode, npc: string, text: string): string {
  const t = text.trim();
  switch (mode) {
    case "talk":
      return `talk ${npc}`;
    case "show":
      return t ? `show ${t} to ${npc}` : "";
    case "command":
      return t;
    default:
      return t ? `${mode} ${npc} ${t}` : `${mode} ${npc}`;
  }
}

const flagKeys = new Set(["flags", "not_flags", "sets", "when_flag"]);

/** Every flag a dialogue file tests or sets, sorted. */
export function dialogueFlags(d: Json): string[] {
  const out = new Set<string>();
  const walk = (v: unknown, key = "") => {
    if (Array.isArray(v)) v.forEach((x) => walk(x, key));
    else if (v && typeof v === "object") for (const [k, x] of Object.entries(v)) walk(x, k);
    else if (typeof v === "string" && v && flagKeys.has(key)) out.add(v);
  };
  walk(d);
  return [...out].sort();
}

/** The topics a file's lines answer or mention, sorted. */
export function dialogueTopics(d: Json): string[] {
  const out = new Set<string>();
  for (const l of (d.lines as Json[] | undefined) ?? []) {
    if (l.topic) out.add(String(l.topic));
    for (const f of ["text", "again", "overheard"]) {
      const v = (l[f] as Json | undefined)?.value;
      if (typeof v === "string") for (const m of v.matchAll(/\{([a-z][a-z0-9_-]*)\}/g)) if (m[1] !== "asker") out.add(m[1]);
    }
  }
  return [...out].sort();
}

/** Turns a list member on or off, keeping it sorted. */
export function toggle(list: string[], x: string, on: boolean): string[] {
  const s = new Set(list);
  if (on) s.add(x);
  else s.delete(x);
  return [...s].sort();
}

/** Whether a reply fell back: a topic-line NPC answered with no topic. */
export function gap(t: TalkTurn): boolean {
  if (/^talk\b/.test(t.typed)) return false;
  return t.said.some((e) => e.kind === "dialogue" && typeof e.data?.line === "number" && !e.data.topic);
}
