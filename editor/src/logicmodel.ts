// Pure helpers for the Logic workspace: who sends which events to whom, and
// each behaviour written out as plain steps. Nothing here runs a behaviour;
// it reads the world data the way the engine would.
import type { EntityRow, Json, Schema, State } from "./api";
import { get, label } from "./model";

/** The engine, as the sender of events such as `docked`. */
export const ENGINE = "@engine";

/** Events the engine raises at a room's behaviour, with their arguments. */
export const engineEvents: Record<string, string[]> = { docked: ["dock"], undocked: ["dock"] };

export type WireKind = "send" | "engine" | "move" | "say" | "member";

/** The graph node for a query a handler listens through, such as all the
 * car's buttons: `owner#query`. */
export const queryNode = (owner: string, query: string) => `${owner}#${query}`;

/** One arrow of the wiring graph. */
export interface Wire {
  kind: WireKind;
  from: string;
  to: string;
  /** The event sent, or for move and say a short word. */
  event: string;
  /** Arguments as written, such as `dock = shaft-b`. */
  args: string[];
  /** Where it is written: `usable` for an action, else the handler's or
   * activity's name. */
  where: string;
  /** The target could be one of several entities (an argument or a query
   * with unknown values), not this one for sure. */
  maybe: boolean;
}

type Step = Json;

const args = (list: unknown) => ((list as Json[] | undefined) ?? []).map((a) => `${a.name ?? ""} = ${a.value ?? ""}`);

/** Every step in a step tree, depth first. */
export function steps(step: Step | undefined, out: Step[] = []): Step[] {
  if (!step) return out;
  out.push(step);
  for (const k of ["sequence", "parallel"]) for (const s of (get(step, k, "steps") as Step[] | undefined) ?? []) steps(s, out);
  steps(get(step, "for_each", "each") as Step | undefined, out);
  steps(get(step, "when", "then") as Step | undefined, out);
  steps(get(step, "when", "otherwise") as Step | undefined, out);
  steps(get(step, "ask", "done") as Step | undefined, out);
  steps(get(step, "ask", "refused") as Step | undefined, out);
  return out;
}

/** The values an event argument can take on arrival at an entity: values
 * sent for it anywhere (following `$x` back through the sender), the
 * docks for engine events, and the buttons a pressed handler hears. */
export function argValues(state: State, to: string, name: string, seen: Set<string> = new Set()): string[] {
  const key = `${to}\u0000${name}`;
  if (seen.has(key)) return [];
  seen.add(key);
  const out = new Set<string>();
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  // Whether a send reaches `to`: straight, or through a query or an
  // argument that can find it. Each check gets its own copy of seen, so
  // working out a target doesn't use up what the caller still has to
  // follow, while a loop back to here still stops.
  const reaches = (s: RawSend): boolean => {
    const owner = rows.get(s.owner);
    const seen2 = new Set(seen);
    if (s.to.kind === "entity") return s.to.id === to;
    if (!owner) return false;
    if (s.to.kind === "arg") return valuesFor(state, owner, s.to.id, "$" + s.to.id, seen2).includes(to);
    if (s.to.kind === "query") {
      const given: Record<string, string[]> = {};
      for (const a of s.to.args ?? []) given[String(a.name ?? "")] = valuesFor(state, owner, String(a.name ?? ""), String(a.value ?? ""), seen2);
      return runQuery(state, owner, s.to.id, given).includes(to);
    }
    return false;
  };
  for (const s of sends(state)) {
    if (!reaches(s)) continue;
    for (const a of (s.args as Json[] | undefined) ?? []) {
      const v = String(a.value ?? "");
      if (a.name !== name || !v) continue;
      if (!v.startsWith("$")) out.add(v);
      else for (const x of valuesFor(state, rows.get(s.owner)!, name, v, seen)) out.add(x);
    }
  }
  const row = rows.get(to);
  if (row && get(row.entity, "behaviour")) {
    for (const [event, names] of Object.entries(engineEvents)) {
      if (!names.includes(name) || !handlers(row).some((h) => h.event === event)) continue;
      for (const d of state.entities) if (d.components.includes("dock")) out.add(d.id);
    }
    if (name === "button" || name === "value") {
      for (const h of handlers(row)) {
        if (h.event !== "pressed") continue;
        for (const id of sources(state, row, h)) {
          if (name === "button") out.add(id);
          else {
            const v = get(rows.get(id)?.entity ?? {}, "button", "value");
            if (typeof v === "string" && v) out.add(v);
          }
        }
      }
    }
  }
  return [...out].sort();
}

