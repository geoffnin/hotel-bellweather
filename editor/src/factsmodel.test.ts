import { describe, expect, it } from "vitest";
import type { EntityRow, Fact, FactIndex, Moment } from "./api";
import { crosses, factName, factWarning, factsOf, roomOf, storyGraph, tryEntity, tryFact, tryMoment, upstream } from "./factsmodel";

const row = (id: string, components: string[], entity: Record<string, unknown> = {}): EntityRow => ({ id, template: "", components, entity: { id, ...entity } });
const rows = new Map(
  [
    row("hall", ["room"], { name: { value: "Hallway" } }),
    row("vault", ["room"], { name: { value: "Vault" } }),
    row("hall-east", ["exit"], { exit: { from: "hall", direction: "east", to: "vault" } }),
    row("bell", ["location", "usable"], { name: { value: "brass bell" }, location: { in: "hall" } }),
    row("key", ["location", "portable"], { name: { value: "brass key" }, location: { in: "hall" } }),
    row("panel", ["location", "usable"], { name: { value: "panel" }, location: { in: "vault" } }),
    row("radio", ["location", "usable"], { name: { value: "radio" }, location: { in: "vault" } }),
  ].map((r) => [r.id, r]),
);

const m = (id: string, kind: string, p: Partial<Moment>): Moment => ({ id, kind, label: id, sets: [], clears: [], reads: [], reads_not: [], ...p });
const f = (id: string, p: Partial<Fact>): Fact => {
  const [kind, rest] = id.split(/:(.*)/s);
  const [entity, name] = kind === "state" ? rest.split(".") : [kind === "item" ? rest : undefined, rest];
  return { id, kind: kind as Fact["kind"], name: kind === "state" ? name : rest, entity, sets: [], clears: [], reads: [], reads_not: [], ...p };
};

const index: FactIndex = {
  facts: [
    f("flag:door", { sets: ["bell/use"], reads: ["hall-east", "hall/text"] }),
    f("item:key", { sets: ["take:key"], reads: ["panel/use"] }),
    f("state:panel.on", { entity: "panel", sets: ["panel/use"], reads: ["vault/text"] }),
    f("state:radio.on", { entity: "radio", sets: ["radio/use"], clears: ["radio/use"], reads: ["radio/text"] }),
    f("flag:orphan", { reads: ["hall/text"] }),
  ],
  moments: [
    m("bell/use", "action", { entity: "bell", room: "hall", sets: ["flag:door"] }),
    m("hall-east", "exit", { entity: "hall-east", room: "hall", reads: ["flag:door"] }),
    m("hall/text", "text", { entity: "hall", room: "hall", reads: ["flag:door", "flag:orphan"] }),
    m("take:key", "take", { entity: "key", room: "hall", sets: ["item:key"] }),
    m("panel/use", "action", { entity: "panel", room: "vault", reads: ["item:key"], sets: ["state:panel.on"] }),
    m("vault/text", "text", { entity: "vault", room: "vault", reads: ["state:panel.on"] }),
    m("radio/use", "action", { entity: "radio", room: "vault", sets: ["state:radio.on"], clears: ["state:radio.on"] }),
    m("radio/text", "text", { entity: "radio", room: "vault", reads: ["state:radio.on"] }),
  ],
};

describe("facts", () => {
  it("names facts the way authors read them", () => {
    expect(factName(index.facts[0], rows)).toBe("door");
    expect(factName(index.facts[1], rows)).toBe("carrying brass key");
    expect(factName(index.facts[2], rows)).toBe("panel: on");
  });

  it("warns about facts nothing sets or nothing reads", () => {
    expect(factWarning(index.facts[4])).toBe("Nothing sets it");
    expect(factWarning(f("flag:x", { sets: ["a"] }))).toBe("Nothing reads it");
    expect(factWarning(index.facts[0])).toBe("");
  });

  it("calls a fact only its own entity uses local", () => {
    expect(crosses(index.facts[3], index)).toBe(false);
    expect(crosses(index.facts[0], index)).toBe(true);
    expect(crosses(index.facts[2], index)).toBe(true);
  });

  it("lists what an entity touches", () => {
    expect(factsOf("panel", index).uses).toEqual([
      { fact: "state:panel.on", role: "sets" },
      { fact: "item:key", role: "reads" },
    ]);
    expect(factsOf("panel", index).about.map((x) => x.id)).toEqual(["state:panel.on"]);
  });

  it("works out what must hold before a moment, all the way back", () => {
    const deeper: FactIndex = {
      facts: [...index.facts, f("state:vault.lit", { sets: ["lamp"], reads: [] })],
      moments: index.moments.map((x) => (x.id === "panel/use" ? { ...x, reads: [...x.reads, "flag:door"] } : x)),
    };
    expect(upstream("panel/use", deeper)).toEqual(["item:key", "flag:door"]);
    expect(tryMoment("panel/use", deeper)).toEqual({ room: "vault", facts: ["flag:door"], carry: ["key"] });
  });

  it("tries a fact where something first needs it", () => {
    expect(tryFact("flag:door", index)).toEqual({ room: "hall", facts: ["flag:door"], carry: [] });
    expect(tryFact("state:panel.on", index)).toEqual({ room: "vault", facts: ["state:panel.on"], carry: ["key"] });
  });

  it("finds an entity's room and a try for it", () => {
    expect(roomOf("hall-east", rows)).toBe("hall");
    expect(roomOf("key", rows)).toBe("hall");
    expect(tryEntity("panel", index, rows)).toEqual({ room: "vault", facts: [], carry: ["key"] });
    expect(tryEntity("key", index, rows)).toEqual({ room: "hall", facts: [], carry: [] });
  });

  it("lays out setters before facts before what needs them", () => {
    const g = storyGraph(index, rows);
    const x = (id: string) => g.nodes.find((n) => n.id === id)!.x;
    expect(g.nodes.some((n) => n.id === "state:radio.on")).toBe(false);
    expect(x("bell/use")).toBeLessThan(x("flag:door"));
    expect(x("flag:door")).toBeLessThan(x("hall-east"));
    expect(x("take:key")).toBeLessThan(x("item:key"));
    expect(x("item:key")).toBeLessThan(x("panel/use"));
    // Text a fact changes is one node per fact.
    expect(g.nodes.find((n) => n.id === "text:state:panel.on")?.label).toBe("Vault");
    expect(storyGraph(index, rows, true).nodes.some((n) => n.id === "state:radio.on")).toBe(true);
  });

  it("breaks loops so the chart still flows", () => {
    const loop: FactIndex = {
      facts: [f("flag:a", { sets: ["x"], reads: ["y"] }), f("flag:b", { sets: ["y"], reads: ["x"] })],
      moments: [m("x", "action", { entity: "bell", sets: ["flag:a"], reads: ["flag:b"] }), m("y", "action", { entity: "panel", sets: ["flag:b"], reads: ["flag:a"] })],
    };
    const g = storyGraph(loop, rows);
    expect(g.edges.filter((e) => e.back)).toHaveLength(1);
  });
});
