// Back and Forward: the trail of places the author has been, kept apart
// from Undo, which changes the world. A place is a workspace and what was
// selected in it.

export interface Place {
  ws: string;
  /** The selected entities. */
  sel: string[];
  /** A chosen object that isn't an entity: a fact or a moment. */
  focus: string;
  /** The dialogue file open in Dialogue. */
  talk: string;
}

export interface Nav {
  back: Place[];
  fwd: Place[];
  at?: Place;
  /** When `at` was recorded, in ms; 0 after Back or Forward. */
  when: number;
}

export const emptyNav: Nav = { back: [], fwd: [], when: 0 };

/** How many places Back remembers. */
export const LIMIT = 100;
/** Changes closer together than this in one workspace are one place:
 * stepping through rows with the arrow keys isn't a trail to walk back. */
export const QUICK = 400;

export function same(a: Place | undefined, b: Place | undefined): boolean {
  return !!a && !!b && a.ws === b.ws && a.focus === b.focus && a.talk === b.talk && a.sel.length === b.sel.length && a.sel.every((x, i) => x === b.sel[i]);
}

/** Records that the author is now at p. */
export function here(n: Nav, p: Place, now: number): Nav {
  if (same(n.at, p)) return n;
  if (!n.at) return { ...n, at: p, when: now };
  if (n.at.ws === p.ws && n.when && now - n.when < QUICK) return { ...n, at: p, when: now };
  return { back: [...n.back, n.at].slice(-LIMIT), fwd: [], at: p, when: now };
}

/** Steps back: the place to go to, and the trail after. */
export function back(n: Nav): { nav: Nav; to?: Place } {
  const to = n.back.at(-1);
  if (!to || !n.at) return { nav: n };
  return { nav: { back: n.back.slice(0, -1), fwd: [...n.fwd, n.at], at: to, when: 0 }, to };
}

/** Steps forward again after Back. */
export function forward(n: Nav): { nav: Nav; to?: Place } {
  const to = n.fwd.at(-1);
  if (!to || !n.at) return { nav: n };
  return { nav: { back: [...n.back, n.at], fwd: n.fwd.slice(0, -1), at: to, when: 0 }, to };
}
