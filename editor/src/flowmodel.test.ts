import { describe, expect, it } from "vitest";
import type { EntityRow } from "./api";
import { flow } from "./flowmodel";

const car: EntityRow = {
  id: "car", template: "", components: ["workflow"],
  entity: {
    id: "car",
    workflow: {
      handlers: [{ event: "pressed", from: { query: { query: "panel" } }, conditions: [{ entity: "panel", state: "powered" }], run: { sequence: { steps: [{ say: { text: { value: "Off we go." } } }, { call: { activity: "ride-to", args: [{ name: "dock", value: "$value" }] } }] } } }],
      queries: [{ name: "panel", with: ["button"] }],
      activities: [{ name: "ride-to", params: ["dock"], run: { parallel: { steps: [{ wait_ms: 4000 }, { move: { to: "$dock" } }] } } }],
    },
  },
};

describe("flow", () => {
  const { units, wires } = flow(car);
  const named = (title: string) => units.find((u) => u.title === title)!;
  it("starts a handler at an event unit fed by its query", () => {
    expect(wires).toContainEqual({ from: "q:panel", out: "found", to: named("On pressed").id, in: "from", type: "list" });
  });
  it("chains steps with control wires, through the handler's conditions", () => {
    const control = wires.filter((w) => w.type === "control").map((w) => [units.find((u) => u.id === w.from)!.title, w.out, units.find((u) => u.id === w.to)!.title]);
    expect(control).toEqual([["On pressed", "out", "If"], ["If", "true", "Say"], ["Say", "out", "Do ride-to"], ["Activity ride-to", "out", "Wait"], ["Activity ride-to", "out", "Move"]]);
  });
  it("carries arguments to the inputs that use them, and shows literals inline", () => {
    expect(wires).toContainEqual({ from: named("On pressed").id, out: "value", to: named("Do ride-to").id, in: "dock", type: "entity" });
    expect(wires).toContainEqual({ from: named("Activity ride-to").id, out: "dock", to: named("Move").id, in: "to", type: "entity" });
    expect(named("Say").inputs.find((p) => p.id === "text")!.value).toBe("Off we go.");
  });
  it("puts parallel branches on rows of their own", () => {
    expect(named("Wait").row).not.toBe(named("Move").row);
  });
});

describe("flow captions and ports", () => {
  const bot: EntityRow = {
    id: "bot", template: "", components: ["workflow"],
    entity: {
      id: "bot",
      workflow: {
        handlers: [{ event: "go", conditions: [{ entity: "bot", in: "hall", unset: true }, { running: "lift", unset: true }], run: { sequence: { steps: [
          { for_each: { over: { query: { query: "grilles", args: [{ name: "dock", value: "dock-a" }] } }, each: { say: { text: { value: "Ding." }, to: { arg: "each" } } } } },
        ] } } }],
        queries: [{ name: "grilles", with: ["exit"], params: ["dock"] }],
      },
    },
  };
  const { units, wires } = flow(bot);
  const named = (title: string) => units.find((u) => u.title === title)!;
  it("says when a location or running condition is negated", () => {
    expect(named("If").sub).toBe("bot not in hall and lift is not running");
  });
  it("binds $each when a loop names no item", () => {
    const loop = units.find((u) => u.kind === "loop")!;
    expect(wires).toContainEqual({ from: loop.id, out: "v:each", to: named("Say").id, in: "to", type: "entity" });
  });
  it("gives Say's destination its own port beside the control input", () => {
    expect(named("Say").inputs.map((p) => [p.id, p.name])).toEqual([["in", ""], ["text", "text"], ["to", "in"]]);
  });
  it("writes a literal query argument on the query's param", () => {
    expect(named("Query grilles").inputs.find((p) => p.id === "dock")!.value).toBe("dock-a");
  });
});
