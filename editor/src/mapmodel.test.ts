import { describe, expect, it } from "vitest";
import type { EntityRow, State } from "./api";
import { adjacent, chip, heading, links, maps, moveCells, plotOf, withPlot, wordsUsed } from "./mapmodel";

const row = (id: string, entity: Record<string, unknown>): EntityRow => ({
  id,
  template: "",
  components: Object.keys(entity).filter((k) => k !== "name"),
  entity: { id, ...entity },
});

const state: State = {
  world: "w", author: "t", revision: 1, problem: "", dirty: false, dialogues: [], flags: [],
  facts: { facts: [], moments: [] },
  links: [],
  warnings: [],
  entities: [
    row("hotel", { name: { value: "Hotel" }, zone: {} }),
    row("upper", { name: { value: "Upper" }, floor: { label: "1", order: -1 }, location: { in: "hotel" } }),
    row("ground", { name: { value: "Ground" }, floor: { label: "G" }, location: { in: "hotel" } }),
    row("car", { name: { value: "Car" }, zone: {} }),
    row("a", { room: {}, location: { in: "ground" }, plot: {} }),
    row("b", { room: {}, location: { in: "ground" }, plot: { x: 1 } }),
    row("c", { room: {}, location: { in: "ground" }, plot: { x: 3, icons: ["bed"] } }),
    row("d", { room: {}, location: { in: "ground" } }),
    row("a-east", { exit: { from: "a", direction: "east", to: "b", back: "west" } }),
    row("secret", { exit: { from: "a", direction: "passage", to: "c", requires: "found" } }),
  ],
};

describe("maps", () => {
  it("lists floors by order and zones without floors as one map", () => {
    expect(maps(state).map((m) => [m.id, m.label])).toEqual([
      ["upper", "Hotel · Upper"],
      ["ground", "Hotel · Ground"],
      ["car", "Car"],
    ]);
  });
});

describe("plots", () => {
  it("reads unset x and y as 0 and an absent plot as unplaced", () => {
    const rows = new Map(state.entities.map((r) => [r.id, r]));
    expect(plotOf(rows.get("a")!)).toEqual({ x: 0, y: 0 });
    expect(plotOf(rows.get("d")!)).toBeUndefined();
  });
  it("keeps icons and drops zero coordinates when moving", () => {
    const c = state.entities.find((r) => r.id === "c")!.entity;
    expect(withPlot(c, { x: 0, y: -2 }).plot).toEqual({ icons: ["bed"], y: -2 });
  });
  it("lets rooms moving together pass each other but not land on others", () => {
    expect(moveCells(state, "ground", ["a", "b"], 1, 0).blocked).toBeUndefined();
    expect(moveCells(state, "ground", ["b"], -1, 0).blocked).toBe("a");
    expect([...moveCells(state, "ground", ["c"], 0, 1).cells]).toEqual([["c", { x: 3, y: 1 }]]);
  });
});

describe("links", () => {
  it("draws any exit, whatever the plots say", () => {
    const l = links(state);
    expect(l.map((x) => [x.exit.id, chip(x)])).toEqual([["a-east", "E ⇄ W"], ["secret", "passage →"]]);
    expect(adjacent({ x: 0, y: 0 }, { x: 3, y: 0 })).toBe(false);
    expect(l[1].hidden?.flag).toBe("found");
  });
});

describe("drawing exits", () => {
  it("heads to the nearest eighth of a turn", () => {
    expect(heading({ x: 0, y: 0 }, { x: 0, y: -2 })).toEqual({ direction: "north", back: "south" });
    expect(heading({ x: 0, y: 0 }, { x: 3, y: 1 })).toEqual({ direction: "east", back: "west" });
    expect(heading({ x: 0, y: 0 }, { x: -1, y: 1 })).toEqual({ direction: "southwest", back: "northeast" });
  });
  it("knows which words a room's exits use, ways back included", () => {
    expect([...wordsUsed(state, "a")].sort()).toEqual(["east", "passage"]);
    expect([...wordsUsed(state, "b")]).toEqual(["west"]);
  });
});
