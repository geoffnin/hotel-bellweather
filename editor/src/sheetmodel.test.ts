import { describe, expect, it } from "vitest";
import type { EntityRow } from "./api";
import { readBeats } from "./beatsmodel";
import { conditionsText, flagLead, sheetOf } from "./sheetmodel";

const row = (id: string, components: string[], entity: Record<string, unknown>): EntityRow => ({ id, template: "", components, entity: { id, ...entity } });
const entities: EntityRow[] = [
  row("hall", ["room", "description"], { name: { value: "Hall" }, description: { text: { value: "A long hall." }, additions: [{ when: "door", text: { value: "A door has appeared." } }], details: [{ names: ["rug"], text: { value: "Worn." } }] } }),
  row("den", ["room"], { name: { value: "Den" } }),
  row("hall-den", ["exit"], { exit: { from: "hall", direction: "east", to: "den", back: "west", requires: "door" } }),
  row("bell", ["location", "portable", "usable"], { name: { value: "bell" }, location: { in: "hall" }, usable: { actions: [{ verb: "VERB_USE", result: { value: "Ding." }, flag: "door" }] } }),
  row("clerk", ["location", "speech"], { name: { value: "clerk" }, location: { in: "hall" }, speech: { dialogue: "dialogue/clerk.textproto" } }),
  row("door-beat", ["beat"], { name: { value: "The door" }, beat: { order: 1, reached: { flag: "door" } } }),
];
const rows = new Map(entities.map((r) => [r.id, r]));
const beats = readBeats(entities).all;
const words = (s: ReturnType<typeof sheetOf>) => s.map((x) => [x.title, x.blocks.map((b) => [b.lead ?? "", (b.note ?? []).map((r) => (typeof r === "string" ? r : r.text)).join(""), b.prose ?? ""].join("|"))]);

describe("prose sheets", () => {
  it("reads a room as players meet it, in story time", () => {
    expect(words(sheetOf(rows.get("hall")!, rows, beats))).toEqual([
      ["What players read", ["||A long hall.", "After beat 1||A door has appeared.", "Looking at rug||Worn."]],
      ["Ways out", ["|East to Den: hidden until beat 1|"]],
      ["Here", ["People|clerk|", "Things|bell|"]],
    ]);
    // The other end of a two-way exit leads back.
    expect(words(sheetOf(rows.get("den")!, rows, beats))).toEqual([["Ways out", ["|West to Hall: hidden until beat 1|"]]]);
  });

  it("reads a thing and a person", () => {
    const bell = sheetOf(rows.get("bell")!, rows, beats);
    expect(words(bell)).toEqual([
      ["The thing", ["Where|Hall|", "It|can be picked up and carried|"]],
      ["When they use it", ["Use||Ding."]],
    ]);
    expect(bell[1].blocks[0].aside).toBe("reaches beat 1");
    expect(words(sheetOf(rows.get("clerk")!, rows, beats))).toEqual([["The person", ["Where|Hall|", "Talks|with the lines in dialogue/clerk.textproto|"]]]);
  });

  it("has nothing to read for a beat", () => {
    expect(sheetOf(rows.get("door-beat")!, rows, beats)).toEqual([]);
  });

  it("says flags and conditions in story time", () => {
    expect(flagLead("door", true, beats)).toBe("Before beat 1");
    expect(flagLead("other", false, beats)).toBe("Once other is set");
    expect(conditionsText([{ entity: "bell", in: "den", unset: true }, { entity: "den", state: "lit" }], rows, beats)).toBe("bell is not in Den and Den is lit");
    // No entity: the one it sits on.
    expect(conditionsText([{ state: "rung" }], rows, beats, "bell")).toBe("bell is rung");
    // A beat reached by several states is only a hint beside one of them.
    const two = readBeats([...entities, row("lit", ["beat"], { name: { value: "Lit" }, beat: { order: 2, reached: { conditions: [{ entity: "den", state: "lit" }, { entity: "hall", state: "lit" }] } } })]).all;
    expect(conditionsText([{ entity: "den", state: "lit" }], rows, two)).toBe("Den is lit (part of beat 2)");
    // So is one that also needs a state unset.
    const mixed = readBeats([...entities, row("lit", ["beat"], { name: { value: "Lit" }, beat: { order: 2, reached: { conditions: [{ entity: "den", state: "lit" }, { entity: "hall", state: "lit", unset: true }] } } })]).all;
    expect(conditionsText([{ entity: "den", state: "lit" }], rows, mixed)).toBe("Den is lit (part of beat 2)");
  });
});
