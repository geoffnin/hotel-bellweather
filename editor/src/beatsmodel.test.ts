import { describe, expect, it } from "vitest";
import type { EntityRow, FactIndex } from "./api";
import { beatLabel, pressured, steps, beatOfFact, beatPace, beatHolds, beatRooms, flagWhen, clock, paceTicks, reachFacts, markReached, needsAll, paceEnd, playFrom, reachedFact, reachedText, readBeats, playWords, tracked } from "./beatsmodel";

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
    expect(playFrom("end", all, index).from).toEqual({ room: "den", facts: ["flag:door"], carry: [] });
    // The room where the door flag was set, not where it is read.
    expect(playFrom("den-beat", all, index).from).toEqual({ room: "hall", facts: ["flag:door"], carry: [] });
    expect(playFrom("arrive", all, index)).toEqual({ from: { room: "", facts: [], carry: [] }, missing: [] });
  });

  it("names facts as the beats they reach, in story time", () => {
    const { all } = readBeats(entities);
    expect(beatOfFact("flag:door", all)?.id).toBe("door");
    expect(beatOfFact("state:phone.answered", all)?.id).toBe("end");
    expect(beatOfFact("flag:other", all)).toBeUndefined();
    // The engine's own flag for the start is the start beat.
    expect(beatOfFact("flag:started", all)?.id).toBe("arrive");
    expect(beatLabel(all.get("door")!)).toBe("Beat 2 · A door");
    expect(beatLabel(all.get("show")!)).toBe("Side · The show");
    expect(flagWhen("door", false, all)).toBe("after beat 2");
    expect(flagWhen("door", true, all)).toBe("before beat 2");
    expect(flagWhen("other", true, all)).toBe("not other");
  });

  it("finds the rooms a beat touches", () => {
    const { all } = readBeats(entities);
    expect(beatRooms(all.get("door")!, index)).toEqual(new Map([["hall", { sets: true, clears: false, reads: true }]]));
    expect(beatRooms(all.get("den-beat")!, index)).toEqual(new Map([["den", { sets: true, clears: false, reads: false }]]));
    expect(beatRooms(all.get("arrive")!, index).size).toBe(0);
  });

  it("says when a needed beat is reached in a room the setup doesn't start in", () => {
    // Starts in the den, where the den beat is reached: nothing missing.
    expect(playFrom("end", readBeats(entities).all, index).missing).toEqual([]);
    const late = readBeats([...entities.filter((r) => r.id !== "end"), beat("end", "Waking", { order: 4, needs: ["door", "den-beat"], reached: { flag: "x" } })]).all;
    // The door's setter room (hall) comes first, so the den beat isn't reached.
    expect(playFrom("end", late, index)).toEqual({ from: { room: "hall", facts: ["flag:door"], carry: [] }, missing: ["The den: someone in den"] });
  });

  it("scales the pace strip and writes times", () => {
    const { story } = readBeats(entities);
    expect(paceEnd(story)).toBe(40);
    expect(clock(6)).toBe("6:00");
    expect(clock(2.5)).toBe("2:30");
    expect(clock(59999 / 60000)).toBe("1:00");
    expect(paceTicks(40)).toEqual([0, 10, 20, 30, 40]);
    expect(paceTicks(600010).length).toBeLessThanOrEqual(10);
  });
});

