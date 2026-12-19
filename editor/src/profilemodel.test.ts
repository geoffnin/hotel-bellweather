import { describe, expect, it } from "vitest";
import type { Entity } from "./api";
import {
  counts, coverage, defaultView, editAsks, editSample, fromScores, greeting, nearest, pointIn, pointWords, putFilled, readProfile, sampleAt,
  pick, sheetBlocks, status, subjects, suggestedAnchors, unsure, viewPoints,
  editOffTopic, outcomeWords, scoreboard, type Tested,
} from "./profilemodel";

const ai = (value: string, reviewed = false) => ({ value, provenance: { origin: "ORIGIN_AI", reviewed } });
const clerk: Entity = {
  id: "clerk",
  speech: { dialogue: "dialogue/clerk.textproto" },
  profile: {
    voice: { value: "Quiet." },
    axes: [{ id: "politeness", low: "rude", high: "polite" }, { id: "formality", low: "casual", high: "formal" }, { id: "mood", low: "annoyed", high: "warm" }],
    samples: [
      { topic: "key", at: [1, 1, 0], line: { value: "Of course." }, anchor: true },
      { topic: "key", at: [-1, 1, 0], line: { value: "The lounge." }, anchor: true },
      { topic: "key", at: [0, 0, -2], instruction: { value: "annoyed" }, anchor: true },
      { topic: "key", at: [0, 0, 0], line: ai("Mm."), fit: 0.3 },
      { topic: "key", at: [0, 1, 0], line: ai("Indeed."), fit: 0.8 },
      { topic: "key", at: [2, 0, 0], line: ai("Certainly.", true), fit: 0.2 },
      { on: "LINE_ON_GREETING", at: [0, 0, 0], line: { value: "Evening." }, anchor: true },
    ],
    asks: [{ topic: "bell", says: [{ value: "what is the bell" }] }],
    topic_threshold: 0.5,
  },
};
const key = { on: "", topic: "key" };

describe("profile", () => {
  const p = readProfile(clerk)!;
  it("reads samples and statuses", () => {
    expect(p.axes).toHaveLength(3);
    expect(p.threshold).toBe(0.5);
    expect(status(sampleAt(p, key, [1, 1, 0]), [1, 1, 0])).toBe("anchor");
    expect(status(sampleAt(p, key, [0, 0, -2]), [0, 0, -2])).toBe("described");
    expect(status(sampleAt(p, key, [0, 0, 0]), [0, 0, 0])).toBe("unsure");
    expect(status(sampleAt(p, key, [0, 1, 0]), [0, 1, 0])).toBe("filled");
    // A reviewed AI line is kept, however low its fit.
    expect(status(sampleAt(p, key, [2, 0, 0]), [2, 0, 0])).toBe("filled");
    expect(status(undefined, [0, -2, 0])).toBe("suggested");
    expect(status(undefined, [1, 1, 1])).toBe("empty");
    expect(sampleAt(p, greeting, [0, 0, 0])?.line?.value).toBe("Evening.");
  });
  it("lists subjects: greeting, fallback, then topics", () => {
    expect(subjects(p, ["lounge"]).map((s) => s.on || s.topic)).toEqual(["LINE_ON_GREETING", "LINE_ON_ANYTHING", "bell", "key", "lounge"]);
  });
  it("counts and queues the unsure lines", () => {
    expect(counts(p, key)).toMatchObject({ anchors: 3, filled: 3, unsure: 1, points: 125 });
    expect(unsure(p, key).map((s) => s.at)).toEqual([[0, 0, 0]]);
  });
  it("suggests neutral and each axis' ends", () => {
    expect(suggestedAnchors(2)).toEqual([[0, 0], [-2, 0], [2, 0], [0, -2], [0, 2]]);
  });
  it("says points in words, leaving out neutral axes", () => {
    expect(pointWords(p.axes, [-2, 1, 0])).toBe("very rude, formal");
    expect(pointWords(p.axes, [0, 0, 0])).toBe("neutral");
  });
  it("lays a view out with the high end on top", () => {
    const v = { ...defaultView(3), hold: [0, 0, -2] };
    expect(pointIn(v, 0, 0)).toEqual([-2, 2, -2]);
    expect(pointIn(v, 4, 4)).toEqual([2, -2, -2]);
    expect(viewPoints(v)).toHaveLength(25);
    expect(viewPoints({ x: 0, y: -1, hold: [0] })).toEqual([[-2], [-1], [0], [1], [2]]);
  });
  it("finds the nearest line and sums a pair of axes", () => {
    expect(nearest(p.samples.filter((s) => s.topic === "key"), [1.2, 0.9, 0.1])?.sample.line?.value).toBe("Of course.");
    const g = coverage(p, key, 0, 1);
    expect(g[1][3]).toBeCloseTo(1 / 5);
    expect(g[2][2]).toBeCloseTo(1 / 5);
    expect(g[4][2]).toBe(0);
  });
  it("rounds a judge's reading to a cell", () => {
    expect(fromScores([{ at: -1.6 }, { at: 0.4 }, { at: 2.4 }]).cell).toEqual([-2, 0, 2]);
  });
});

