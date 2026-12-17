import { describe, expect, it } from "vitest";
import type { PlayEntry } from "./api";
import { clock, lately, logRow, merge, placements, relative, toggle, transcript } from "./playmodel";

const entries: PlayEntry[] = [
  { seq: 0, at: 0, message: { type: "event", stream: "command", kind: "lobby", text: "You start a game." } },
  { seq: 1, at: 10, message: { type: "room", name: "The car", exits: [{ dir: "out" }], people: [], things: [{ name: "radio" }] } },
  { seq: 2, at: 61_000, typed: "look" },
  { seq: 3, at: 61_010, message: { type: "event", stream: "world", kind: "say", text: "Rain drums on the roof." } },
  { seq: 4, at: 62_000, typed: "take moon" },
  { seq: 5, at: 62_000, error: { code: "NO_TARGET", message: "There's no moon here." } },
];

describe("transcript", () => {
  it("keeps what a player reads and drops panes", () => {
    expect(transcript(entries).map((l) => [l.kind, l.text])).toEqual([
      ["command", "You start a game."],
      ["typed", "look"],
      ["world", "Rain drums on the roof."],
      ["typed", "take moon"],
      ["error", "There's no moon here."],
    ]);
  });
});

describe("logRow", () => {
  it("labels events by stream and kind", () => {
    expect(logRow(entries[3])).toMatchObject({ time: "1:01", label: "world · say", group: "event" });
  });
  it("names who a watched message went to", () => {
    expect(logRow({ ...entries[3], to: ["Bo", "Cy"] })).toMatchObject({ label: "→ Bo, Cy · world · say" });
  });
  it("summarises panes", () => {
    expect(logRow(entries[1])).toMatchObject({ label: "room", group: "pane", text: "The car · exits out · things radio" });
  });
  it("shows refusals with their code", () => {
    expect(logRow(entries[5])).toMatchObject({ label: "NO_TARGET", group: "error" });
  });
});

describe("merge", () => {
  it("appends only newer entries and keeps the cap", () => {
    const a = merge([], entries.slice(0, 3));
    expect(merge(a, entries.slice(1, 3))).toBe(a);
    expect(merge(a, entries, 4).map((e) => e.seq)).toEqual([2, 3, 4, 5]);
  });
});

it("clock", () => {
  expect(clock(0)).toBe("0:00");
  expect(clock(125_400)).toBe("2:05");
});

describe("debugger helpers", () => {
  it("relative", () => {
    expect(relative(12_500, 10_000)).toBe("in 2.5s");
    expect(relative(10_000, 10_020)).toBe("now");
    expect(relative(0, 75_000)).toBe("1:15 ago");
  });
  it("lately", () => {
    expect([...lately([{ changes: [{ subject: "a" }] }, { changes: [{ subject: "b" }, { subject: "" }] }])]).toEqual(["b"]);
    expect(lately([]).size).toBe(0);
  });
  it("placements puts players first, then by place", () => {
    const got = placements({ key: "vault", "player:1": "foyer", bell: "foyer" }, [{ id: "player:1", name: "Ada" }]);
    expect(got.map((p) => p.id)).toEqual(["player:1", "bell", "key"]);
    expect(got[0].name).toBe("Ada");
  });
  it("toggle", () => {
    expect(toggle(["a"], "b")).toEqual(["a", "b"]);
    expect(toggle(["a", "b"], "a")).toEqual(["b"]);
  });
  it("merge works on history too", () => {
    expect(merge([{ seq: 0 }], [{ seq: 0 }, { seq: 1 }]).map((h) => h.seq)).toEqual([0, 1]);
  });
});
