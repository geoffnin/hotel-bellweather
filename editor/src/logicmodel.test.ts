import { describe as group, expect, it } from "vitest";
import type { EntityRow, Schema, State } from "./api";
import { argValues, describe, ENGINE, layers, queryRule, runQuery, wiring, type Known } from "./logicmodel";

const row = (id: string, entity: Record<string, unknown>): EntityRow => ({
  id,
  template: "",
  components: Object.keys(entity).filter((k) => k !== "name"),
  entity: { id, ...entity },
});

// A two-floor elevator in the shape of the hotel's.
const state: State = {
  world: "w", author: "t", revision: 1, problem: "", dirty: false, dialogues: [], flags: [],
  facts: { facts: [], moments: [] },
  links: [],
  warnings: [],
  entities: [
    row("hall", { name: { value: "Hall" }, room: {} }),
    row("dock-a", { dock: {} }),
    row("dock-b", { dock: {} }),
    row("grille-a", { exit: { from: "hall", direction: "west", to: "dock-a" }, workflow: { handlers: [{ event: "open", run: { say: { text: { value: "Ding." }, to: { entity: "hall" } } } }] } }),
    row("grille-b", { exit: { from: "hall", direction: "east", to: "dock-b" }, workflow: { handlers: [{ event: "open", run: { say: { text: { value: "Ding." } } } }] } }),
    row("button-a", { name: { value: "A button" }, usable: { actions: [{ verb: "VERB_USE", send: { to: { entity: "car" }, event: "ride", args: [{ name: "dock", value: "dock-a" }] } }] } }),
    row("car", {
      name: { value: "Car" },
      room: {},
      location: { in: "dock-a" },
      workflow: {
        handlers: [
          { event: "ride", run: { call: { activity: "ride-to", args: [{ name: "dock", value: "$dock" }] } } },
          { event: "docked", run: { send: { to: { query: { query: "grilles", args: [{ name: "dock", value: "$dock" }] } }, event: "open" } } },
        ],
        queries: [{ name: "grilles", with: ["exit"], where: [{ field: "exit.to", equals: "$dock" }], params: ["dock"] }],
        activities: [{ name: "ride-to", params: ["dock"], run: { sequence: { steps: [{ move: { offstage: true } }, { wait_ms: 4000 }, { move: { to: "$dock" } }] } } }],
      },
    }),
  ],
};
const rows = new Map(state.entities.map((r) => [r.id, r]));

group("wiring", () => {
  const wires = wiring(state);
  it("draws an action's send to its entity", () => {
    expect(wires).toContainEqual(expect.objectContaining({ kind: "send", from: "button-a", to: "car", event: "ride", args: ["dock = dock-a"], maybe: false }));
  });
  it("draws engine events into workflows that handle them", () => {
    expect(wires).toContainEqual(expect.objectContaining({ kind: "engine", from: ENGINE, to: "car", event: "docked" }));
  });
  it("resolves a query send to every entity it could find", () => {
    const opens = wires.filter((w) => w.kind === "send" && w.event === "open").map((w) => [w.to, w.maybe]);
    expect(opens).toEqual([["grille-a", true], ["grille-b", true]]);
  });
  it("draws moves through an argument to each value it can take", () => {
    expect(wires.filter((w) => w.kind === "move").map((w) => w.to).sort()).toEqual(["dock-a", "dock-b"]);
  });
  it("draws say only to other rooms", () => {
    expect(wires.filter((w) => w.kind === "say").map((w) => [w.from, w.to])).toEqual([["grille-a", "hall"]]);
  });
});

