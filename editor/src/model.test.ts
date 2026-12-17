import { describe, expect, it } from "vitest";
import type { EntityRow, Schema, State } from "./api";
import { placeFor } from "./NewEntity";
import { addable, APPEND, blank, common, flatten, hasUnreviewedAI, hierarchy, label, matches, mentioned, parseQuery, placeOf, refOptions, Removal, edit, setIn, slug, summary, usages } from "./model";

const row = (id: string, template: string, entity: Record<string, unknown>): EntityRow => ({
  id,
  template,
  components: Object.keys(entity).filter((k) => k !== "id" && k !== "name"),
  entity: { id, ...entity },
});

const state: State = {
  world: "hotel",
  author: "test",
  revision: 1,
  problem: "",
  dirty: false,
  dialogues: [],
  flags: [],
  facts: { facts: [], moments: [] },
  entities: [
    row("world", "world", { world: {}, spawn: { start: "foyer", entry: "foyer" } }),
    row("hotel", "zone", { name: { value: "Hotel" }, zone: {} }),
    row("foyer", "room", { name: { value: "Foyer" }, room: {}, location: { in: "hotel" } }),
    row("hallway", "room", { name: { value: "Hallway" }, room: {}, location: { in: "hotel" } }),
    row("foyer-north", "exit", { exit: { from: "foyer", direction: "north", to: "hallway", back: "south" } }),
    row("key", "item", { name: { value: "brass key" }, location: { in: "hallway" }, portable: {} }),
    row("ghost", "npc", { name: { value: "ghost" }, speech: {} }),
    row("lost", "item", { name: { value: "lost thing" }, location: { in: "attic" } }),
  ],
};

const schema: Schema = {
  components: ["world", "zone", "room", "exit", "location", "description", "portable", "usable", "speech", "clock"].map((name) => ({ name, message: `bellweather.world.v2.${name}` })),
  rules: {
    world: { with: [], requires: [] },
    zone: { with: [], requires: [] },
    exit: { with: [], requires: [] },
    room: { with: ["location", "description", "clock"], requires: ["location"] },
    location: { with: ["room", "description", "clock", "portable", "usable", "speech"], requires: [] },
    description: { with: ["room", "location", "clock", "portable", "usable"], requires: [] },
    clock: { with: ["room", "location", "description", "portable", "usable"], requires: [] },
    portable: { with: ["location", "description", "clock", "usable"], requires: [] },
    usable: { with: ["location", "description", "clock", "portable"], requires: [] },
    speech: { with: ["location"], requires: [] },
  },
  templates: [],
  enums: { "bellweather.world.v2.Verb": ["VERB_UNSPECIFIED", "VERB_OPEN", "VERB_USE"] },
  messages: {
    "bellweather.world.v2.Entity": {
      fields: [
        { name: "id", type: "string" },
        { name: "exit", type: "message", message: "bellweather.world.v2.Exit" },
        { name: "location", type: "message", message: "bellweather.world.v2.Location" },
        { name: "spawn", type: "message", message: "bellweather.world.v2.Spawn" },
      ],
    },
    "bellweather.world.v2.Exit": { fields: [{ name: "from", type: "string", ref: "room" }, { name: "to", type: "string", ref: "room" }, { name: "requires", type: "string", ref: "flag" }] },
    "bellweather.world.v2.Location": { fields: [{ name: "in", type: "string", ref: "zone,room" }] },
    "bellweather.world.v2.Spawn": { fields: [{ name: "start", type: "string", ref: "room" }, { name: "entry", type: "string", ref: "room" }] },
    "bellweather.world.v2.Action": { fields: [{ name: "result", type: "message", message: "bellweather.world.v2.Text" }, { name: "flag", type: "string", ref: "flag" }] },
  },
};

