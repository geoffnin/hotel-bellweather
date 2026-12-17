import { describe, expect, it } from "vitest";
import { clock, defaultRun, lineKind, mergeFeed, money, totals } from "./botsmodel";

const line = (seq: number) => ({ seq, at: seq * 1000, group: 1, bot: "Mara", line: `> look ${seq}` });

describe("bots model", () => {
  it("merges feed lines once each and keeps the newest", () => {
    const held = [line(1), line(2)];
    expect(mergeFeed(held, [line(2), line(3)]).map((l) => l.seq)).toEqual([1, 2, 3]);
    expect(mergeFeed(held, [line(3), line(4)], 3).map((l) => l.seq)).toEqual([2, 3, 4]);
  });
  it("formats money and time", () => {
    expect(money(0.0042)).toBe("$0.004");
    expect(money(2.5)).toBe("$2.50");
    expect(clock(83_400)).toBe("1:23");
  });
  it("sorts lines into kinds", () => {
    expect(lineKind("> look")).toBe("typed");
    expect(lineKind("> open door (refused: There's no door here.)")).toBe("refused");
    expect(lineKind("turn 3: find the key → look")).toBe("plan");
    expect(lineKind("turn 3: find the key → look [confusing: where am I?]")).toBe("note");
    expect(lineKind("interrupted (speech), dropped 2 command(s)")).toBe("interrupt");
    expect(lineKind("model error: HTTP 429")).toBe("error");
    expect(lineKind("stopped: run budget reached")).toBe("stopped");
  });
  it("totals bots and picks a run", () => {
    const b = { group: 1, name: "A", persona: "p", model: "m", turns: 2, commands: 3, refused: 0, interrupts: 0, notes: 1, cost: 0 };
    expect(totals([b, { ...b, stopped: "done" }])).toEqual({ turns: 4, commands: 6, notes: 2, playing: 1 });
    const run = (name: string, problem?: string) => ({ file: `runs/${name}.textproto`, name, groups: 1, budget: 1, speed: 1, personas: [], problem, ready: true });
    expect(defaultRun([run("big"), run("quick")])).toBe("runs/quick.textproto");
    expect(defaultRun([run("broken", "no"), run("big")])).toBe("runs/big.textproto");
  });
});
