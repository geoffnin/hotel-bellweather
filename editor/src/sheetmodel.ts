// An entity read the way a player meets it: its text, the conditions on
// that text in story time, its ways out, what is in it and what it does.
// The Inspector shows this above the components, which it folds away.
// Pure helpers, unit tested.
import type { EntityRow } from "./api";
import { beatOfFact, type Beat } from "./beatsmodel";
import { get, label } from "./model";
import { passageOf, type Gate } from "./passages";

/** A run of text: plain words and links to other entities. */
export type Run = string | { id: string; text: string };

export interface Block {
  /** A short lead before the text: "After beat 2", "Use". */
  lead?: string;
  /** Prose the player reads, set in the serif face. */
  prose?: string;
  /** Plain notes about it, linkable. */
  note?: Run[];
  /** Beside the prose, said quieter: "only when …". */
  aside?: string;
}

export interface Section {
  title: string;
  /** The component that holds what it says, to edit it. */
  edit?: string;
  blocks: Block[];
}

type Rows = Map<string, EntityRow>;

const str = (v: unknown) => (typeof v === "string" ? v : "");
const text = (v: unknown) => str(get(v, "value")).trim();
const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
const link = (id: string, rows: Rows): Run => (rows.has(id) ? { id, text: label(rows.get(id), rows) } : id);

/** A beat in a sentence: "beat 2" or a side beat's title. */
function beatWord(b: Beat): string {
  return b.number ? `beat ${b.number}` : b.title.toLowerCase();
}

/** A flag in story time: "after beat 2", or "once door-open is set". */
export function flagLead(flag: string, not: boolean, beats: Map<string, Beat>): string {
  const b = beatOfFact("flag:" + flag, beats);
  if (b) return `${not ? "Before" : "After"} ${beatWord(b)}`;
  return not ? `Until ${flag} is set` : `Once ${flag} is set`;
}

/** A list of conditions in words, each state in story time where a beat
 *  is reached by it. */
export function conditionsText(cs: unknown[], rows: Rows, beats: Map<string, Beat>, owner = ""): string {
  return cs
    .map((c) => {
      // A condition with no entity is about the entity it sits on.
      const entity = str(get(c, "entity")) || owner;
      const state = str(get(c, "state"));
      const unset = get(c, "unset") === true;
      const inside = str(get(c, "in"));
      const running = str(get(c, "running"));
      const name = label(rows.get(entity), rows) || entity;
      if (running) return `${label(rows.get(running), rows) || running} is ${unset ? "not " : ""}running`;
      if (inside) return `${name} is ${unset ? "not " : ""}in ${label(rows.get(inside), rows) || inside}`;
      if (state) {
        const fact = `state:${entity}.${state}`;
        const b = beatOfFact(fact, beats);
        // Only a beat reached by this state alone stands for it; one that
        // needs anything else too (other states, unset states, places) is
        // only a hint.
        if (b && !b.reached.flag && b.reached.conditions.length === 1) return `${unset ? "before" : "after"} ${beatWord(b)}`;
        return `${name} is ${unset ? "not " : ""}${state}${b ? ` (part of ${beatWord(b)})` : ""}`;
      }
      const v = str(get(c, "value"));
      if (v) return `${v} ${unset ? "is not" : "is"} ${str(get(c, "equals"))}`;
      return "";
    })
    .filter(Boolean)
    .join(" and ");
}

/** A passage's gate in words, to follow "until": "beat 2", "the grille
 * is open". */
export function gateText(g: Gate | undefined, rows: Rows, beats: Map<string, Beat>, owner = ""): string {
  if (!g) return "";
  const b = g.flag ? beatOfFact("flag:" + g.flag, beats) : undefined;
  const flag = g.flag && (b ? beatWord(b) : `${g.flag} is set`);
  const cs = conditionsText(g.conditions, rows, beats, owner).replace(/(^| and )after /g, "$1");
  return [flag, cs].filter(Boolean).join(" and ");
}

const verbs: Record<string, string> = { VERB_OPEN: "Open", VERB_USE: "Use" };

/** Every way out of a room, as "North to Hallway" with what hides it and
 * what keeps it shut. */
function exitsOf(id: string, rows: Rows, beats: Map<string, Beat>): Block[] {
  const out: Block[] = [];
  for (const r of rows.values()) {
    const p = passageOf(r, rows);
    if (!p) continue;
    let dir = "";
    let there = "";
    if (p.from === id) [dir, there] = [p.direction, p.to];
    else if (p.to === id && p.back) [dir, there] = [p.back, p.from];
    else continue;
    const note: Run[] = [dir ? dir[0].toUpperCase() + dir.slice(1) + " to " : "To ", link(there, rows)];
    const gates = [p.hidden && `hidden until ${gateText(p.hidden, rows, beats, r.id)}`, p.locked && `locked until ${gateText(p.locked, rows, beats, r.id)}`, p.intoDock && "locked while nothing is docked there"].filter(Boolean);
    if (gates.length) note.push(`: ${gates.join("; ")}`);
    out.push({ note, prose: p.blocked || undefined, lead: undefined, aside: p.blocked ? "when locked" : undefined });
  }
  return out;
}