interface RawSend {
  owner: string;
  where: string;
  to: { kind: "self" | "entity" | "arg" | "query" | "none"; id: string; args?: Json[] };
  event: string;
  args: unknown;
}

function target(t: Json | undefined, owner: string): RawSend["to"] {
  if (!t) return { kind: "none", id: "" };
  if (t.self) return { kind: "entity", id: owner };
  if (typeof t.entity === "string" && t.entity) return { kind: "entity", id: t.entity };
  if (typeof t.arg === "string" && t.arg) return { kind: "arg", id: t.arg };
  const q = t.query as Json | undefined;
  if (q) return { kind: "query", id: String(q.query ?? ""), args: (q.args as Json[]) ?? [] };
  return { kind: "none", id: "" };
}

export interface Handler {
  event: string;
  conditions: Json[];
  run?: Step;
  /** What the handler listens to, for events such as a button's pressed. */
  from?: Json;
}

export const handlers = (row: EntityRow): Handler[] =>
  ((get(row.entity, "behaviour", "handlers") as Json[] | undefined) ?? []).map((h) => ({ event: String(h.event ?? ""), conditions: (h.conditions as Json[]) ?? [], run: h.run as Step | undefined, from: h.from as Json | undefined }));

/** The entities a handler listens to: its from's entity, or what its query
 * finds in the world file. */
export function sources(state: State, owner: EntityRow, h: Handler): string[] {
  if (!h.from) return [];
  if (typeof h.from.entity === "string" && h.from.entity) return [h.from.entity];
  const q = h.from.query as Json | undefined;
  return q ? runQuery(state, owner, String(q.query ?? "")) : [];
}

const activities = (row: EntityRow) => (get(row.entity, "behaviour", "activities") as Json[] | undefined) ?? [];
const queriesOf = (row: EntityRow) => (get(row.entity, "behaviour", "queries") as Json[] | undefined) ?? [];

/** Each place a step tree lives in a behaviour, with its name. */
function trees(row: EntityRow): { where: string; run?: Step }[] {
  return [
    ...handlers(row).map((h) => ({ where: `on ${h.event}`, run: h.run })),
    ...activities(row).map((a) => ({ where: String(a.name ?? ""), run: a.run as Step | undefined })),
  ];
}

function sends(state: State): RawSend[] {
  const out: RawSend[] = [];
  for (const r of state.entities) {
    for (const a of (get(r.entity, "usable", "actions") as Json[] | undefined) ?? []) {
      const s = a.send as Json | undefined;
      if (s) out.push({ owner: r.id, where: "usable", to: target(s.to as Json, r.id), event: String(s.event ?? ""), args: s.args });
    }
    for (const t of trees(r))
      for (const st of steps(t.run)) {
        // An ask is a send that waits for its answer.
        const s = (st.send ?? st.ask) as Json | undefined;
        if (s) out.push({ owner: r.id, where: t.where, to: target(s.to as Json, r.id), event: String(s.event ?? ""), args: s.args });
      }
  }
  return out;
}

/** The state with the schema beside it, so a query can tell what a field
 * the editor left out holds. */
export type Known = State & { schema?: Schema };

/** What a field the editor left out holds: its type's zero value, as the
 * engine reads it (0, false, the enum's first value, or ""). */
