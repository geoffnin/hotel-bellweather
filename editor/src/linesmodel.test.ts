import { describe, expect, it } from "vitest";
import { BANDS, cell, conditions, lines, pick, reach, rows, sayWords } from "./linesmodel";

const t = (value: string) => ({ value });
const d = {
  lines: [
    { on: "LINE_ON_GREETING", text: t("Evening. The {key}?") },
    { on: "LINE_ON_ANYTHING", text: t("Couldn't say.") },
    { topic: "key", text: t("In the {lounge}."), again: t("The {lounge}.") },
    { topic: "key", text: t("Between us, ask the {manager}."), when: { tones: ["TONE_CHARM"] }, rapport: 1 },
    { topic: "manager", text: t("Not after dark."), when: { rapport_at_least: 2 } },
    { topic: "attic", text: t("No.") },
  ],
};
const ls = lines(d);
const none = new Set<string>();

describe("topic lines", () => {
  it("reads lines and scores conditions", () => {
    expect(ls.map((l) => l.score)).toEqual([0, 0, 0, 1, 1, 0]);
    expect(ls[2].on).toBe("");
    expect(conditions(ls[3])).toEqual(["charm"]);
    expect(conditions(ls[4])).toEqual(["rapport ≥ 2"]);
  });

  it("picks the most specific line that holds", () => {
    expect(pick(ls, "", "TONE_ASK", 0, none)?.index).toBe(0);
    expect(pick(ls, "key", "TONE_ASK", 0, none)?.index).toBe(2);
    expect(pick(ls, "key", "TONE_CHARM", 0, none)?.index).toBe(3);
    expect(pick(ls, "manager", "TONE_ASK", 0, none)?.index).toBe(1);
    expect(pick(ls, "manager", "TONE_ASK", 2, none)?.index).toBe(4);
  });

  it("lays lines out by rapport band", () => {
    const r = rows(ls);
    expect(r.map((x) => x.key)).toEqual(["LINE_ON_GREETING", "t:key", "t:manager", "t:attic", "LINE_ON_ANYTHING"]);
    const manager = r[2];
    expect(BANDS.map((b) => cell(ls, manager, b).kind)).toEqual(["gap", "gap", "own", "own"]);
    expect(BANDS.map((b) => cell(ls, r[1], b).kind)).toEqual(["shared", "own", "shared", "shared"]);
  });

  it("finds how each topic is first heard of", () => {
    const m = reach(ls);
    expect(m.get("key")).toBe("greeting");
    expect(m.get("lounge")).toBe("key");
    expect(m.get("manager")).toBe("key");
    expect(m.get("attic")).toBe("");
  });
});

describe("sayWords", () => {
  it("lists the id, names, aliases and a long name's last word", () => {
    expect(sayWords("key", { name: { value: "the brass key" } })).toEqual(["key", "brass key"]);
    expect(sayWords("clerk", { name: { value: "a clerk" }, introduction: { name: { value: "Mr. Alder" } }, aliases: { words: ["night clerk"] } })).toEqual(["clerk", "mr. alder", "alder", "night clerk"]);
  });
});