describe("beats reached by several things", () => {
  const both = beat("lit", "Lit", { order: 1, reached: { conditions: [{ entity: "moon", state: "lit" }, { entity: "crown", state: "lit" }, { entity: "pine", state: "lit", unset: true }, { entity: "key", in: "vault", unset: true }] } });
  const after = beat("after", "After", { order: 2, needs: ["lit"] });
  const { all } = readBeats([...entities, both, after]);
  it("needs every state, honours unset, and says what a setup can't do", () => {
    const b = all.get("lit")!;
    expect(reachFacts(b)).toEqual(["state:moon.lit", "state:crown.lit"]);
    expect(reachedText(b, rows)).toBe("moon is lit and crown is lit and pine is not lit and key is not in vault");
    const p = playFrom("after", all, { facts: [], moments: [] });
    expect(p.from.facts).toEqual(["state:moon.lit", "state:crown.lit"]);
    expect(p.missing).toEqual(["Lit: key not in vault"]);
    const dark = beat("dark", "Dark", { order: 3, reached: { conditions: [{ entity: "moon", state: "lit", unset: true }] } });
    const both = beat("both", "Both", { order: 4, needs: ["lit", "dark"] });
    const q = readBeats([...entities, all.get("lit") && beat("lit", "Lit", { order: 1, reached: { conditions: [{ entity: "moon", state: "lit" }] } }), dark, both].filter(Boolean) as EntityRow[]);
    expect(playFrom("both", q.all, { facts: [], moments: [] })).toEqual({ from: { room: "", facts: [], carry: [] }, missing: ["moon.lit both set and unset"] });
    // The map lens rings a room that clears a state the beat needs unset.
    const lamp = { id: "lamp/use", kind: "action", label: "use lamp", entity: "lamp", room: "hall", sets: [], clears: ["state:pine.lit"], reads: [], reads_not: [] };
    expect(beatRooms(b, { facts: [], moments: [lamp] })).toEqual(new Map([["hall", { sets: true, clears: false, reads: false }]]));
    // A room that undoes a state the beat needs set is not where it happens.
    const blow = { ...lamp, id: "moon/blow", clears: ["state:moon.lit"] };
    expect(beatRooms(b, { facts: [], moments: [blow] })).toEqual(new Map([["hall", { sets: false, clears: true, reads: false }]]));
    const snap = { started: true, flags: [], states: ["moon.lit", "crown.lit"], locations: { key: "hall" }, players: [] };
    expect(beatHolds(b, snap)).toBe(true);
    expect(beatHolds(b, { ...snap, locations: { key: "vault" } })).toBe(false);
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

  it("numbers a lobby beat 0, letters variants and tells jumps apart", () => {
    const { story, all } = readBeats([
      beat("wait", "Waiting", { order: 1, reached: { lobby: true } }),
      beat("go", "Go", { order: 2, reached: { start: true }, outcomes: [{ name: { value: "Well" }, next: "win" }, { name: { value: "Badly" }, next: "lose" }, { name: { value: "Disaster" }, next: "lost" }] }),
      beat("lost", "Lost", { order: 9, ending: true }),
      beat("win", "Win", { order: 3, needs: ["go"] }),
      beat("lose", "Lose", { order: 3, needs: ["go"] }),
      beat("after-lose", "After losing", { order: 4, needs: ["lose"] }),
    ]);
    expect(story.map((b) => [b.id, b.number])).toEqual([["wait", "0"], ["go", "1"], ["win", "2A"], ["lose", "2B"], ["after-lose", "3"], ["lost", "4"]]);
    expect(all.get("lose")!.via).toEqual([{ beat: "go", outcome: "Badly", jump: false }]);
    // An outcome that skips the next step jumps.
    expect(all.get("lost")!.via).toEqual([{ beat: "go", outcome: "Disaster", jump: true }]);
    expect(steps(story).map((st) => st.map((b) => b.id))).toEqual([["wait"], ["go"], ["win", "lose"], ["after-lose"], ["lost"]]);
    expect(pressured(all.get("wait")!)).toBe(false);
    expect(pressured(all.get("go")!)).toBe(true);
    expect(reachedText(all.get("wait")!, new Map())).toBe("players are in the lobby, before the game starts");
  });
});

describe("planned beats", () => {
  it("says a beat nothing marks starts after the beats it needs", () => {
    const rows = [
      beat("call", "The call", { order: 1, reached: { flag: "rang" } }),
      beat("late", "Too late", { order: 2, needs: ["call"] }),
      beat("idea", "An idea", { order: 3 }),
    ];
    const { all } = readBeats(rows);
    expect(tracked(all.get("call")!)).toBe(true);
    expect(tracked(all.get("late")!)).toBe(false);
    expect(playWords(all.get("call")!, all).text).toBe("Play from beat 1");
    expect(playWords(all.get("late")!, all).text).toBe("Play from the end of beat 1");
    expect(playWords(all.get("idea")!, all).text).toBe("Play from the start");
  });
});
