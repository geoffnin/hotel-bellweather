import { describe, expect, it } from "vitest";
import type { Entity } from "./api";
import { candidates, keep, label, matches, NAMES, PLACED, summary, tree, valuesAt } from "./model";

const e = (id: string, inside?: string, ...types: string[]): Entity => ({
  id,
  components: [
    { type: NAMES, value: { name: id.toUpperCase() } },
    ...(inside ? [{ type: PLACED, value: { in: inside } }] : []),
    ...types.map((t) => ({ type: t, value: {} })),
  ],
});

describe("tree", () => {
  const world = [
    e("hotel", undefined, "std.location.Location"),
    e("foyer", "hotel", "std.room.Room"),
    e("bell", "foyer"),
    e("clerk-lines", undefined, "std.talk.Speaker"),
    e("night", undefined, "std.timer.Timer"),
    e("dusk", undefined, "std.timer.Timer"),
  ];
  const t = tree(world);

  it("nests entities by Placed", () => {
    expect(t.roots.map((n) => n.e.id)).toEqual(["hotel"]);
    expect(t.roots[0].children[0].e.id).toBe("foyer");
    expect(t.roots[0].children[0].children[0].e.id).toBe("bell");
  });

  it("groups offstage entities by their first telling component", () => {
    expect(t.offstage).toEqual([
      { name: "Speaker", entities: [world[3]] },
      { name: "Timer", entities: [world[4], world[5]] },
    ]);
  });

  it("survives a Placed cycle", () => {
    const c = tree([e("a", "b"), e("b", "a")]);
    expect(c.roots.length).toBe(1);
    expect(c.roots[0].children.length).toBe(1);
  });

  it("keeps the path to a match", () => {
    const k = keep(t.roots, "bell");
    expect(k[0].e.id).toBe("hotel");
    expect(k[0].children[0].children.map((n) => n.e.id)).toEqual(["bell"]);
    expect(keep(t.roots, "nothing-like-this")).toEqual([]);
  });
});

describe("matches", () => {
  it("reads words and has:", () => {
    const x = e("night", undefined, "std.timer.Timer");
    expect(matches(x, "NIG")).toBe(true);
    expect(matches(x, "has:timer")).toBe(true);
    expect(matches(x, "has:speaker")).toBe(false);
    expect(matches(x, "night has:tim")).toBe(true);
  });
});

describe("helpers", () => {
  it("label falls back to the id", () => {
    expect(label({ id: "x", components: [] })).toBe("x");
  });
  it("valuesAt reads a dotted path through lists", () => {
    expect(valuesAt({ states: [{ name: "wary" }, { name: "warm" }] }, "states.name")).toEqual(["wary", "warm"]);
  });
  it("summary joins and shortens strings", () => {
    expect(summary({ topic: "key", text: "It's yours.", "@type": "x" })).toBe("key · It's yours.");
    expect(summary({ text: "a".repeat(100) }, 10)).toBe("aaaaaaaaa…");
  });
  it("candidates keeps entities with every needed component", () => {
    const es = [e("a", undefined, "std.room.Room"), e("b")];
    expect(candidates(es, ["Room"]).map((x) => x.id)).toEqual(["a"]);
    expect(candidates(es, undefined).length).toBe(2);
  });
});
