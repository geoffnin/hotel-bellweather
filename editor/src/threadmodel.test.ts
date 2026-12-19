import { describe, expect, it } from "vitest";
import type { Link } from "./api";
import { causes, phrase, routes, trace } from "./threadmodel";
import type { Wire } from "./logicmodel";

const link = (from: string, verb: string, to: string, flow: Link["flow"], kind: Link["kind"] = "ref", back = `${verb} back`, via?: string): Link => ({ from, to, kind, verb, back, flow, via });

const links: Link[] = [
  link("bell", "sets", "flag:door", "on", "fact", "set by"),
  link("bell", "reveals", "east", "on", "effect", "revealed by", "flag:door"),
  link("east", "needs", "flag:door", "in", "fact", "needed by"),
  link("east", "leads into", "kits-room", "on", "ref", "ways in"),
  link("beat-door", "is observed by", "flag:door", "in", "ref", "marks"),
  link("bell", "is in", "foyer", undefined),
];

describe("causes", () => {
  const all = causes(links, []);
  it("reads every link the way cause runs, and drops placement", () => {
    expect(all.map((c) => `${c.from} ${c.verb} ${c.to}`)).toEqual([
      "bell reveals east",
      "bell sets flag:door",
      "flag:door is needed by east",
      "east leads into kits-room",
      "flag:door marks beat-door",
    ]);
  });
  it("turns headings into phrases", () => {
    expect(phrase("set by")).toBe("is set by");
    expect(phrase("ways in")).toBe("is reached through");
    expect(phrase("needs")).toBe("needs");
    expect(phrase("is observed by")).toBe("is observed by");
  });
  it("lets each button a query finds send for it", () => {
    const wires: Wire[] = [
      { kind: "member", from: "b-button", to: "car#buttons", event: "", args: [], where: "", maybe: false },
      { kind: "member", from: "g-button", to: "car#buttons", event: "", args: [], where: "", maybe: false },
      { kind: "send", from: "car#buttons", to: "car", event: "pressed", args: [], where: "", maybe: false },
    ];
    expect(causes([], wires).map((c) => `${c.from} ${c.verb} ${c.to}`)).toEqual(["b-button sends pressed to car", "g-button sends pressed to car"]);
  });
});

describe("trace", () => {
  const all = causes(links, []);
  it("follows what the bell affects, each object once by its shortest route", () => {
    const down = trace(all, "bell", true, 3);
    expect(down[0]).toMatchObject({ ref: "bell", depth: 0 });
    expect(down.slice(1).map((s) => `${s.depth} ${s.ref} <- ${s.parent}`)).toEqual([
      "1 east <- bell",
      "2 kits-room <- east",
      "1 flag:door <- bell",
      "2 beat-door <- flag:door",
    ]);
    expect(routes(down).map((r) => r.map((s) => s.ref).join(" > "))).toEqual(["east > kits-room", "flag:door > beat-door"]);
  });
  it("follows what a beat depends on", () => {
    const up = trace(all, "beat-door", false, 3);
    expect(up.slice(1).map((s) => `${s.ref} ${s.cause!.back}`)).toEqual(["flag:door is observed by", "bell is set by"]);
  });
  it("stops at the depth asked for", () => {
    expect(trace(all, "bell", true, 1).map((s) => s.ref)).toEqual(["bell", "east", "flag:door"]);
  });
  it("cuts a wide fan and says how many are left out", () => {
    const fan = Array.from({ length: 9 }, (_, i) => ({ from: "hub", to: `t${i}`, verb: "sets", back: "is set by" }));
    const t = trace(fan, "hub", true, 2, 6);
    expect(t).toHaveLength(6);
    expect(t[0].more).toBe(4);
    expect(trace(fan, "hub", true, 2, 6, new Set(["hub"]))).toHaveLength(10);
  });
});
