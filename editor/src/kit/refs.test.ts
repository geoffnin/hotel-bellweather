import { describe, expect, it } from "vitest";
import type { Entity } from "../api";
import { isRef, resolveRef, snake } from "./refs";

const room: Entity = {
  id: "foyer",
  components: [
    { type: "std.names.Names", value: { name: "the Foyer" } },
    { type: "std.description.Description", value: { text: "A clock." } },
  ],
};
const exit: Entity = {
  id: "foyer-west",
  components: [{ type: "std.exit.Exit", value: { to: "foyer" } }],
};
const machine: Entity = { id: "m", components: [{ type: "std.state.StateMachine", value: { current: "open" } }] };

describe("references", () => {
  it("are strings that start with $", () => {
    expect(isRef("$self.names.name")).toBe(true);
    expect(isRef("self")).toBe(false);
  });
  it("read the entity's own fields", () => {
    expect(resolveRef("$self.description.text", room, [room])).toBe("A clock.");
  });
  it("follow fields that hold entity ids", () => {
    expect(resolveRef("$self.exit.to.names.name", exit, [room, exit])).toBe("the Foyer");
  });
  it("name components in snake case", () => {
    expect(snake("StateMachine")).toBe("state_machine");
    expect(resolveRef("$self.state_machine.current", machine, [machine])).toBe("open");
  });
  it("lead nowhere when a step is missing", () => {
    expect(resolveRef("$self.room.entry", room, [room])).toBeUndefined();
    expect(resolveRef("$other.names.name", room, [room])).toBeUndefined();
  });
});