describe("queries", () => {
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  const ids = (q: string, broken: string[] = []) => state.entities.filter((r) => matches(r, parseQuery(q), rows, broken)).map((r) => r.id);
  it("filters by component, missing component, template and words", () => {
    expect(ids("has:location -has:room")).toEqual(["key", "lost"]);
    expect(ids("is:room")).toEqual(["foyer", "hallway"]);
    expect(ids("brass")).toEqual(["key"]);
    expect(ids("north")).toEqual(["foyer-north"]);
    expect(ids("")).toHaveLength(state.entities.length);
  });
  it("finds problems and unreviewed AI text", () => {
    expect(ids("is:problem", ["lost"])).toEqual(["lost"]);
    const ai = { value: "x", provenance: { origin: "ORIGIN_AI" } };
    expect(hasUnreviewedAI({ description: { text: ai } })).toBe(true);
    expect(hasUnreviewedAI({ description: { text: { ...ai, provenance: { origin: "ORIGIN_AI", reviewed: true } } } })).toBe(false);
    expect(hasUnreviewedAI({ name: { value: "y", provenance: { origin: "ORIGIN_HUMAN" } } })).toBe(false);
  });
});

describe("places and summaries", () => {
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  it("finds where entities sit and what refs can point at", () => {
    expect(placeOf(rows.get("foyer-north")!)).toBe("foyer");
    expect(placeOf(rows.get("key")!)).toBe("hallway");
    expect(refOptions(state, "zone,room").map((r) => r.id)).toEqual(["hotel", "foyer", "hallway"]);
  });
  it("summarises components for cells", () => {
    expect(summary(rows.get("foyer-north")!.entity, "exit", rows)).toBe("Foyer north → Hallway");
    expect(summary(rows.get("key")!.entity, "location", rows)).toBe("Hallway");
    const gate = row("gate", "exit", { usable: { actions: [{ command: "unlock" }, { verb: "VERB_OPEN" }] } });
    expect(summary(gate.entity, "usable")).toBe("unlock, open");
  });
});

describe("label", () => {
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  it("prefers the name, names exits by where they go, else the id", () => {
    expect(label(rows.get("key"))).toBe("brass key");
    expect(label(rows.get("foyer-north"), rows)).toBe("north to Hallway");
    expect(label(rows.get("world"))).toBe("world");
  });
});

describe("usages", () => {
  it("finds every ref field pointing at an entity", () => {
    expect(usages(state, schema, "foyer")).toEqual([
      { id: "world", path: "spawn.start" },
      { id: "world", path: "spawn.entry" },
      { id: "foyer-north", path: "exit.from" },
    ]);
    expect(usages(state, schema, "hallway").map((u) => u.id)).toEqual(["foyer-north", "key"]);
  });
});

describe("helpers", () => {
  it("makes unique ids from names", () => {
    expect(slug("The Night Porter", new Set())).toBe("the-night-porter");
    expect(slug("Foyer", new Set(["foyer"]))).toBe("foyer-2");
    expect(slug("42 Steps", new Set())).toBe("e-42-steps");
  });
  it("sets and deletes nested values without touching the original", () => {
    const e = { id: "x", usable: { actions: [{ flag: "a" }, { flag: "b" }] } };
    expect(setIn(e, ["usable", "actions", 0], undefined)).toEqual({ id: "x", usable: { actions: [{ flag: "b" }] } });
    expect(setIn(e, ["location", "in"], "foyer")).toEqual({ ...e, location: { in: "foyer" } });
    expect(e.usable.actions).toHaveLength(2);
  });
  it("appends at apply time, so two queued adds both land", () => {
    const e = { id: "x", usable: { actions: [{ flag: "a" }] } };
    const once = setIn(e, ["usable", "actions", APPEND], { flag: "b" });
    expect((setIn(once, ["usable", "actions", APPEND], { flag: "c" }) as typeof e).usable.actions).toEqual([{ flag: "a" }, { flag: "b" }, { flag: "c" }]);
    expect(setIn({ id: "y" }, ["usable", "actions", APPEND], { flag: "a" })).toEqual({ id: "y", usable: { actions: [{ flag: "a" }] } });
  });
  it("offers only components that combine with the ones there", () => {
    expect(addable(state.entities[5], schema)).toEqual(["description", "usable", "clock"]);
    expect(addable(state.entities[2], schema)).toEqual(["description", "clock"]);
    expect(addable({ components: [] }, schema)).toHaveLength(schema.components.length);
  });
  it("starts new messages with their text fields", () => {
    expect(blank({ name: "actions", type: "message", message: "bellweather.world.v2.Action" }, schema)).toEqual({ result: { value: "" } });
    expect(blank({ name: "verb", type: "enum", enum: "bellweather.world.v2.Verb" }, schema)).toBe("VERB_OPEN");
  });
  it("links entities named in a load error, not file names", () => {
    expect(mentioned("world.textproto: entity key has an action without a verb", state)).toEqual(["key"]);
  });
});