/** The sheet for an entity: empty when it has nothing a player reads. */
export function sheetOf(row: EntityRow, rows: Rows, beats: Map<string, Beat>): Section[] {
  const e = row.entity;
  const has = (c: string) => row.components.includes(c);
  const out: Section[] = [];

  // What they read.
  if (has("description")) {
    const d = get(e, "description");
    const blocks: Block[] = [];
    if (text(get(d, "text"))) blocks.push({ prose: text(get(d, "text")) });
    for (const a of list(get(d, "additions"))) {
      const when = str(get(a, "when"));
      const cs = conditionsText(list(get(a, "conditions")), rows, beats, row.id);
      const lead = [when && flagLead(when, false, beats), cs && (when ? cs : cs[0].toUpperCase() + cs.slice(1))].filter(Boolean).join(", ");
      if (text(get(a, "text"))) blocks.push({ lead: lead || "Also", prose: text(get(a, "text")) });
    }
    if (text(get(d, "summary"))) blocks.push({ lead: "On a return visit", prose: text(get(d, "summary")) });
    for (const x of list(get(d, "details"))) {
      const names = list(get(x, "names")).map(str).filter(Boolean);
      if (text(get(x, "text"))) blocks.push({ lead: `Looking at ${names.join(" or ") || "it"}`, prose: text(get(x, "text")) });
    }
    if (blocks.length) out.push({ title: "What players read", edit: "description", blocks });
  }

  // A room's ways out and what is in it.
  if (has("room") || has("dock")) {
    const exits = exitsOf(row.id, rows, beats);
    if (exits.length) out.push({ title: "Ways out", blocks: exits });
    const inside = [...rows.values()].filter((r) => get(r.entity, "location", "in") === row.id && !r.components.includes("room"));
    const people = inside.filter((r) => r.components.includes("speech"));
    const things = inside.filter((r) => !r.components.includes("speech"));
    const blocks: Block[] = [];
    if (people.length) blocks.push({ lead: "People", note: join(people.map((r) => link(r.id, rows))) });
    if (things.length) blocks.push({ lead: "Things", note: join(things.map((r) => link(r.id, rows))) });
    if (blocks.length) out.push({ title: "Here", blocks });
  }

  // An exit on its own.
  if (has("exit")) {
    const ex = get(e, "exit");
    const note: Run[] = ["From ", link(str(get(ex, "from")), rows), `, ${str(get(ex, "direction")) || "through"} to `, link(str(get(ex, "to")), rows)];
    if (str(get(ex, "back"))) note.push(`, and back ${str(get(ex, "back"))}`);
    const blocks: Block[] = [{ note }];
    const p = passageOf(row, rows)!;
    if (p.hidden) blocks.push({ lead: "Hidden", note: [`until ${gateText(p.hidden, rows, beats, row.id)}`] });
    if (p.locked) blocks.push({ lead: "Locked", note: [`until ${gateText(p.locked, rows, beats, row.id)}: players see it but can't go through`] });
    if (p.intoDock) blocks.push({ lead: "Dock", note: ["leads to whatever room is docked there, and is locked while none is"] });
    if (p.blocked) blocks.push({ lead: "When locked", prose: p.blocked });
    out.push({ title: "The way", edit: "exit", blocks });
  }

  // Where a thing or person is, and how it behaves when handled.
  if (!has("room") && !has("exit") && !has("zone") && !has("world") && !has("floor") && !has("beat") && !has("dock") && (has("location") || has("portable") || has("scenery") || has("speech") || has("usable"))) {
    const at = str(get(e, "location", "in"));
    const blocks: Block[] = [{ lead: "Where", note: at ? [link(at, rows)] : ["Offstage: not in the world until something moves it in"] }];
    const traits = [has("portable") && "can be picked up and carried", has("scenery") && "part of the room: not listed, but it can be looked at", has("button") && `pressing it sends “${str(get(e, "button", "value"))}”`].filter(Boolean) as string[];
    if (traits.length) blocks.push({ lead: "It", note: [traits.join("; ")] });
    if (has("speech")) {
      const file = str(get(e, "speech", "dialogue"));
      blocks.push({ lead: "Talks", note: [file ? `with the lines in ${file}` : "but has no dialogue file yet"] });
    }
    out.push({ title: has("speech") ? "The person" : "The thing", edit: has("speech") ? "speech" : has("location") ? "location" : undefined, blocks });
  }

  if (has("usable")) {
    const blocks: Block[] = [];
    for (const a of list(get(e, "usable", "actions"))) {
      const verb = verbs[str(get(a, "verb"))] ?? (str(get(a, "command")) || "Use");
      const gates = [
        str(get(a, "requires_item")) && `with ${label(rows.get(str(get(a, "requires_item"))), rows) || str(get(a, "requires_item"))}`,
        conditionsText(list(get(a, "conditions")), rows, beats, row.id) && `only ${conditionsText(list(get(a, "conditions")), rows, beats, row.id)}`,
      ].filter(Boolean);
      const flag = str(get(a, "flag"));
      const b = flag ? beatOfFact("flag:" + flag, beats) : undefined;
      const reaches = b ? `reaches ${beatWord(b)}` : flag ? `sets ${flag}` : "";
      blocks.push({ lead: [verb, ...gates].join(" "), prose: text(get(a, "result")) || "(no text yet)", aside: [reaches, text(get(a, "observation")) && "others see it"].filter(Boolean).join(" · ") || undefined });
      if (text(get(a, "repeat"))) blocks.push({ lead: `${verb} again`, prose: text(get(a, "repeat")) });
      if (text(get(a, "blocked"))) blocks.push({ lead: `${verb}, when it can't`, prose: text(get(a, "blocked")) });
    }
    if (blocks.length) out.push({ title: "When they use it", edit: "usable", blocks });
  }
  if (has("behaviour")) {
    const sum = text(get(e, "behaviour", "summary"));
    out.push({ title: "What it does", edit: "behaviour", blocks: [sum ? { prose: sum } : { note: ["It has a behaviour with no summary yet. The Logic workspace spells out its steps."] }] });
  }
  return out;
}

/** a, b and c, as runs. */
function join(runs: Run[]): Run[] {
  const out: Run[] = [];
  runs.forEach((r, i) => {
    if (i) out.push(i === runs.length - 1 ? " and " : ", ");
    out.push(r);
  });
  return out;
}