export function scalarDefault(schema: Schema | undefined, path: string[]): string {
  const [component, field] = path;
  const message = schema?.components.find((c) => c.name === component)?.message;
  const f = message ? schema?.messages[message]?.fields.find((x) => x.name === field) : undefined;
  if (!f || f.repeated) return "";
  switch (f.type) {
    case "bool":
      return "false";
    case "int":
    case "float":
      return "0";
    case "enum":
      return (f.enum && schema?.enums[f.enum]?.[0]) ?? "";
    default:
      return "";
  }
}

/** A behaviour query's rule in a few words: the components it needs and
 * the fields it compares, such as "button, location · location.in = car". */
export function queryRule(owner: EntityRow, name: string): string {
  const q = queriesOf(owner).find((x) => x.name === name);
  if (!q) return "no such query";
  const withs = ((q.with as string[] | undefined) ?? []).join(", ") || "anything";
  const where = ((q.where as Json[] | undefined) ?? []).map((m) => `${m.field} ${m.not ? "!=" : "="} ${m.equals}`);
  return [withs, ...where].join(" · ");
}

/** The entities a behaviour's query finds. A `$param` matches any value the
 * param could take, as far as the world shows; given values narrow it. */
export function runQuery(state: State, owner: EntityRow, name: string, given: Record<string, string[]> = {}): string[] {
  const schema = (state as Known).schema;
  const q = queriesOf(owner).find((x) => x.name === name);
  if (!q) return [];
  const withs = (q.with as string[] | undefined) ?? [];
  const where = (q.where as Json[] | undefined) ?? [];
  const select = String(q.select ?? "");
  const out = new Set<string>();
  for (const r of state.entities) {
    if (!withs.every((c) => r.components.includes(c))) continue;
    const ok = where.every((m) => {
      const path = String(m.field ?? "").split(".");
      const raw = get(r.entity, ...path);
      // The editor leaves zero values out; they read as the engine reads them.
      const v = raw === undefined ? scalarDefault(schema, path) : String(raw);
      const want = String(m.equals ?? "");
      if (!want.startsWith("$")) return m.not ? v !== want : v === want;
      // A param could take any of its values, so a negated match holds
      // when any one of them differs.
      const vals = given[want.slice(1)];
      if (!vals) return v !== "" || !!m.not;
      // No known values: a negated match could still hold.
      if (!vals.length && m.not) return true;
      return m.not ? vals.some((x) => x !== v) : vals.includes(v);
    });
    if (!ok) continue;
    if (select) {
      const v = get(r.entity, ...select.split("."));
      if (typeof v === "string" && v) out.add(v);
    } else out.add(r.id);
  }
  return [...out];
}

/** Values an argument of a handler or activity can take: a `$x` is what
 * arrives for x at the entity, or what callers pass for an activity's
 * param x, followed through renames such as dock = $destination. */
function valuesFor(state: State, row: EntityRow, name: string, value: string, seen: Set<string> = new Set()): string[] {
  if (!value.startsWith("$")) return [value];
  const ref = value.slice(1).split(".")[0] || name;
  const out = new Set(argValues(state, row.id, ref, seen));
  for (const a of activities(row)) {
    if (!((a.params as string[] | undefined) ?? []).includes(ref)) continue;
    const key = `${row.id}\u0000${a.name}\u0000${ref}`;
    if (seen.has(key)) continue;
    seen.add(key);
    for (const t of trees(row))
      for (const st of steps(t.run)) {
        const c = st.call as Json | undefined;
        if (!c || c.activity !== a.name) continue;
        for (const x of (c.args as Json[] | undefined) ?? [])
          if (x.name === ref) for (const v of valuesFor(state, row, ref, String(x.value ?? ""), seen)) out.add(v);
      }
  }
  return [...out];
}

/** The wiring graph: sends between entities, engine events, moves and
 * things said in other rooms. */
