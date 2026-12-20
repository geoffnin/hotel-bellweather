// Edits the flow graph makes to a behaviour's data: add a unit after a
// control output, remove a unit, and type or wire an input. Each returns
// a changed copy of the entity; the editor sends it like any other edit,
// and the loader's check says if the behaviour still holds together.
import type { Entity, Json } from "./api";
import type { EditAs, Insert, Path } from "./flowmodel";
import { setIn } from "./model";

function at(o: unknown, path: Path): unknown {
  let v = o;
  for (const k of path) v = v && typeof v === "object" ? (v as Json)[k as string] : undefined;
  return v;
}

/** Puts a new step where an insert point says. */
export function insertStep(e: Entity, ins: Insert, step: Json): Entity {
  if ("list" in ins) {
    const list = [...((at(e, ins.list) as Json[] | undefined) ?? [])];
    list.splice(ins.index, 0, step);
    return setIn(e, ins.list, list);
  }
  const old = at(e, ins.slot) as Json | undefined;
  if (!old || (typeof old === "object" && Object.keys(old).length === 0)) return setIn(e, ins.slot, step);
  const steps = ins.where === "before" ? [step, old] : [old, step];
  return setIn(e, ins.slot, { sequence: { steps } });
}

// Slots a step tree can't do without: removing their step leaves an
// empty sequence. Other slots (otherwise, done, refused) just go.
const required = new Set(["run", "then", "each"]);

/** Removes the step at path, with everything inside it. */
export function removeStep(e: Entity, path: Path): Entity {
  const last = path[path.length - 1];
  if (typeof last === "number") {
    const list = [...((at(e, path.slice(0, -1)) as Json[] | undefined) ?? [])];
    list.splice(last, 1);
    return setIn(e, path.slice(0, -1), list);
  }
  return setIn(e, path, required.has(String(last)) ? { sequence: {} } : undefined);
}

/** A typed value as a target: `self`, `$arg` or an entity id. */
export function asTarget(value: string): Json | undefined {
  const v = value.trim();
  if (!v) return undefined;
  if (v === "self") return { self: true };
  if (v.startsWith("$")) return { arg: v.slice(1) };
  return { entity: v };
}

/** Sets an input to a typed value or a `$name` wire. */
export function setInput(e: Entity, path: Path, as: EditAs, value: string): Entity {
  switch (as) {
    case "target": {
      // A query target is kept until something else is typed over it.
      if (value.startsWith("query ")) return e;
      return setIn(e, path, asTarget(value));
    }
    case "seconds": {
      const n = Number(value);
      if (value.startsWith("$")) {
        // A wired wait reads milliseconds from a value instead.
        const step = path.slice(0, -1);
        return setIn(setIn(e, [...step, "wait_ms"], undefined), [...step, "wait"], value);
      }
      return Number.isFinite(n) ? setIn(e, path, Math.round(n * 1000)) : e;
    }
    default:
      return setIn(e, path, value === "" ? undefined : value);
  }
}

/** A unit the finder offers: its name, what it does, and the step it adds. */
export interface Template {
  name: string;
  group: "Action" | "Ask" | "Value" | "Flow";
  hint: string;
  step: (names: { activities: string[]; fresh: (base: string) => string }) => Json;
}

export const templates: Template[] = [
  { name: "Tell", group: "Action", hint: "Text for a player, or for everyone in a thing's room", step: () => ({ tell: { text: { value: "Something happens." }, to: { self: true } } }) },
  { name: "Say", group: "Action", hint: "Text for the room this entity is in", step: () => ({ say: { text: { value: "Something happens." } } }) },
  { name: "Send", group: "Action", hint: "Send an event; nobody answers", step: () => ({ send: { to: {}, event: "event" } }) },
  { name: "Move", group: "Action", hint: "Move this entity into a place or dock", step: () => ({ move: { to: "" } }) },
  { name: "Leave", group: "Action", hint: "Take this entity offstage", step: () => ({ move: { offstage: true } }) },
  { name: "Wait", group: "Action", hint: "Pause this branch", step: () => ({ wait_ms: 1000 }) },
  { name: "Set", group: "Action", hint: "Turn on a state of this entity", step: () => ({ set: "state" }) },
  { name: "Clear", group: "Action", hint: "Turn off a state of this entity", step: () => ({ clear: "state" }) },
  { name: "Ask", group: "Ask", hint: "Send an event and wait: done, or refused", step: () => ({ ask: { to: {}, event: "event" } }) },
  { name: "Done", group: "Ask", hint: "Answer the ask that started this run: done", step: () => ({ done: true }) },
  { name: "Refuse", group: "Ask", hint: "Answer the ask that started this run: refused, and stop", step: () => ({ refuse: "Not now." }) },
  { name: "Where is", group: "Value", hint: "The place an entity is in", step: ({ fresh }) => ({ let: { as: fresh("place"), where: { self: true } } }) },
  { name: "Level of", group: "Value", hint: "The order of the floor an entity is on", step: ({ fresh }) => ({ let: { as: fresh("level"), level: "" } }) },
  { name: "Difference", group: "Value", hint: "How far apart two numbers are", step: ({ fresh }) => ({ let: { as: fresh("difference"), difference: { a: "0", b: "0" } } }) },
  { name: "Multiply", group: "Value", hint: "Two numbers multiplied", step: ({ fresh }) => ({ let: { as: fresh("product"), product: { a: "1", b: "1" } } }) },
  { name: "Compare", group: "Flow", hint: "Run steps when two values are the same, such as $from and $value", step: () => ({ when: { conditions: [{ value: "a", equals: "b" }], then: { sequence: {} } } }) },
  { name: "If", group: "Flow", hint: "Run steps when conditions hold (edit conditions in the Inspector)", step: () => ({ when: { then: { sequence: {} } } }) },
  { name: "For each", group: "Flow", hint: "Run steps for every entity a target finds", step: ({ fresh }) => ({ for_each: { as: fresh("item"), each: { sequence: {} } } }) },
  { name: "Parallel", group: "Flow", hint: "Run branches side by side", step: () => ({ parallel: {} }) },
  { name: "Do", group: "Flow", hint: "Run one of this behaviour's activities", step: ({ activities }) => ({ call: { activity: activities[0] ?? "" } }) },
];

/** Names already used for values in a behaviour, so a new one is fresh. */
export function freshName(wf: unknown): (base: string) => string {
  const used = new Set<string>();
  const walk = (v: unknown) => {
    if (!v || typeof v !== "object") return;
    if (Array.isArray(v)) return v.forEach(walk);
    const o = v as Json;
    if (typeof o.as === "string") used.add(o.as);
    Object.values(o).forEach(walk);
  };
  walk(wf);
  return (base) => {
    let name = base;
    for (let i = 2; used.has(name); i++) name = `${base}${i}`;
    used.add(name);
    return name;
  };
}
