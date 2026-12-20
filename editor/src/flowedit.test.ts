import { describe, expect, it } from "vitest";
import type { Entity, EntityRow, Json } from "./api";
import { flow } from "./flowmodel";
import { asTarget, freshName, insertStep, removeStep, setInput, templates } from "./flowedit";

const lift: Entity = {
  id: "lift",
  behaviour: {
    handlers: [{ event: "pressed", from: { query: { query: "buttons" } }, run: { sequence: { steps: [{ let: { as: "from", where: { self: true } } }, { call: { activity: "ride", args: [{ name: "from", value: "$from" }, { name: "to", value: "$value" }] } }] } } }],
    queries: [{ name: "buttons", with: ["button"] }],
    activities: [
      {
        name: "ride",
        params: ["from", "to"],
        run: {
          sequence: {
            steps: [
              { ask: { to: { query: { query: "buttons" } }, event: "shut" } },
              { let: { as: "a", level: "$from" } },
              { let: { as: "ms", product: { a: "$a", b: "4000" } } },
              { wait: "$ms" },
              { tell: { text: { value: "{to} at last." }, to: { self: true } } },
            ],
          },
        },
      },
    ],
  },
};
const row = (e: Entity): EntityRow => ({ id: e.id, template: "", components: ["behaviour"], entity: e });

describe("flow of the new units", () => {
  const { units, wires } = flow(row(lift));
  const named = (title: string) => units.find((u) => u.title === title)!;
  it("gives an event a by output, and a Let a named value output", () => {
    expect(named("On pressed").outputs.map((p) => p.name)).toContain("by");
    expect(wires).toContainEqual({ from: named("Where is").id, out: "v:from", to: named("Do ride").id, in: "from", type: "entity" });
  });
  it("draws an ask with done, and refused faded while nothing handles it", () => {
    const ask = named("Ask");
    expect(ask.outputs.map((p) => [p.name, !!p.faded])).toEqual([["done", false], ["refused", true]]);
    expect(wires).toContainEqual({ from: ask.id, out: "done", to: named("Level of").id, in: "in", type: "control" });
  });
  it("wires a worked-out value into a wait, and a placeholder into a tell", () => {
    expect(wires).toContainEqual({ from: named("Multiply").id, out: "v:ms", to: named("Wait").id, in: "ms", type: "number" });
    expect(wires).toContainEqual({ from: named("Activity ride").id, out: "to", to: named("Tell").id, in: "text", type: "entity" });
  });
});

const steps = (e: Entity) => ((e.behaviour as Json).activities as Json[])[0].run as Json;

describe("flow edits", () => {
  it("adds a unit after a control output", () => {
    const { units } = flow(row(lift));
    const wait = units.find((u) => u.title === "Wait")!;
    const ins = wait.outputs.find((p) => p.id === "out")!.insert!;
    const e = insertStep(lift, ins, { done: true });
    expect(((steps(e).sequence as Json).steps as Json[])[4]).toEqual({ done: true });
  });
  it("wraps a single step in a sequence to add before or after it", () => {
    const one: Entity = { id: "x", behaviour: { handlers: [{ event: "go", run: { done: true } }] } };
    const ev = flow(row(one)).units.find((u) => u.title === "On go")!;
    const e = insertStep(one, ev.outputs[0].insert!, { set: "on" });
    expect(((e.behaviour as Json).handlers as Json[])[0].run).toEqual({ sequence: { steps: [{ set: "on" }, { done: true }] } });
  });
  it("opens the refused branch of an ask", () => {
    const ask = flow(row(lift)).units.find((u) => u.title === "Ask")!;
    const e = insertStep(lift, ask.outputs.find((p) => p.id === "refused")!.insert!, { refuse: "stuck" });
    expect(((((steps(e).sequence as Json).steps as Json[])[0].ask) as Json).refused).toEqual({ refuse: "stuck" });
  });
  it("removes a unit, leaving required slots empty", () => {
    const { units } = flow(row(lift));
    const e = removeStep(lift, units.find((u) => u.title === "Wait")!.step!);
    expect(((steps(e).sequence as Json).steps as Json[]).length).toBe(4);
    const one: Entity = { id: "x", behaviour: { handlers: [{ event: "go", run: { done: true } }] } };
    const done = flow(row(one)).units.find((u) => u.title === "Done")!;
    expect(((removeStep(one, done.step!).behaviour as Json).handlers as Json[])[0].run).toEqual({ sequence: {} });
  });
  it("types and wires inputs", () => {
    expect(asTarget("self")).toEqual({ self: true });
    expect(asTarget("$by")).toEqual({ arg: "by" });
    expect(asTarget("lobby")).toEqual({ entity: "lobby" });
    const wait: Entity = { id: "x", behaviour: { handlers: [{ event: "go", run: { wait_ms: 1000 } }] } };
    const path = ["behaviour", "handlers", 0, "run", "wait_ms"];
    expect(((setInput(wait, path, "seconds", "2.5").behaviour as Json).handlers as Json[])[0].run).toEqual({ wait_ms: 2500 });
    expect(((setInput(wait, path, "seconds", "$ms").behaviour as Json).handlers as Json[])[0].run).toEqual({ wait: "$ms" });
  });
  it("names new values freshly", () => {
    const fresh = freshName(lift.behaviour);
    expect(fresh("from")).toBe("from2");
    expect(templates.find((t) => t.name === "Where is")!.step({ activities: [], fresh })).toEqual({ let: { as: "place", where: { self: true } } });
  });
});

describe("review fixes", () => {
  it("adds after the last unit of a sequence inside that sequence", () => {
    const { units } = flow(row(lift));
    const tell = units.filter((u) => u.title === "Tell").pop()!;
    const e = insertStep(lift, tell.outputs.find((p) => p.id === "out")!.insert!, { done: true });
    const seq = ((steps(e).sequence as Json).steps as Json[]);
    expect(seq.length).toBe(6);
    expect(seq[5]).toEqual({ done: true });
  });
  it("keeps a Let and a Wait added after it in one sequence", () => {
    const one: Entity = { id: "x", behaviour: { handlers: [{ event: "go", run: { sequence: { steps: [{ let: { as: "ms", product: { a: "4", b: "1000" } } }] } } }] } };
    const mult = flow(row(one)).units.find((u) => u.title === "Multiply")!;
    const e = insertStep(one, mult.outputs.find((p) => p.id === "out")!.insert!, { wait: "$ms" });
    expect(((e.behaviour as Json).handlers as Json[])[0].run).toEqual({ sequence: { steps: [{ let: { as: "ms", product: { a: "4", b: "1000" } } }, { wait: "$ms" }] } });
  });
});
