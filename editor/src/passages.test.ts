import { describe, expect, it } from "vitest";
import type { EntityRow } from "./api";
import { readBeats } from "./beatsmodel";
import { passageOf } from "./passages";
import { sheetOf } from "./sheetmodel";

const row = (id: string, components: string[], entity: Record<string, unknown>): EntityRow => ({ id, template: "", components, entity: { id, ...entity } });

describe("passages", () => {
  const grille = row("grille", ["exit"], {
    name: { value: "grille" },
    exit: { from: "car", direction: "out", to: "dock", back: "in", traverse_if: [{ entity: "grille", state: "open" }], blocked: { value: "The grille is shut." } },
  });
  const secret = row("secret", ["exit"], { exit: { from: "hall", direction: "east", to: "den", requires: "door" } });
  const rooms = ["car", "dock", "hall", "den"].map((id) => row(id, ["room"], { name: { value: id[0].toUpperCase() + id.slice(1) } }));
  const all = [grille, secret, ...rooms];
  const rows = new Map(all.map((r) => [r.id, r]));
  const beats = readBeats(all).all;

  it("keeps hidden and locked apart", () => {
    const g = passageOf(grille)!;
    expect(g.hidden).toBeUndefined();
    expect(g.locked?.conditions).toHaveLength(1);
    expect(g.blocked).toBe("The grille is shut.");
    const s = passageOf(secret)!;
    expect(s.hidden?.flag).toBe("door");
    expect(s.locked).toBeUndefined();
    expect(s.oneWay).toBe(true);
    expect(s.intoDock).toBe(false);
    const dock = row("dock", ["dock"], {});
    expect(passageOf(grille, new Map([["dock", dock]]))!.intoDock).toBe(true);
  });

  it("tells a locked passage on the sheets of both its room and itself", () => {
    const car = sheetOf(rows.get("car")!, rows, beats).find((x) => x.title === "Ways out")!;
    expect(car.blocks[0].note?.map((r) => (typeof r === "string" ? r : r.text)).join("")).toBe("Out to Dock: locked until grille is open");
    expect(car.blocks[0].prose).toBe("The grille is shut.");
    const own = sheetOf(grille, rows, beats).find((x) => x.title === "The way")!;
    expect(own.blocks.map((b) => b.lead)).toEqual([undefined, "Locked", "When locked"]);
  });
});
