import { describe, expect, it } from "vitest";
import type { EntityRow, FactIndex } from "./api";
import { beatHolds, beatLabel, beatOfFact, beatRooms, beatWarnings, flagWhen, linkOwner, markReached, observedFacts, observedText, playFrom, playWords, readBeats, tracked } from "./beatsmodel";

const row = (id: string, components: string[], entity: Record<string, unknown>): EntityRow => ({ id, template: "", components, entity: { id, ...entity } });
const beat = (id: string, name: string, b: Record<string, unknown>) => row(id, ["beat"], { name: { value: name }, beat: b });

const entities: EntityRow[] = [
  row("hall", ["room"], { name: { value: "Hall" } }),
  row("den", ["room"], { name: { value: "Den" } }),
  row("bell", ["location", "usable"], { name: { value: "bell" }, location: { in: "hall" } }),
  beat("arrive", "Arrival", { story: { value: "They arrive." }, observed: { start: true } }),
  beat("door", "A door", { links: ["bell#ring", "hall-east"], observed: { flag: "door" } }),
  beat("den-beat", "The den", { observed: { enters: "den" } }),
  beat("idea", "An idea", { story: { value: "Something, one day." } }),
  beat("end", "Waking", { links: ["phone"], observed: { conditions: [{ entity: "phone", state: "answered" }] } }),
];
const rows = new Map(entities.map((r) => [r.id, r]));

const index: FactIndex = {
  facts: [{ id: "flag:door", kind: "flag", name: "door", sets: ["bell#ring"], clears: [], reads: ["hall-east"], reads_not: [] }],
  moments: [
    { id: "bell#ring", kind: "action", label: "Use bell", entity: "bell", room: "hall", sets: ["flag:door"], clears: [], reads: [], reads_not: [] },
    { id: "hall-east", kind: "exit", label: "east", entity: "hall-east", room: "hall", sets: [], clears: [], reads: ["flag:door"], reads_not: [] },
  ],
};

describe("beats", () => {
  it("reads the story in the order of the world file", () => {
    const { story, all } = readBeats(entities);
    expect(story.map((b) => [b.id, b.number])).toEqual([["arrive", 1], ["door", 2], ["den-beat", 3], ["idea", 4], ["end", 5]]);
    expect(all.get("door")!.links).toEqual(["bell#ring", "hall-east"]);
    expect(beatLabel(all.get("door")!)).toBe("Beat 2 · A door");
    expect(linkOwner("bell#ring")).toBe("bell");
    expect(linkOwner("file:dialogue/clerk.textproto#intro")).toBe("file:dialogue/clerk.textproto");
  });

  it("says how a playtest can tell a beat has happened", () => {
    const { all } = readBeats(entities);
    expect(observedText(all.get("arrive")!, rows)).toBe("the game starts");
    expect(observedText(all.get("den-beat")!, rows)).toBe("someone walks into Den");
    expect(observedText(all.get("end")!, rows)).toBe("phone is answered");
    expect(observedFacts(all.get("door")!)).toEqual(["flag:door"]);
    // A beat with nothing observed is still a beat: an idea, not tracked.
    expect(tracked(all.get("idea")!)).toBe(false);
    expect(observedText(all.get("idea")!, rows)).toBe("");
  });

  it("names facts as the beats they mark, in story time", () => {
    const { all } = readBeats(entities);
    expect(beatOfFact("flag:door", all)?.id).toBe("door");
    expect(beatOfFact("state:phone.answered", all)?.id).toBe("end");
    expect(beatOfFact("flag:started", all)?.id).toBe("arrive");
    expect(beatOfFact("flag:other", all)).toBeUndefined();
    expect(flagWhen("door", false, all)).toBe("after beat 2");
    expect(flagWhen("door", true, all)).toBe("before beat 2");
    expect(flagWhen("other", true, all)).toBe("not other");
  });

  it("plays from a beat with the beats before it observed", () => {
    const { all } = readBeats(entities);
    // In the room of the nearest beat before it: the den.
    expect(playFrom("idea", all, index)).toEqual({ from: { room: "den", facts: ["flag:door"], carry: [] }, missing: [] });
    // An earlier beat observed in another room than the start is not.
    expect(playFrom("end", all, index).missing).toEqual([]);
    expect(playFrom("arrive", all, index)).toEqual({ from: { room: "", facts: [], carry: [] }, missing: [] });
    expect(playWords(all.get("arrive")!).text).toBe("Play from the start");
    expect(playWords(all.get("end")!).text).toBe("Play from beat 5");
  });

  it("finds the rooms a beat happens in: its links and where it is marked", () => {
    const { all } = readBeats(entities);
    expect(beatRooms(all.get("door")!, index, rows)).toEqual(new Map([["hall", { sets: true, clears: false, reads: true }]]));
    expect(beatRooms(all.get("den-beat")!, index, rows)).toEqual(new Map([["den", { sets: true, clears: false, reads: false }]]));
    // A room that clears a state the beat needs unset moves toward it.
    const lit = readBeats([beat("dark", "Dark", { observed: { conditions: [{ entity: "lamp", state: "lit", unset: true }] } })]).all.get("dark")!;
    const blow = { id: "lamp/blow", kind: "action" as const, label: "blow", entity: "lamp", room: "den", sets: [], clears: ["state:lamp.lit"], reads: [], reads_not: [] };
    expect(beatRooms(lit, { facts: [], moments: [blow] }, rows)).toEqual(new Map([["den", { sets: true, clears: false, reads: false }]]));
  });

  it("keeps the loader's warnings about each beat", () => {
    const w = ["beat door: links to bell#knock, an action or handler id the entity doesn't have", "beat other: x"];
    expect(beatWarnings("door", w)).toEqual(["links to bell#knock, an action or handler id the entity doesn't have"]);
    expect(beatWarnings("door", undefined)).toEqual([]);
  });
});

describe("beats in a game", () => {
  const snap = { started: true, elapsedMs: 0, flags: ["door"], states: [], locations: { "player:a": "den" }, players: [{ id: "player:a", name: "A", connected: true }] } as unknown as import("./api").PlaySnapshot;
  it("marks beats as they are seen", () => {
    const { all } = readBeats(entities);
    const seen = new Map<string, number>();
    expect(markReached(seen, all.values(), { ...snap, elapsedMs: 7 * 60000 })).toBe(true);
    expect([...seen.keys()].sort()).toEqual(["arrive", "den-beat", "door"]);
    expect(markReached(seen, all.values(), { ...snap, elapsedMs: 8 * 60000 })).toBe(false);
    expect(seen.get("door")).toBe(7 * 60000);
    expect(beatHolds(all.get("end")!, { ...snap, states: ["phone.answered"] })).toBe(true);
    expect(beatHolds(all.get("idea")!, snap)).toBe(false);
  });
});