describe("edits", () => {
  it("adds, changes and drops samples", () => {
    let e = editSample(clerk, key, [2, 2, 2], (s) => ({ ...s, line: { value: "Splendid." }, anchor: true }));
    expect(readProfile(e)!.samples).toHaveLength(8);
    e = editSample(e, key, [2, 2, 2], (s) => ({ ...s, line: undefined, anchor: false }));
    expect(readProfile(e)!.samples).toHaveLength(7);
  });
  it("fills only points without a line or anchor", () => {
    const e = putFilled(clerk, key, [{ at: [1, 1, 0], text: ai("x"), fit: 0.9 }, { at: [1, 1, 1], text: ai("Gladly."), fit: 0.9 }]);
    const p = readProfile(e)!;
    expect(sampleAt(p, key, [1, 1, 0])?.line?.value).toBe("Of course.");
    expect(sampleAt(p, key, [1, 1, 1])).toMatchObject({ anchor: false, fit: 0.9 });
  });
  it("edits asks", () => {
    expect(readProfile(editAsks(clerk, "key", [{ value: "where is the key" }]))!.asks).toHaveLength(2);
    expect(readProfile(editAsks(clerk, "bell", []))!.asks).toHaveLength(0);
  });
});

describe("sheet", () => {
  it("reads headings, hints and paragraphs", () => {
    const md = "## Voice\n<!-- How they talk. -->\nQuiet, proper\nand brief.\n\n## Never\n<!-- What they won't do. -->\n";
    expect(sheetBlocks(md)).toEqual([
      { kind: "heading", text: "Voice" },
      { kind: "hint", text: "How they talk." },
      { kind: "para", text: "Quiet, proper and brief." },
      { kind: "heading", text: "Never" },
      { kind: "hint", text: "What they won't do." },
    ]);
  });
});

describe("mood", () => {
  const moody: Entity = {
    id: "clerk",
    profile: {
      axes: [{ id: "politeness", low: "rude", high: "polite" }, { id: "formality", low: "casual", high: "formal", rest: 1 }],
      moods: [{ id: "patience", low: "impatient", high: "patient", rest: 1 }, { id: "composure", low: "panicked", high: "calm", rest: 2, fixed: true }, { id: "warmth", low: "hostile", high: "close" }],
      influences: [
        { axis: "politeness", mood: "patience", weight: 2 },
        { axis: "politeness", player: "politeness", weight: 1 },
        { axis: "formality", mood: "warmth", weight: -1 },
        { axis: "formality", mood: "composure", weight: 1 },
      ],
    },
  };
  const p = readProfile(moody)!;
  it("reads dials, rests and pushes", () => {
    expect(p.moods.map((m) => [m.id, m.rest, m.fixed])).toEqual([["patience", 1, false], ["composure", 2, true], ["warmth", 0, false]]);
    expect(p.axes[1].rest).toBe(1);
    expect(p.influences[1]).toEqual({ axis: "politeness", mood: "", player: "politeness", weight: 1 });
  });
  it("picks a point from the mood at rest", () => {
    // politeness: 0 + 1*1 = 1; formality: 1 + (-0.5*0) + 0.5*2 = 2.
    expect(pick(p, {}).cell).toEqual([1, 2]);
  });
  it("moves with the dials but not with fixed ones", () => {
    expect(pick(p, { patience: -2, warmth: 2, composure: -2 }).cell).toEqual([-2, 1]);
  });
  it("takes the player's tone and keeps to the matrix", () => {
    const r = pick(p, { patience: 2 }, [-2, 0]);
    expect(r.exact[0]).toBe(1); // 2 from patience, -1 from a rude player
    expect(pick(p, { patience: 2 }, [2, 0]).cell[0]).toBe(2); // 3, kept to 2
  });
});

describe("matching", () => {
  it("keeps counter-examples beside a topic's asks", () => {
    const e = editAsks(clerk, "bell", [{ value: "I collect keys" }], "not");
    const a = readProfile(e)!.asks.find((x) => x.topic === "bell")!;
    expect(a.not.map((t) => t.value)).toEqual(["I collect keys"]);
    expect(a.says.length).toBeGreaterThan(0);
    // A topic goes only when it has neither.
    const gone = editAsks(editAsks(e, "bell", [], "says"), "bell", [], "not");
    expect(readProfile(gone)!.asks.find((x) => x.topic === "bell")).toBeUndefined();
  });

  it("edits off-topic lines and drops the field when empty", () => {
    const e = editOffTopic(clerk, [{ value: "nice weather" }]);
    expect(readProfile(e)!.offTopic).toHaveLength(1);
    expect((editOffTopic(e, []).profile as Record<string, unknown>).off_topic).toBeUndefined();
  });

  const r = (x: Partial<Tested>): Tested => ({ topic: "", got: "", score: 0, outcome: "none", expects: "nothing", pass: true, ...x });
  it("counts the scoreboard by what each sentence expects", () => {
    const b = scoreboard([
      r({ expects: "match", topic: "key", got: "key", outcome: "answer", pass: true }),
      r({ expects: "match", topic: "key", got: "bell", outcome: "answer", pass: false }),
      r({ expects: "match", topic: "key", got: "key", outcome: "none", pass: false }),
      r({ expects: "nothing", pass: true }),
      r({ expects: "clarify", between: ["key", "bell"], outcome: "answer", pass: false }),
    ]);
    expect(b).toMatchObject({ total: 5, pass: 2, match: { total: 3, pass: 1, wrong: 1, missed: 1, asked: 0 }, nothing: { total: 1, pass: 1 }, clarify: { total: 1, pass: 0 } });
  });

  it("says why a sentence did what it did", () => {
    const name = (t: string) => t.toUpperCase();
    expect(outcomeWords(r({ outcome: "answer", got: "key" }), name, 0.5)).toBe("answered KEY");
    expect(outcomeWords(r({ outcome: "clarify", choices: ["key", "bell"] }), name, 0.5)).toBe("asked: KEY or BELL?");
    expect(outcomeWords(r({ score: 0.42 }), name, 0.5)).toBe("fallback: 0.42 < 0.50");
    expect(outcomeWords(r({ score: 0.7, blocked: "nice weather" }), name, 0.5)).toBe("fallback: “nice weather” scored higher");
  });
});
