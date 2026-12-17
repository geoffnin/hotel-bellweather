import { describe, expect, it } from "vitest";
import type { EntityRow, FactIndex } from "./api";
import { beatPace, clock, markReached, needsAll, paceEnd, playFrom, reachedFact, reachedText, readBeats } from "./beatsmodel";

const row = (id: string, components: string[], entity: Record<string, unknown>): EntityRow => ({ id, template: "", components, entity: { id, ...entity } });
const beat = (id: string, name: string, b: Record<string, unknown>) => row(id, ["beat"], { name: { value: name }, beat: b });

const entities: EntityRow[] = [
  row("hall", ["room"], { name: { value: "Hall" } }),
  row("den", ["room"], { name: { value: "Den" } }),
  beat("arrive", "Arrival", { order: 1, story: { value: "They arrive." }, reached: { start: true } }),
  beat("door", "A door", { order: 2, target_minutes: 6, late_minutes: 9, needs: ["arrive"], reached: { flag: "door" }, turns: [{ kind: "TURN_KIND_LATE", when: { value: "If nobody rings by 9:00" }, then: { value: "The clerk rings it." } }] }),
  beat("den-beat", "The den", { order: 3, target_minutes: 10, needs: ["door"], reached: { enters: "den" } }),
  beat("end", "Waking", { order: 4, target_minutes: 32, needs: ["den-beat"], ending: true, reached: { conditions: [{ entity: "phone", state: "answered" }] } }),
  beat("show", "The show", { story: { value: "A film." }, turns: [{ kind: "TURN_KIND_CARRY", when: { value: "If they watched it" }, then: { value: "They know who waves." }, to: "end" }] }),
];
const rows = new Map(entities.map((r) => [r.id, r]));

const index: FactIndex = {
  facts: [{ id: "flag:door", kind: "flag", name: "door", sets: ["bell/use"], clears: [], reads: ["hall-east"], reads_not: [] }],
  moments: [
    { id: "bell/use", kind: "action", label: "use bell", entity: "bell", room: "hall", sets: ["flag:door"], clears: [], reads: [], reads_not: [] },
    { id: "hall-east", kind: "exit", label: "east", entity: "hall-east", room: "hall", sets: [], clears: [], reads: ["flag:door"], reads_not: [] },
  ],
};

describe("beats", () => {
  it("reads the story in order and the side apart", () => {
    const { story, side, all } = readBeats(entities);
    expect(story.map((b) => [b.id, b.number])).toEqual([["arrive", "1"], ["door", "2"], ["den-beat", "3"], ["end", "4"]]);
    expect(side.map((b) => b.id)).toEqual(["show"]);
    expect(all.get("door")!.turns[0].kind).toBe("late");
    // A carry shows at the beat it changes.
    expect(all.get("end")!.because).toEqual([expect.objectContaining({ from: "show", when: "If they watched it" })]);
  });

  it("says what reaches a beat", () => {
    const { all } = readBeats(entities);
    expect(reachedText(all.get("arrive")!, rows)).toBe("the game starts");
    expect(reachedText(all.get("den-beat")!, rows)).toBe("someone walks into Den");
    expect(reachedText(all.get("end")!, rows)).toBe("phone is answered");
    expect(reachedFact(all.get("door")!)).toBe("flag:door");
    expect(reachedFact(all.get("end")!)).toBe("state:phone.answered");
  });

  it("plays from a beat with every beat before it reached", () => {
    const { all } = readBeats(entities);
    expect(needsAll("end", all)).toEqual(["den-beat", "door", "arrive"]);
    expect(playFrom("end", all, index)).toEqual({ room: "den", facts: ["flag:door"], carry: [] });
    expect(playFrom("den-beat", all, index)).toEqual({ room: "hall", facts: ["flag:door"], carry: [] });
    expect(playFrom("arrive", all, index)).toEqual({ room: "", facts: [], carry: [] });
  });

  it("scales the pace strip and writes times", () => {
    const { story } = readBeats(entities);
    expect(paceEnd(story)).toBe(40);
    expect(clock(6)).toBe("6:00");
    expect(clock(2.5)).toBe("2:30");
  });
});

describe("beats in a game", () => {
  const snap = { started: true, elapsedMs: 0, flags: ["door"], states: [], locations: { "player:a": "den" }, players: [{ id: "player:a", name: "A", connected: true }] } as unknown as import("./api").PlaySnapshot;
  it("marks beats as they are reached and their pace", () => {
    const { all } = readBeats(entities);
    const seen = new Map<string, number>();
    expect(markReached(seen, all.values(), { ...snap, elapsedMs: 7 * 60000 })).toBe(true);
    expect([...seen.keys()].sort()).toEqual(["arrive", "den-beat", "door"]);
    expect(markReached(seen, all.values(), { ...snap, elapsedMs: 8 * 60000 })).toBe(false);
    expect(seen.get("door")).toBe(7 * 60000);
    expect(beatPace(all.get("door")!, seen.get("door"), 0)).toBe("on-time");
    expect(beatPace(all.get("den-beat")!, 11 * 60000, 0)).toBe("late");
    expect(beatPace(all.get("end")!, undefined, 33 * 60000)).toBe("overdue");
    expect(beatPace(all.get("show")!, undefined, 99 * 60000)).toBe("waiting");
  });
});