describe("common", () => {
  it("keeps what every value shares and drops what differs", () => {
    const a = { in: "foyer", text: { value: "x", provenance: { who: "a" } }, list: [1, 2] };
    const b = { in: "foyer", text: { value: "y", provenance: { who: "a" } }, list: [1] };
    expect(common([a, b])).toEqual({ in: "foyer", text: { provenance: { who: "a" } } });
    expect(common([a, a])).toEqual(a);
    expect(common([1, 2])).toBeUndefined();
  });
});

describe("hierarchy", () => {
  it("nests by location, puts exits under their room, and keeps unplaced apart", () => {
    const t = hierarchy(state);
    const ids = (ns: { row: EntityRow }[]) => ns.map((n) => n.row.id);
    expect(ids(t.roots)).toEqual(["world", "hotel"]);
    expect(flatten(t.roots, new Set())).toEqual(["world", "hotel", "foyer", "foyer-north", "hallway", "key"]);
    expect(flatten(t.roots, new Set(["hotel"]))).toEqual(["world", "hotel"]);
    expect(ids(t.offstage)).toEqual(["ghost"]);
    expect(ids(t.lost)).toEqual(["lost"]);
  });
  it("shows a loop of locations as lost instead of hanging", () => {
    const loop: State = { ...state, entities: [row("a", "item", { location: { in: "b" } }), row("b", "item", { location: { in: "a" } })] };
    expect(flatten(hierarchy(loop).lost, new Set())).toEqual(["a", "b"]);
  });
});

describe("edit", () => {
  it("follows list entries past removals queued ahead of it", () => {
    let e = { id: "x", list: ["a", "b", "c"] };
    // Clicked one after another, before either ran: remove a (index 0),
    // remove b (index 1 when clicked), edit c (index 2 when clicked).
    const rmA = edit(["list", 0], new Removal());
    const rmB = edit(["list", 1], new Removal());
    const setC = edit(["list", 2], "C");
    e = rmA(e) as typeof e;
    e = rmB(e) as typeof e;
    e = setC(e) as typeof e;
    expect(e.list).toEqual(["C"]);
  });
  it("drops an edit whose entry was removed, and removes an edited entry", () => {
    let e = { id: "y", list: ["a", "b"] };
    // Type in a, then click its Remove: the edit runs first.
    const setA = edit(["list", 0], "A");
    const rmA = edit(["list", 0], new Removal());
    const setB = edit(["list", 1], "B");
    e = setA(e) as typeof e;
    e = rmA(e) as typeof e;
    e = setB(e) as typeof e;
    expect(e.list).toEqual(["B"]);
    // Removing a again does nothing more.
    expect((rmA(e) as typeof e).list).toEqual(["B"]);
    // A path made now uses the indices as they are now.
    expect((edit(["list", 0], "Z")(e) as typeof e).list).toEqual(["Z"]);
  });
  it("only moves paths in the same entity and list", () => {
    let e = { id: "z", one: ["a", "b"], two: ["c", "d"] };
    const set = edit(["two", 1], "D");
    e = edit(["one", 0], new Removal())(e) as typeof e;
    e = set(e) as typeof e;
    expect(e).toEqual({ id: "z", one: ["b"], two: ["c", "D"] });
  });
});

describe("placeFor", () => {
  const t = (name: string, inRef: string, offstage = false) => ({ name, label: name, icon: "", match: [], in: inRef, create: true, starts: [], hint: "", offstage });
  it("puts a new entity under the selection, or the nearest place up its chain", () => {
    const byId = (id: string) => state.entities.find((r) => r.id === id);
    expect(placeFor(t("item", "room", true), byId("hallway"), state)).toBe("hallway");
    expect(placeFor(t("item", "room", true), byId("key"), state)).toBe("hallway");
    expect(placeFor(t("room", "zone"), byId("key"), state)).toBe("hotel");
    expect(placeFor(t("item", "room", true), byId("world"), state)).toBe("");
    expect(placeFor(t("room", "zone"), byId("world"), state)).toBe("hotel");
  });
});