group("buttons", () => {
  const listening: State = {
    ...state,
    entities: [
      ...state.entities.map((r) => (r.id !== "car" ? r : row("car", { ...r.entity, workflow: { ...(r.entity.workflow as object), handlers: [
        ...((r.entity.workflow as { handlers: unknown[] }).handlers),
        { event: "pressed", from: { query: { query: "panel" } }, run: { call: { activity: "ride-to", args: [{ name: "dock", value: "$value" }] } } },
      ], queries: [
        ...((r.entity.workflow as { queries: unknown[] }).queries),
        { name: "panel", with: ["button", "location"], where: [{ field: "location.in", equals: "hall", not: true }] },
      ] } }))),
      row("b1", { button: { value: "dock-a" }, location: { in: "car" } }),
      row("b2", { button: { value: "dock-b" }, location: { in: "car" } }),
      row("b3", { button: { value: "dock-b" }, location: { in: "hall" } }),
    ],
  };
  it("draws the buttons a handler listens to as members of one query node, feeding the workflow", () => {
    const wires = wiring(listening);
    expect(wires.filter((w) => w.kind === "member").map((w) => [w.from, w.to, w.args[0]])).toEqual([["b1", "car#panel", "value = dock-a"], ["b2", "car#panel", "value = dock-b"]]);
    expect(wires.filter((w) => w.event === "pressed").map((w) => [w.from, w.to])).toEqual([["car#panel", "car"]]);
  });
  it("keeps a query node that finds nothing yet, and writes its rule", () => {
    const none = { ...listening, entities: listening.entities.filter((r) => !r.components.includes("button")) };
    expect(wiring(none).filter((w) => w.event === "pressed").map((w) => [w.from, w.to])).toEqual([["car#panel", "car"]]);
    expect(queryRule(listening.entities.find((r) => r.id === "car")!, "panel")).toBe("button, location · location.in != hall");
  });
  it("gives a pressed handler the buttons and values it hears", () => {
    expect(argValues(listening, "car", "button")).toEqual(["b1", "b2"]);
    expect(argValues(listening, "car", "value")).toEqual(["dock-a", "dock-b"]);
  });
});

group("forwarded values", () => {
  // The lobby forwards a floor to the car under a new name, and the car's
  // handler passes it on to its activity under another.
  const forwarding: State = {
    ...state,
    entities: [
      row("dock-a", { dock: {} }),
      row("dock-c", { dock: {} }),
      row("desk", { usable: { actions: [{ verb: "VERB_USE", send: { to: { entity: "lobby" }, event: "go", args: [{ name: "floor", value: "dock-c" }] } }] } }),
      row("lobby", { workflow: { handlers: [{ event: "go", run: { send: { to: { entity: "car" }, event: "ride", args: [{ name: "where", value: "$floor" }] } } }] } }),
      row("car", { room: {}, workflow: {
        handlers: [{ event: "ride", run: { call: { activity: "ride-to", args: [{ name: "dock", value: "$where" }] } } }],
        activities: [{ name: "ride-to", params: ["dock"], run: { move: { to: "$dock" } } }],
      } }),
    ],
  };
  it("follows a value sent on through another entity", () => {
    expect(argValues(forwarding, "car", "where")).toEqual(["dock-c"]);
  });
  it("follows renamed call arguments into an activity", () => {
    expect(wiring(forwarding).filter((w) => w.kind === "move").map((w) => w.to)).toEqual(["dock-c"]);
  });
});

group("argValues", () => {
  it("collects literal values sent for an argument and docks for engine events", () => {
    expect(argValues(state, "car", "dock")).toEqual(["dock-a", "dock-b"]);
    expect(argValues(state, "grille-a", "dock")).toEqual([]);
  });
});

group("runQuery", () => {
  const car = rows.get("car")!;
  it("matches a param against any value when none is given", () => {
    expect(runQuery(state, car, "grilles")).toEqual(["grille-a", "grille-b"]);
  });
  it("narrows by given values", () => {
    expect(runQuery(state, car, "grilles", { dock: ["dock-b"] })).toEqual(["grille-b"]);
  });
  it("negates a param match when any of its values differs", () => {
    const not = row("car", { workflow: { queries: [{ name: "others", with: ["exit"], where: [{ field: "exit.to", equals: "$dock", not: true }], params: ["dock"] }] } });
    expect(runQuery(state, not, "others", { dock: ["dock-a"] })).toEqual(["grille-b"]);
    expect(runQuery(state, not, "others", { dock: ["dock-a", "dock-b"] })).toEqual(["grille-a", "grille-b"]);
    expect(runQuery(state, not, "others", { dock: [] })).toEqual(["grille-a", "grille-b"]);
  });
});