export function wiring(state: State): Wire[] {
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  const out: Wire[] = [];
  const push = (w: Wire) => {
    if (!out.some((o) => o.kind === w.kind && o.from === w.from && o.to === w.to && o.event === w.event && o.where === w.where)) out.push(w);
  };
  const resolve = (owner: EntityRow, t: RawSend["to"]): { ids: string[]; maybe: boolean } => {
    if (t.kind === "entity") return { ids: [t.id], maybe: false };
    // An activity's param comes from its callers, an event's argument
    // from its senders.
    if (t.kind === "arg") return { ids: valuesFor(state, owner, t.id, "$" + t.id), maybe: true };
    if (t.kind === "query") {
      const given: Record<string, string[]> = {};
      for (const a of t.args ?? []) given[String(a.name ?? "")] = valuesFor(state, owner, String(a.name ?? ""), String(a.value ?? ""));
      return { ids: runQuery(state, owner, t.id, given), maybe: true };
    }
    return { ids: [], maybe: false };
  };
  for (const s of sends(state)) {
    const owner = rows.get(s.owner)!;
    const { ids, maybe } = resolve(owner, s.to);
    for (const id of ids) push({ kind: "send", from: s.owner, to: id, event: s.event, args: args(s.args), where: s.where, maybe });
  }
  for (const r of state.entities) {
    if (!get(r.entity, "behaviour")) continue;
    for (const h of handlers(r)) {
      // A handler listening through a query is one input: its sources
      // feed the query's node, and the node feeds the behaviour.
      const q = get(h.from, "query", "query") as string | undefined;
      const via = q ? queryNode(r.id, q) : "";
      // The node is there even when the query finds nothing yet.
      if (via) push({ kind: "send", from: via, to: r.id, event: h.event, args: [], where: `on ${h.event}`, maybe: false });
      for (const b of sources(state, r, h)) {
        const value = get(rows.get(b)?.entity, "button", "value");
        const args = value !== undefined ? [`value = ${value}`] : [];
        if (via) push({ kind: "member", from: b, to: via, event: "", args, where: `on ${h.event}`, maybe: false });
        else push({ kind: "send", from: b, to: r.id, event: h.event, args, where: `on ${h.event}`, maybe: false });
      }
    }
    for (const h of handlers(r)) if (engineEvents[h.event]) push({ kind: "engine", from: ENGINE, to: r.id, event: h.event, args: engineEvents[h.event].map((a) => `${a} = …`), where: `on ${h.event}`, maybe: false });
    for (const t of trees(r))
      for (const st of steps(t.run)) {
        const m = st.move as Json | undefined;
        if (m && !m.offstage && typeof m.to === "string" && m.to) {
          for (const id of valuesFor(state, r, "", m.to)) if (rows.has(id)) push({ kind: "move", from: r.id, to: id, event: "moves to", args: [], where: t.where, maybe: m.to.startsWith("$") });
        }
        const say = (st.say ?? st.tell) as Json | undefined;
        if (say?.to) {
          const { ids, maybe } = resolve(r, target(say.to as Json, r.id));
          for (const id of ids) if (id !== r.id) push({ kind: "say", from: r.id, to: id, event: "says in", args: [], where: t.where, maybe });
        }
      }
  }
  return out;
}

/** Columns for the graph: each entity one column right of the furthest
 * sender into it, the engine and pure senders first. Cycles are cut. */
export function layers(nodes: string[], wires: Wire[]): Map<string, number> {
  const depth = new Map<string, number>(nodes.map((n) => [n, 0]));
  const flow = wires.filter((w) => w.kind === "send" || w.kind === "engine" || w.kind === "member");
  for (let pass = 0; pass < nodes.length; pass++) {
    let changed = false;
    for (const w of flow) {
      const d = (depth.get(w.from) ?? 0) + 1;
      if (w.from !== w.to && d > (depth.get(w.to) ?? 0) && d < nodes.length) {
        depth.set(w.to, d);
        changed = true;
      }
    }
    if (!changed) break;
  }
  // Rooms moved to or spoken in sit one right of the behaviour that does it.
  for (const w of wires) if ((w.kind === "move" || w.kind === "say") && !flow.some((f) => f.to === w.to || f.from === w.to)) depth.set(w.to, Math.max(depth.get(w.to) ?? 0, (depth.get(w.from) ?? 0) + 1));
  return depth;
}

