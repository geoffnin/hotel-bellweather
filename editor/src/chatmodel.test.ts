import { describe, expect, it } from "vitest";
import { compose, dialogueFlags, dialogueTopics, gap, toggle } from "./chatmodel";

describe("compose", () => {
  it("writes the command a player would type", () => {
    expect(compose("talk", "clerk", "ignored")).toBe("talk clerk");
    expect(compose("ask", "clerk", " about the key ")).toBe("ask clerk about the key");
    expect(compose("charm", "clerk", "")).toBe("charm clerk");
    expect(compose("show", "clerk", "key")).toBe("show key to clerk");
    expect(compose("show", "clerk", "")).toBe("");
    expect(compose("command", "clerk", "look")).toBe("look");
  });
});

describe("dialogue flags and topics", () => {
  const d = {
    lines: [
      { topic: "key", text: { value: "Ask about the {lounge}." }, when: { flags: ["a"], not_flags: ["b"] }, sets: "c" },
      { on: "LINE_ON_GREETING", text: { value: "Hello." }, again: { value: "The {manager}." }, overheard: { value: "A word about the {bell} to {asker}." } },
    ],
    questions: [{ id: "q", reply: { value: "x" }, sets: "d", cases: [{ when_flag: "e" }] }],
  };
  it("finds every flag tested or set", () => expect(dialogueFlags(d)).toEqual(["a", "b", "c", "d", "e"]));
  it("finds topics answered and mentioned", () => expect(dialogueTopics(d)).toEqual(["bell", "key", "lounge", "manager"]));
  it("toggles sorted", () => expect(toggle(["b"], "a", true)).toEqual(["a", "b"]));
});

describe("gap", () => {
  const said = (data: Record<string, unknown>) => [{ stream: "command", kind: "dialogue", text: "x", data }];
  it("is a topic-line reply with no topic", () => {
    expect(gap({ typed: "ask clerk for a room", said: said({ line: 3 }) })).toBe(true);
    expect(gap({ typed: "ask clerk about the key", said: said({ line: 3, topic: "key" }) })).toBe(false);
    expect(gap({ typed: "talk clerk", said: said({ line: 0 }) })).toBe(false);
  });
});
