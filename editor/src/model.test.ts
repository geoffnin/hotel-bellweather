import { describe, expect, it } from "vitest";
import type { EntityRow, Schema, State } from "./api";
import { addable, APPEND, blank, label, mentioned, outline, setIn, slug, usages } from "./model";

const row = (id: string, kind: EntityRow["kind"], entity: Record<string, unknown>, file = "hotel.textproto"): EntityRow => ({
  id,
  kind,
  file,
  components: Object.keys(entity).filter((k) => k !== "id" && k !== "name"),
  entity: { id, ...entity },
});

const state: State = {
  world: "hotel",
  author: "test",
  revision: 1,
  problem: "",
  files: [{ path: "hotel.textproto", dirty: false }],
  dialogues: [],
  flags: [],
  entities: [
    row("world", "world", { world: {}, spawn: { start: "foyer", entry: "foyer" } }, "world.textproto"),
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
  components: [],
  marks: ["world", "zone", "room", "exit"],
  allowed: { item: ["location", "description", "portable", "usable", "clock"] },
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

describe("outline", () => {
  const o = outline(state);
  it("nests rooms in zones and things and exits in rooms", () => {
    expect(o.zones.map((z) => z.row.id)).toEqual(["hotel"]);
    expect(o.zones[0].children.map((c) => c.row.id)).toEqual(["foyer", "hallway"]);
    expect(o.zones[0].children[0].children.map((c) => c.row.id)).toEqual(["foyer-north"]);
    expect(o.zones[0].children[1].children.map((c) => c.row.id)).toEqual(["key"]);
  });
  it("keeps offstage things and broken places apart", () => {
    expect(o.offstage.map((r) => r.id)).toEqual(["ghost"]);
    expect(o.unplaced.map((n) => n.row.id)).toEqual(["lost"]);
  });
  it("keeps what is inside an unplaced room", () => {
    const noZone = { ...state, entities: state.entities.filter((r) => r.id !== "hotel") };
    const lost = outline(noZone).unplaced;
    expect(lost.map((n) => n.row.id)).toEqual(["foyer", "hallway", "lost"]);
    expect(lost[0].children.map((c) => c.row.id)).toEqual(["foyer-north"]);
    expect(lost[1].children.map((c) => c.row.id)).toEqual(["key"]);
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
  it("offers only supported, missing, non-kind components", () => {
    expect(addable(state.entities[5], schema)).toEqual(["description", "usable", "clock"]);
  });
  it("starts new messages with their text fields", () => {
    expect(blank({ name: "actions", type: "message", message: "bellweather.world.v2.Action" }, schema)).toEqual({ result: { value: "" } });
    expect(blank({ name: "verb", type: "enum", enum: "bellweather.world.v2.Verb" }, schema)).toBe("VERB_OPEN");
  });
  it("links entities named in a load error, not file names", () => {
    expect(mentioned("hotel.textproto: item key has an action without a verb", state)).toEqual(["key"]);
  });
});
