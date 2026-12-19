// Following the thread: what an object affects and what it depends on, a
// few steps out each way. Cause is read from the relationship index (each
// link says which way it runs) and from the workflow wiring (who sends
// what to whom, including the buttons a listening query finds).
import type { Link } from "./api";
import type { Wire } from "./logicmodel";

/** One step of cause: from acts on to. */
export interface Cause {
  from: string;
  to: string;
  /** Reads from from to to ("sets", "reveals", "is needed by"). */
  verb: string;
  /** Reads from to back to from ("is set by", "needs"). */
  back: string;
  /** The fact the step goes through, for an effect. */
  via?: string;
}

// Words that read as a phrase after "which". A passive heading ("set by")
// takes "is"; a few headings say better what they mean in a sentence.
const sayAs: Record<string, string> = { "ways in": "is reached through", marks: "marks", hears: "hears" };
export function phrase(words: string): string {
  if (sayAs[words]) return sayAs[words];
  return / by$/.test(words) && !/^is /.test(words) ? `is ${words}` : words;
}

/** Every step of cause in a world, strongest first: effects through a
 * fact, then the facts set and needed, then references, then sends. */
export function causes(links: Link[], wires: Wire[]): Cause[] {
  const out: Cause[] = [];
  const seen = new Set<string>();
  const add = (c: Cause) => {
    if (!c.from || !c.to || c.from === c.to) return;
    const k = `${c.from}\u0000${c.to}`;
    if (seen.has(k)) return;
    seen.add(k);
    out.push(c);
  };
  const rank = { effect: 0, fact: 1, ref: 2 } as const;
  for (const l of [...links].sort((a, b) => rank[a.kind] - rank[b.kind])) {
    if (l.flow === "on") add({ from: l.from, to: l.to, verb: phrase(l.verb), back: phrase(l.back), via: l.via });
    else if (l.flow === "in") add({ from: l.to, to: l.from, verb: phrase(l.back), back: phrase(l.verb), via: l.via });
  }
  // What a query finds sends for it: each button it finds presses into
  // the workflow that listens.
  const found = new Map<string, string[]>();
  for (const w of wires) if (w.kind === "member") found.set(w.to, [...(found.get(w.to) ?? []), w.from]);
  for (const w of wires) {
    if (w.kind === "send") {
      const words = { verb: `sends ${w.event} to`, back: `hears ${w.event} from` };
      for (const from of w.from.includes("#") ? found.get(w.from) ?? [] : [w.from]) add({ from, to: w.to, ...words });
    } else if (w.kind === "move") {
      add({ from: w.from, to: w.to, verb: "moves things to", back: "is where things are moved by" });
    }
  }
  return out;
}

export interface Strand {
  ref: string;
  depth: number;
  /** The node it was reached from, and the step it was reached by. */
  parent?: string;
  cause?: Cause;
  /** Children left out; set on a node whose list was cut. */
  more?: number;
}

/** The objects within depth steps of center, downstream (what it affects)
 * or upstream (what it depends on), each reached once by its shortest
 * route, in an order that keeps each branch together. The center comes
 * first, at depth 0. A node with more
 * than wide children shows wide - 1 of them unless it is in open. */
export function trace(all: Cause[], center: string, down: boolean, depth: number, wide = 6, open: Set<string> = new Set()): Strand[] {
  const next = new Map<string, Cause[]>();
  for (const c of all) {
    const k = down ? c.from : c.to;
    next.set(k, [...(next.get(k) ?? []), c]);
  }
  const seen = new Set([center]);
  const kids = new Map<string, Strand[]>();
  let ring: Strand[] = [{ ref: center, depth: 0 }];
  const byRef = new Map<string, Strand>([[center, ring[0]]]);
  for (let d = 1; d <= depth && ring.length; d++) {
    const out: Strand[] = [];
    for (const s of ring) {
      const list = (next.get(s.ref) ?? []).filter((c) => !seen.has(down ? c.to : c.from));
      const keep = list.length > wide && !open.has(s.ref) ? list.slice(0, wide - 1) : list;
      if (keep.length < list.length) s.more = list.length - keep.length;
      for (const c of list) seen.add(down ? c.to : c.from);
      for (const c of keep) {
        const n: Strand = { ref: down ? c.to : c.from, depth: d, parent: s.ref, cause: c };
        kids.set(s.ref, [...(kids.get(s.ref) ?? []), n]);
        byRef.set(n.ref, n);
        out.push(n);
      }
    }
    ring = out;
  }
  // Depth first, so a branch's nodes sit together.
  const order: Strand[] = [];
  const walk = (s: Strand) => {
    order.push(s);
    for (const k of kids.get(s.ref) ?? []) walk(k);
  };
  walk(byRef.get(center)!);
  return order;
}

/** The routes from the center to each end of a trace, as lists of nodes. */
export function routes(strands: Strand[]): Strand[][] {
  const by = new Map(strands.map((s) => [s.ref, s]));
  const parents = new Set(strands.map((s) => s.parent));
  return strands
    .filter((s) => s.depth > 0 && !parents.has(s.ref))
    .map((leaf) => {
      const route: Strand[] = [];
      for (let s: Strand | undefined = leaf; s && s.depth > 0; s = s.parent ? by.get(s.parent) : undefined) route.unshift(s);
      return route;
    });
}
