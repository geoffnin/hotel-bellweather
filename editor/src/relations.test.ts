import { describe, expect, it } from "vitest";
import type { EntityRow, Link } from "./api";
import { linksOf, refKind, refName } from "./relations";

const row = (id: string, components: string[], entity: Record<string, unknown> = {}): EntityRow => ({ id, template: "", components, entity: { id, ...entity } });
const rows = new Map(
  [
    row("hall", ["room"], { name: { value: "Hallway" } }),
    row("hall-east", ["exit"], { exit: { from: "hall", direction: "east", to: "vault" } }),
    row("vault", ["room"], { name: { value: "Vault" } }),
    row("bell", ["location", "usable"], { name: { value: "brass bell" }, location: { in: "hall" } }),
  ].map((r) => [r.id, r]),
);
const links: Link[] = [
  { from: "bell", to: "hall", kind: "ref", verb: "is in", back: "holds", path: "location.in" },
  { from: "bell", to: "flag:open", kind: "fact", verb: "sets", back: "set by", path: "usable.actions[0]" },
  { from: "hall-east", to: "flag:open", kind: "fact", verb: "needs", back: "needed by", path: "exit" },
  { from: "bell", to: "hall-east", kind: "effect", verb: "reveals", back: "revealed by", path: "usable.actions[0]", via: "flag:open" },
  { from: "hall-east", to: "hall", kind: "ref", verb: "leads out of", back: "ways out", path: "exit.from" },
];

describe("the relationship index", () => {
  it("names objects of every kind", () => {
    expect(refKind("bell", rows)).toBe("entity");
    expect(refKind("flag:open", rows)).toBe("fact");
    expect(refKind("file:dialogue/clerk.textproto", rows)).toBe("file");
    expect(refName("hall-east", rows)).toBe("east to Vault");
    expect(refName("file:dialogue/clerk.textproto", rows)).toBe("clerk");
    expect(refName("state:bell.rung", rows)).toBe("brass bell: rung");
  });

  it("groups an object's links, what it does first", () => {
    const g = linksOf(links, "bell");
    expect(g.map((x) => x.words)).toEqual(["reveals", "sets", "is in"]);
    expect(g[0].items).toEqual([{ ref: "hall-east", via: "flag:open", path: "usable.actions[0]" }]);
  });

  it("reads links the other way at the far end", () => {
    const g = linksOf(links, "hall-east");
    expect(g.map((x) => `${x.out ? "out" : "in"} ${x.words}`)).toEqual(["in revealed by", "out needs", "out leads out of"]);
    expect(linksOf(links, "hall").map((x) => x.words)).toEqual(["holds", "ways out"]);
  });
});