/** A line of a behaviour written out: words, with entity ids to link. */
export interface Line {
  depth: number;
  text: string;
  /** Entity ids mentioned in the line. */
  ids: string[];
}

const ms = (n: unknown) => {
  const v = Number(n ?? 0);
  return v % 1000 === 0 ? `${v / 1000} s` : `${v} ms`;
};

/** A condition in words, such as `Service elevator is in shaft-b`. */
export function condition(c: Json, rows: Map<string, EntityRow>): Line {
  const name = (id: string) => (id.startsWith("$") ? id : label(rows.get(id)) || id);
  const not = c.unset ? " not" : "";
  if (c.value || c.equals) return { depth: 0, text: `${name(String(c.value ?? ""))} is${not} ${name(String(c.equals ?? ""))}`, ids: [] };
  if (c.running) return { depth: 0, text: `${name(String(c.running))} is${not} busy with a run`, ids: [String(c.running)] };
  const who = String(c.entity ?? "") || "this";
  const ids = c.entity ? [String(c.entity)] : [];
  if (c.in) return { depth: 0, text: `${name(who === "this" ? "" : who) || "this"} is${not} in ${name(String(c.in))}`, ids: [...ids, String(c.in)] };
  if (c.is) return { depth: 0, text: `${who === "this" ? "this" : name(who)}'s state is${not} ${c.is}`, ids };
  if (c.state) return { depth: 0, text: `${who === "this" ? "this" : name(who)} is${not} ${c.state}`, ids };
  return { depth: 0, text: "always", ids };
}

function targetText(t: Json | undefined, rows: Map<string, EntityRow>, fallback: string): { text: string; ids: string[] } {
  if (!t) return { text: fallback, ids: [] };
  if (t.self) return { text: "itself", ids: [] };
  if (t.entity) return { text: label(rows.get(String(t.entity))) || String(t.entity), ids: [String(t.entity)] };
  if (t.arg) return { text: `the entity in $${t.arg}`, ids: [] };
  const q = t.query as Json | undefined;
  if (q) return { text: `what ${q.query}${(q.args as Json[] | undefined)?.length ? `(${args(q.args).join(", ")})` : ""} finds`, ids: [] };
  return { text: fallback, ids: [] };
}

