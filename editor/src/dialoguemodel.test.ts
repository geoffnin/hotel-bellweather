import { describe, expect, it } from "vitest";
import { hintedBy, questions, spans, stem } from "./dialoguemodel";

const t = (value: string) => ({ value });

const clerk = {
  greeting: t("Evening. Looking for the brass key?"),
  fallback: t("Ask me about the key, or the hotel."),
  questions: [
    { id: "key", phrasings: [t("where is the [brass] key"), t("(have|got) a key")], reply: t("The key is in the vault. Ring the bell first.") },
    { id: "bell", phrasings: [t("what does the bell do")], reply: t("It calls me to the desk."), label: t("the bell") },
    { id: "lounge", phrasings: [t("where is the lounge")], reply: t("Through the arch.") },
  ],
};

describe("dialogue keywords", () => {
  it("reads pattern words and drops common ones", () => {
    const qs = questions(clerk);
    expect(qs[0].keywords).toEqual(["brass", "key"]);
    expect(qs[1].keywords).toEqual(["bell"]);
    expect(qs[1].label).toBe("the bell");
    expect(qs[2].label).toBe("lounge");
  });

  it("stems plurals", () => {
    expect(stem("Keys")).toBe("key");
    expect(stem("glass")).toBe("glass");
    expect(stem("clerk's")).toBe("clerk");
  });

  it("marks words that hint at other questions", () => {
    const s = spans("The key is in the vault. Ring the bell first.", questions(clerk), "key");
    expect(s.filter((x) => x.hints).map((x) => [x.text, x.hints])).toEqual([["bell", ["bell"]]]);
    expect(s.map((x) => x.text).join("")).toBe("The key is in the vault. Ring the bell first.");
  });

  it("lists what hints at each question", () => {
    const h = hintedBy(clerk);
    expect(h.get("key")).toEqual(["greeting", "fallback"]);
    expect(h.get("bell")).toEqual(["key"]);
    expect(h.get("lounge")).toEqual([]);
  });
});
