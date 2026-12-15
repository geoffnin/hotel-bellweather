// Undo and redo as pairs of API calls. Each step knows how to apply itself
// and how to reverse itself against the server's working copy.
import type { Entity, NewEntityRequest, Removed } from "./api";

export type Step =
  /** One edit, or one batch edit across several rows. */
  | { type: "update"; before: Entity[]; after: Entity[] }
  /** removed is set once undone, so redo restores that exact entity. */
  | { type: "create"; id: string; req: NewEntityRequest; removed?: Removed[] }
  /** Removed entities, in the order they were deleted. */
  | { type: "delete"; removed: Removed[] };

export interface History {
  done: Step[];
  undone: Step[];
}

export const empty: History = { done: [], undone: [] };

const limit = 200;

export function push(h: History, s: Step): History {
  return { done: [...h.done, s].slice(-limit), undone: [] };
}

function names(ids: string[]): string {
  return ids.length === 1 ? ids[0] : `${ids.length} entities`;
}

export function describe(s: Step): string {
  switch (s.type) {
    case "update":
      return `edit ${names(s.after.map((e) => e.id))}`;
    case "create":
      return `create ${s.id}`;
    case "delete":
      return `delete ${names(s.removed.map((r) => r.entity.id))}`;
  }
}

/** The ids a step touched, to select them again after undo or redo. */
export function touched(s: Step): string[] {
  switch (s.type) {
    case "update":
      return s.after.map((e) => e.id);
    case "create":
      return [s.id];
    case "delete":
      return s.removed.map((r) => r.entity.id);
  }
}
