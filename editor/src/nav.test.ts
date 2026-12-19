import { describe, expect, it } from "vitest";
import { back, emptyNav, forward, here, type Place } from "./nav";

const at = (ws: string, ...sel: string[]): Place => ({ ws, sel, focus: "", talk: "" });

describe("Back and Forward", () => {
  it("walks back and forward through the places visited", () => {
    let n = here(emptyNav, at("Data", "bell"), 1000);
    n = here(n, at("Data", "hallway-east"), 2000);
    n = here(n, at("Map", "hallway-east"), 3000);
    let r = back(n);
    expect(r.to).toEqual(at("Data", "hallway-east"));
    r = back(r.nav);
    expect(r.to).toEqual(at("Data", "bell"));
    expect(back(r.nav).to).toBeUndefined();
    r = forward(r.nav);
    expect(r.to).toEqual(at("Data", "hallway-east"));
  });

  it("forgets Forward once the author goes somewhere new", () => {
    let n = here(emptyNav, at("Data", "a"), 1000);
    n = here(n, at("Data", "b"), 2000);
    n = back(n).nav;
    n = here(n, at("Data", "a"), 2100); // arriving where Back went is no new place
    expect(n.fwd).toHaveLength(1);
    n = here(n, at("Map", "c"), 3000);
    expect(n.fwd).toHaveLength(0);
    expect(back(n).to).toEqual(at("Data", "a"));
  });

  it("counts quick steps in one workspace as one place", () => {
    let n = here(emptyNav, at("Data", "a"), 1000);
    n = here(n, at("Data", "b"), 5000);
    n = here(n, at("Data", "c"), 5100);
    n = here(n, at("Data", "d"), 5200);
    expect(back(n).to).toEqual(at("Data", "a"));
  });
});
