// What an exit means, read once for every view: the Map, the Inspector's
// sheets and anything else that shows a passage. Two gates are different
// things in the game and must stay different here:
//   hidden: `requires` and `conditions` keep the passage out of sight
//     (from either side) until they hold;
//   locked: `traverse_if` leaves it in sight but closed until it holds,
//     and `blocked` is what players read when they try it.
// Pure helpers, unit tested.
import type { EntityRow } from "./api";
import { get } from "./model";

export interface Gate {
  /** A flag that must be set (`requires`), or "". */
  flag: string;
  /** Conditions that must all hold, as in the world file. */
  conditions: unknown[];
}

export interface Passage {
  exit: EntityRow;
  from: string;
  to: string;
  /** The word players type in `from`, and in `to` to come back. */
  direction: string;
  back: string;
  oneWay: boolean;
  /** Voices carry through it. */
  sound: boolean;
  /** Out of sight until this holds, or undefined. */
  hidden?: Gate;
  /** In sight but closed until this holds, or undefined. */
  locked?: Gate;
  /** The passage leads into a dock: it goes to whatever room is docked
   * there, and the engine keeps it locked while none is (an elevator's
   * door while the car is away). */
  intoDock: boolean;
  /** What players read when they try it while locked. */
  blocked: string;
}

const str = (v: unknown) => (typeof v === "string" ? v : "");
const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);

/** The passage an exit entity describes, or undefined for anything else.
 * rows, when given, tells docks from rooms. */
export function passageOf(r: EntityRow, rows?: Map<string, EntityRow>): Passage | undefined {
  if (!r.components.includes("exit")) return undefined;
  const ex = get(r.entity, "exit");
  const flag = str(get(ex, "requires"));
  const conditions = list(get(ex, "conditions"));
  const traverse = list(get(ex, "traverse_if"));
  const back = str(get(ex, "back"));
  return {
    exit: r,
    from: str(get(ex, "from")),
    to: str(get(ex, "to")),
    direction: str(get(ex, "direction")),
    back,
    oneWay: !back,
    sound: get(ex, "sound") === true,
    hidden: flag || conditions.length ? { flag, conditions } : undefined,
    locked: traverse.length ? { flag: "", conditions: traverse } : undefined,
    intoDock: [str(get(ex, "from")), str(get(ex, "to"))].some((id) => !!rows?.get(id)?.components.includes("dock")),
    blocked: str(get(ex, "blocked", "value")).trim(),
  };
}

/** Every passage between two places. */
export function passages(list: EntityRow[]): Passage[] {
  const rows = new Map(list.map((r) => [r.id, r]));
  const out: Passage[] = [];
  for (const r of list) {
    const p = passageOf(r, rows);
    if (p && p.from && p.to) out.push(p);
  }
  return out;
}
