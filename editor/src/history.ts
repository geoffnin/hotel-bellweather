// Undo and redo as pairs of API calls. Each step knows how to apply itself
// and how to reverse itself against the server's working copy.
import type { Entity, Removed } from "./api";

export type Step =
  | { type: "update"; id: string; before: Entity; after: Entity }
  | { type: "create"; id: string; req: { kind: string; id: string; name: string; in: string } }
  | { type: "delete"; id: string; removed: Removed };

export interface History {
  done: Step[];
  undone: Step[];
}

export const empty: History = { done: [], undone: [] };

const limit = 200;

export function push(h: History, s: Step): History {
  return { done: [...h.done, s].slice(-limit), undone: [] };
}

export function describe(s: Step): string {
  switch (s.type) {
    case "update":
      return `edit ${s.id}`;
    case "create":
      return `create ${s.id}`;
    case "delete":
      return `delete ${s.id}`;
  }
}
