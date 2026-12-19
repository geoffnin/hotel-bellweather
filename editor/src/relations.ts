// Reading the relationship index: what an object links to and what links
// to it, grouped by what the link means. Every view asks here instead of
// working the world out for itself (internal/editor/links.go builds it).
import type { EntityRow, Link, State } from "./api";
import { label } from "./model";
import { factName, parseFact } from "./factsmodel";

export type RefKind = "entity" | "fact" | "file" | "unknown";

/** What kind of object a ref names. */
export function refKind(ref: string, rows: Map<string, EntityRow>): RefKind {
  if (rows.has(ref)) return "entity";
  if (ref.startsWith("file:")) return "file";
  if (/^(flag|state|item):/.test(ref)) return "fact";
  return "unknown";
}

/** The name an author knows an object by. */
export function refName(ref: string, rows: Map<string, EntityRow>): string {
  switch (refKind(ref, rows)) {
    case "entity":
      return label(rows.get(ref), rows) || ref;
    case "file":
      return ref.slice(5).replace(/^.*\//, "").replace(/\.textproto$/, "");
    case "fact":
      return factName(parseFact(ref), rows);
  }
  return ref;
}

export interface LinkItem {
  /** The object at the other end. */
  ref: string;
  via?: string;
  path?: string;
}

export interface LinkGroup {
  /** The heading: a verb going out ("reveals"), a back verb coming in
   * ("revealed by"). */
  words: string;
  kind: Link["kind"];
  out: boolean;
  items: LinkItem[];
}

// What an author most wants to know first: what it does to the world,
// then the story state it touches, then where it is and what it names.
const kindRank: Record<Link["kind"], number> = { effect: 0, fact: 1, ref: 2 };

/** The links of one object, grouped by meaning, most telling first. */
export function linksOf(links: Link[], ref: string): LinkGroup[] {
  const groups = new Map<string, LinkGroup>();
  const put = (words: string, kind: Link["kind"], out: boolean, item: LinkItem) => {
    const key = `${out ? ">" : "<"}${kind}:${words}`;
    let g = groups.get(key);
    if (!g) groups.set(key, (g = { words, kind, out, items: [] }));
    if (!g.items.some((i) => i.ref === item.ref && i.via === item.via)) g.items.push(item);
  };
  for (const l of links) {
    if (l.from === ref) put(l.verb, l.kind, true, { ref: l.to, via: l.via, path: l.path });
    if (l.to === ref) put(l.back, l.kind, false, { ref: l.from, via: l.via, path: l.path });
  }
  return [...groups.values()].sort((a, b) => kindRank[a.kind] - kindRank[b.kind] || Number(b.out) - Number(a.out));
}

/** The links of one object in a state. */
export function linksIn(state: State, ref: string): LinkGroup[] {
  return linksOf(state.links ?? [], ref);
}