group("layers", () => {
  it("puts receivers right of their senders", () => {
    const wires = wiring(state).filter((w) => w.kind === "send" || w.kind === "engine");
    const d = layers([ENGINE, "button-a", "car", "grille-a", "grille-b"], wires);
    expect([d.get(ENGINE), d.get("button-a"), d.get("car"), d.get("grille-a")]).toEqual([0, 0, 1, 2]);
  });
});

group("describe", () => {
  it("writes a step tree as indented lines", () => {
    const run = (state.entities.find((r) => r.id === "car")!.entity.workflow as { activities: { run: unknown }[] }).activities[0].run;
    expect(describe(run as never, rows).map((l) => `${"  ".repeat(l.depth)}${l.text}`)).toEqual(["In order:", "  Leave, going offstage", "  Wait 4 s", "  Move to $dock"]);
  });
  it("names entities and links them", () => {
    const lines = describe({ say: { text: { value: "Ding." }, to: { entity: "hall" } } }, rows);
    expect(lines).toEqual([{ depth: 0, text: "Say “Ding.” in Hall", ids: ["hall"] }]);
  });
});

group("review fixes", () => {
  it("resolves a send to an activity param from what its caller passes", () => {
    const s: State = { ...state, entities: [
      row("bell", { name: { value: "Bell" }, workflow: { handlers: [{ event: "ring", run: { say: { text: { value: "Ring." } } } }] } }),
      row("porter", { workflow: {
        handlers: [{ event: "go", run: { call: { activity: "ring-at", args: [{ name: "dest", value: "bell" }] } } }],
        activities: [{ name: "ring-at", params: ["dest"], run: { send: { to: { arg: "dest" }, event: "ring" } } }],
      } }),
    ] };
    expect(wiring(s).filter((w) => w.kind === "send" && w.from === "porter").map((w) => w.to)).toEqual(["bell"]);
  });
  it("passes on arguments sent through a query", () => {
    const s: State = { ...state, entities: [
      row("bell", { name: { value: "Bell" }, workflow: { handlers: [{ event: "ring", run: { say: { text: { value: "Ring." } } } }] } }),
      row("relay", { workflow: { handlers: [{ event: "pass", run: { send: { to: { arg: "dest" }, event: "ring" } } }] } }),
      row("porter", { workflow: {
        handlers: [{ event: "go", run: { send: { to: { query: { query: "relays" } }, event: "pass", args: [{ name: "dest", value: "bell" }] } } }],
        queries: [{ name: "relays", with: ["workflow"] }],
      } }),
    ] };
    expect(argValues(s, "relay", "dest")).toEqual(["bell"]);
    expect(wiring(s).filter((w) => w.kind === "send" && w.from === "relay").map((w) => w.to)).toEqual(["bell"]);
  });
  it("reads fields the editor left out as their zero values", () => {
    const schema: Schema = {
      components: [{ name: "floor", message: "Floor" }], rules: {}, templates: [], enums: {},
      messages: { Floor: { fields: [{ name: "order", type: "int" }, { name: "hidden", type: "bool" }, { name: "label", type: "string" }] } },
    };
    const s: Known = { ...state, schema, entities: [row("ground", { floor: { order: 1 } }), row("first", { floor: {} }), row("cellar", { floor: { order: 2, hidden: true } })] };
    const q = (where: Record<string, unknown>) => runQuery(s, row("o", { workflow: { queries: [{ name: "q", with: ["floor"], where: [where] }] } }), "q");
    expect(q({ field: "floor.order", equals: "0" })).toEqual(["first"]);
    expect(q({ field: "floor.order", equals: "0", not: true })).toEqual(["ground", "cellar"]);
    expect(q({ field: "floor.hidden", equals: "false" })).toEqual(["ground", "first"]);
    expect(q({ field: "floor.hidden", equals: "false", not: true })).toEqual(["cellar"]);
    expect(q({ field: "floor.label", equals: "" })).toEqual(["ground", "first", "cellar"]);
  });
});