/** A step tree as indented lines. */
export function describe(step: Step | undefined, rows: Map<string, EntityRow>, depth = 0, out: Line[] = []): Line[] {
  if (!step) return out;
  const line = (text: string, ids: string[] = []) => out.push({ depth, text, ids });
  const seq = get(step, "sequence", "steps") as Step[] | undefined;
  const par = get(step, "parallel", "steps") as Step[] | undefined;
  if (step.sequence) {
    line("In order:");
    for (const s of seq ?? []) describe(s, rows, depth + 1, out);
  } else if (step.parallel) {
    line("All at once:");
    for (const s of par ?? []) describe(s, rows, depth + 1, out);
  } else if (step.for_each) {
    const f = step.for_each as Json;
    const t = targetText(f.over as Json, rows, "nothing");
    const each = f.as ? `$${f.as}` : "$each";
    line(`For each ${each} in ${t.text}${f.in_turn ? `, one at a time${f.gap_ms ? `, ${ms(f.gap_ms)} apart` : ""}` : ", all at once"}:`, t.ids);
    describe(f.each as Step, rows, depth + 1, out);
  } else if (step.when) {
    const w = step.when as Json;
    const cs = ((w.conditions as Json[]) ?? []).map((c) => condition(c, rows));
    line(`If ${cs.map((c) => c.text).join(" and ") || "always"}:`, cs.flatMap((c) => c.ids));
    describe(w.then as Step, rows, depth + 1, out);
    if (w.otherwise) {
      line("Otherwise:");
      describe(w.otherwise as Step, rows, depth + 1, out);
    }
  } else if (step.call) {
    const c = step.call as Json;
    const a = args(c.args);
    line(`Do ${c.activity}${a.length ? ` with ${a.join(", ")}` : ""}`);
  } else if (step.set !== undefined) {
    line(`Become ${step.set}`);
  } else if (step.clear !== undefined) {
    line(`Stop being ${step.clear}`);
  } else if (step.move) {
    const m = step.move as Json;
    if (m.offstage) line("Leave, going offstage");
    else {
      const to = String(m.to ?? "");
      line(`Move to ${to.startsWith("$") ? to : label(rows.get(to)) || to}`, to.startsWith("$") ? [] : [to]);
    }
  } else if (step.say) {
    const s = step.say as Json;
    const t = targetText(s.to as Json, rows, "its own room");
    line(`Say “${get(s, "text", "value") ?? ""}” in ${t.text}`, t.ids);
  } else if (step.send) {
    const s = step.send as Json;
    const t = targetText(s.to as Json, rows, "nobody");
    const a = args(s.args);
    line(`Send ${s.event} to ${t.text}${a.length ? ` with ${a.join(", ")}` : ""}`, t.ids);
  } else if (step.ask) {
    const s = step.ask as Json;
    const t = targetText(s.to as Json, rows, "nobody");
    const a = args(s.args);
    line(`Ask ${t.text} to ${s.event}${a.length ? ` with ${a.join(", ")}` : ""}`, t.ids);
    if (s.done) {
      line("When done:");
      describe(s.done as Step, rows, depth + 1, out);
    }
    if (s.refused) {
      line("If refused ($why), instead:");
      describe(s.refused as Step, rows, depth + 1, out);
    } else line("If refused, stop.");
  } else if (step.tell) {
    const s = step.tell as Json;
    const t = targetText(s.to as Json, rows, "nobody");
    const x = s.except ? targetText(s.except as Json, rows, "") : undefined;
    line(`Tell ${t.text}${x ? `, except ${x.text},` : ""} “${get(s, "text", "value") ?? ""}”`, [...t.ids, ...(x?.ids ?? [])]);
  } else if (step.let) {
    const l = step.let as Json;
    const v = (o: unknown) => String(o ?? "");
    if (l.where) line(`Let $${l.as} = where ${targetText(l.where as Json, rows, "nothing").text} is`);
    else if (l.level !== undefined) line(`Let $${l.as} = the level of ${v(l.level)}`);
    else if (l.product) line(`Let $${l.as} = ${v(get(l, "product", "a"))} × ${v(get(l, "product", "b"))}`);
    else line(`Let $${l.as} = how far apart ${v(get(l, "difference", "a"))} and ${v(get(l, "difference", "b"))} are`);
  } else if (step.done !== undefined) {
    line("Answer: done");
  } else if (step.refuse !== undefined) {
    line(`Refuse: “${step.refuse}”, and stop`);
  } else if (step.rename) {
    line(`Rename to “${get(step, "rename", "value") ?? ""}”`);
  } else if (step.speak) {
    const set = get(step, "speak", "set");
    line(set ? `Speak from the ${set} dialogue` : "Speak from its own dialogue");
  } else if (step.wait_ms !== undefined) {
    line(`Wait ${ms(step.wait_ms)}`);
  } else if (step.wait !== undefined) {
    line(`Wait ${step.wait} ms`);
  } else {
    line("(empty step)");
  }
  return out;
}

/** An action's send, in words. */
export function actionSends(row: EntityRow, rows: Map<string, EntityRow>): Line[] {
  const out: Line[] = [];
  for (const a of (get(row.entity, "usable", "actions") as Json[] | undefined) ?? []) {
    const s = a.send as Json | undefined;
    if (!s) continue;
    const verb = String(a.command || a.verb || "use").replace(/^VERB_/, "").toLowerCase();
    const cs = ((a.conditions as Json[]) ?? []).map((c) => condition(c, rows));
    out.push({ depth: 0, text: `On ${verb}${cs.length ? `, if ${cs.map((c) => c.text).join(" and ")}` : ""}:`, ids: cs.flatMap((c) => c.ids) });
    describe({ send: s }, rows, 1, out);
  }
  return out;
}
