// A behaviour drawn as a flow graph, in the manner of Bolt's flow graphs:
// units with ports, control wires that run left to right in the order
// steps happen, and value wires that carry an event's arguments, values
// worked out on the way and a query's results to the inputs that use them.
// It is a view of the behaviour component's data: every unit knows where
// its step sits in the entity, so the graph can edit that data in place
// (see flowedit.ts); nothing else is stored.
import type { EntityRow, Json } from "./api";
import { get } from "./model";

export type PortType = "control" | "entity" | "list" | "text" | "number" | "any";

/** A path into the entity, as setIn takes it. */
export type Path = (string | number)[];

/** Where a new step goes: into a list of steps at an index, or before or
 * after the step in a single slot (wrapping both in a sequence). */
export type Insert = { list: Path; index: number } | { slot: Path; where: "before" | "after" };

/** How an input's literal is stored: as it is, as a target (an entity id,
 * `$arg` or `self`), or as seconds kept in milliseconds. */
export type EditAs = "plain" | "target" | "seconds";

export interface Port {
  id: string;
  name: string;
  type: PortType;
  /** A literal value shown inline on an input that isn't wired. */
  value?: string;
  /** Where an input's value is stored, so it can be typed or wired. */
  edit?: { path: Path; as: EditAs; raw: string };
  /** For a value output: the argument name it provides, used as `$arg`. */
  arg?: string;
  /** Where a value output's name is stored, so it can be renamed. */
  rename?: Path;
  /** For a control output: where a step added after it goes. */
  insert?: Insert;
  /** An output nothing is wired to that stops the run if taken. */
  faded?: boolean;
}

export type UnitKind = "event" | "entry" | "query" | "branch" | "loop" | "action" | "flow" | "value" | "answer";

export interface Unit {
  id: string;
  kind: UnitKind;
  title: string;
  /** A short line under the title, such as a query's rule. */
  sub?: string;
  inputs: Port[];
  outputs: Port[];
  col: number;
  row: number;
  /** Where the unit's step is, for removing it; absent for units that
   * aren't steps (events, activities, queries, a handler's conditions). */
  step?: Path;
}

export interface FlowWire {
  from: string;
  out: string;
  to: string;
  in: string;
  type: PortType;
}

export interface Flow {
  units: Unit[];
  wires: FlowWire[];
}

const typeOf = (name: string): PortType => (name === "text" ? "text" : name === "ms" ? "number" : "entity");

/** The arguments an event carries, as far as the engine fixes them. Every
 * event also carries `by`, who caused it. */
const eventArgs: Record<string, string[]> = { pressed: ["button", "value", "by"], docked: ["dock"], undocked: ["dock"], changed: ["state", "from", "transition", "machine", "by"] };

const REF = /^\$([a-z_][a-z0-9_]*)/i;

/** `$name` references and `{name}` placeholders in a step tree, in the
 * order they appear. */
function refs(step: Json | undefined, out: string[] = []): string[] {
  if (!step) return out;
  for (const v of Object.values(step)) {
    if (typeof v === "string") {
      const m = REF.exec(v);
      if (m && !out.includes(m[1])) out.push(m[1]);
      for (const p of v.matchAll(/\{([A-Za-z_][A-Za-z0-9_]*)\}/g)) if (!out.includes(p[1])) out.push(p[1]);
    } else if (v && typeof v === "object") {
      if (Array.isArray(v)) for (const x of v) refs(x as Json, out);
      else refs(v as Json, out);
    }
  }
  return out;
}

const condText = (c: Json) => {
  const who = String(c.entity ?? "");
  const not = c.unset ? "not " : "";
  if (c.value || c.equals) return `${c.value ?? "?"} is ${not}${c.equals ?? "?"}`;
  if (c.running) return `${c.running} is ${not}running`;
  if (c.in) return `${who} ${not}in ${c.in}`;
  if (c.is) return `${who}'s state is ${not}${c.is}`;
  if (c.state) return `${who} ${c.unset ? "not " : ""}${c.state}`;
  return "?";
};

/** A target as one value: an entity id, `$arg`, `self`, or a query. */
export function targetText(t: Json | undefined): string {
  if (!t) return "";
  if (t.self) return "self";
  if (t.arg) return `$${t.arg}`;
  if (t.query) return `query ${get(t, "query", "query")}`;
  return String(t.entity ?? "");
}

/** Where a new step goes before the first step in slot. */
export function before(slot: Path, step: Json | undefined): Insert {
  if (step && get(step, "sequence")) return { list: [...slot, "sequence", "steps"], index: 0 };
  return { slot, where: "before" };
}

/** The flow graph of one entity's behaviour: each handler and activity as
 * a chain of units, and its queries as value units on the left. */
export function flow(row: EntityRow): Flow {
  const wf = get(row.entity, "behaviour") as Json | undefined;
  const units: Unit[] = [];
  const wires: FlowWire[] = [];
  if (!wf) return { units, wires };
  const queries = (wf.queries as Json[] | undefined) ?? [];
  const handlers = (wf.handlers as Json[] | undefined) ?? [];
  const activities = (wf.activities as Json[] | undefined) ?? [];
  let n = 0;
  let row0 = 0;
  // The rows a chain has used so far, so a branch takes the next free one.
  let rowNext = 0;

  for (const q of queries) {
    const where = ((q.where as Json[] | undefined) ?? []).map((m) => `${m.field} ${m.not ? "!=" : "="} ${m.equals}`);
    units.push({
      id: `q:${q.name}`,
      kind: "query",
      title: `Query ${q.name}`,
      sub: [((q.with as string[] | undefined) ?? []).join(", ") || "anything", ...where].join(" · "),
      inputs: ((q.params as string[] | undefined) ?? []).map((p) => ({ id: p, name: p, type: "entity" })),
      outputs: [{ id: "found", name: "found", type: "list" }],
      col: 0,
      row: 0,
    });
  }

  // Values in scope: an argument name and the port that provides it.
  type Scope = Map<string, { unit: string; port: string }>;
  type Exit = { unit: string; port: string };
  const input = (scope: Scope, unit: Unit, id: string, name: string, value: string | undefined, path: Path, type: PortType = typeOf(name), as: EditAs = "plain") => {
    const p: Port = { id, name, type, edit: { path, as, raw: value ?? "" } };
    const m = value ? REF.exec(value) : null;
    const src = m ? scope.get(m[1]) : undefined;
    if (src) wires.push({ from: src.unit, out: src.port, to: unit.id, in: id, type });
    else if (value) p.value = value;
    unit.inputs.push(p);
  };
  // id is the port's id, unique on the unit; label, if given, is the name
  // shown (Say's destination is labelled "in", beside the control input).
  const target = (scope: Scope, unit: Unit, t: Json | undefined, id: string, path: Path, label = id) => {
    const q = t?.query as Json | undefined;
    if (q) {
      unit.inputs.push({ id, name: label, type: "list", edit: { path, as: "target", raw: targetText(t) } });
      wires.push({ from: `q:${q.query}`, out: "found", to: unit.id, in: id, type: "list" });
      const qid = `q:${q.query}`;
      for (const a of (q.args as Json[] | undefined) ?? []) {
        const value = String(a.value ?? "");
        const m = REF.exec(value);
        const src = m ? scope.get(m[1]) : undefined;
        if (src) wires.push({ from: src.unit, out: src.port, to: qid, in: String(a.name), type: "entity" });
        else if (value) {
          // A literal argument is written on the query's param.
          const port = units.find((u) => u.id === qid)?.inputs.find((p) => p.id === String(a.name));
          if (port) port.value = value;
        }
      }
      return;
    }
    input(scope, unit, id, label, targetText(t), path, "entity", "target");
  };
  const unit = (kind: UnitKind, title: string, col: number, row: number, step?: Path, sub?: string): Unit => {
    const u: Unit = { id: `u${n++}`, kind, title, sub, inputs: [], outputs: [], col, row, step };
    units.push(u);
    return u;
  };
  const link = (from: Exit[], to: Unit) => {
    to.inputs.unshift({ id: "in", name: "", type: "control" });
    for (const f of from) wires.push({ from: f.unit, out: f.port, to: to.id, in: "in", type: "control" });
  };
  const control = (u: Unit, id: string, name: string, insert: Insert, faded = false): Exit => {
    u.outputs.push({ id, name, type: "control", insert, faded: faded || undefined });
    return { unit: u.id, port: id };
  };
  const valueOut = (u: Unit, name: string, type: PortType, rename?: Path): Port => {
    const p: Port = { id: `v:${name}`, name, type, arg: name, rename };
    u.outputs.push(p);
    return p;
  };

  /**
   * Draws the step at path after the given control outputs, at a column
   * and row, and returns the control outputs that follow it. next is
   * where a step added after it goes.
   */
  const emit = (step: Json | undefined, path: Path, next: Insert, after: Exit[], col: number, row: number, scope: Scope): { exits: Exit[]; col: number } => {
    if (!step) return { exits: after, col };
    const seq = get(step, "sequence") as Json | undefined;
    if (seq) {
      const steps = (seq.steps as Json[] | undefined) ?? [];
      const list = [...path, "sequence", "steps"];
      let at = { exits: after, col };
      steps.forEach((s, i) => {
        // Even after the last step, a new one joins this sequence, where
        // the values its steps name are still in reach.
        at = emit(s, [...list, i], { list, index: i + 1 }, at.exits, at.col, row, scope);
      });
      return at;
    }
    const par = get(step, "parallel", "steps") as Json[] | undefined;
    if (par) {
      const exits: Exit[] = [];
      let end = col;
      par.forEach((s, i) => {
        const r = i === 0 ? row : ++rowNext;
        const p = [...path, "parallel", "steps", i];
        const at = emit(s, p, { slot: p, where: "after" }, after, col, r, scope);
        exits.push(...at.exits);
        end = Math.max(end, at.col);
      });
      return { exits, col: end };
    }
    const when = step.when as Json | undefined;
    if (when) {
      const u = unit("branch", "If", col, row, path, ((when.conditions as Json[] | undefined) ?? []).map(condText).join(" and ") || "no conditions yet");
      link(after, u);
      // A compare takes its two values as inputs, so a let's output can
      // be wired into it.
      ((when.conditions as Json[] | undefined) ?? []).forEach((c, i) => {
        if (!c.value && !c.equals) return;
        const at = [...path, "when", "conditions", i];
        input(scope, u, `c${i}:value`, "value", c.value as string | undefined, [...at, "value"]);
        input(scope, u, `c${i}:equals`, c.unset ? "is not" : "equals", c.equals as string | undefined, [...at, "equals"]);
      });
      const thenPath = [...path, "when", "then"];
      const elsePath = [...path, "when", "otherwise"];
      const t = control(u, "true", "true", before(thenPath, when.then as Json));
      const f = control(u, "false", "false", before(elsePath, when.otherwise as Json));
      const a = emit(when.then as Json, thenPath, { slot: thenPath, where: "after" }, [t], col + 1, row, scope);
      const exits = [...a.exits];
      let end = a.col;
      if (when.otherwise) {
        const b = emit(when.otherwise as Json, elsePath, { slot: elsePath, where: "after" }, [f], col + 1, ++rowNext, scope);
        exits.push(...b.exits);
        end = Math.max(end, b.col);
      } else exits.push(f);
      return { exits, col: end };
    }
    const each = step.for_each as Json | undefined;
    if (each) {
      const fe = each;
      const u = unit("loop", fe.in_turn ? "For each, in turn" : "For each, at once", col, row, path, fe.gap_ms ? `${Number(fe.gap_ms) / 1000} s apart` : undefined);
      link(after, u);
      target(scope, u, fe.over as Json, "over", [...path, "for_each", "over"]);
      // The loader binds $each when as is left out.
      const as = String(fe.as || "each");
      const eachPath = [...path, "for_each", "each"];
      control(u, "body", "each", before(eachPath, fe.each as Json));
      valueOut(u, as, "entity", [...path, "for_each", "as"]);
      const done = control(u, "done", "done", next);
      const inner = new Map(scope).set(as, { unit: u.id, port: `v:${as}` });
      emit(fe.each as Json, eachPath, { slot: eachPath, where: "after" }, [{ unit: u.id, port: "body" }], col + 1, ++rowNext, inner);
      return { exits: [done], col: col + 1 };
    }
    const ask = step.ask as Json | undefined;
    if (ask) {
      const p = [...path, "ask"];
      const u = unit("flow", "Ask", col, row, path);
      link(after, u);
      target(scope, u, ask.to as Json, "to", [...p, "to"]);
      input(scope, u, "event", "event", String(ask.event ?? ""), [...p, "event"], "text");
      ((ask.args as Json[] | undefined) ?? []).forEach((a, i) => input(scope, u, `a:${a.name}`, String(a.name), String(a.value ?? ""), [...p, "args", i, "value"]));
      const donePath = [...p, "done"];
      const refusedPath = [...p, "refused"];
      // Steps added after done go into the done branch when there is one,
      // else straight after the ask.
      const done = control(u, "done", "done", ask.done ? before(donePath, ask.done as Json) : next);
      const refused = control(u, "refused", "refused", before(refusedPath, ask.refused as Json), !ask.refused);
      let exits = [done];
      let end = col + 1;
      if (ask.done) {
        const a = emit(ask.done as Json, donePath, { slot: donePath, where: "after" }, [done], col + 1, row, scope);
        exits = a.exits;
        end = a.col;
      }
      if (ask.refused) {
        valueOut(u, "why", "text");
        const inner = new Map(scope).set("why", { unit: u.id, port: "v:why" });
        // The refused branch is where the run goes instead: it doesn't
        // join the steps after the ask.
        emit(ask.refused as Json, refusedPath, { slot: refusedPath, where: "after" }, [refused], col + 1, ++rowNext, inner);
      }
      return { exits, col: end };
    }
    const let_ = step.let as Json | undefined;
    if (let_) {
      const p = [...path, "let"];
      const as = String(let_.as ?? "");
      let u: Unit;
      if (let_.where) {
        u = unit("value", "Where is", col, row, path);
        link(after, u);
        target(scope, u, let_.where as Json, "of", [...p, "where"]);
      } else if (let_.level !== undefined) {
        u = unit("value", "Level of", col, row, path, "the floor's order");
        link(after, u);
        input(scope, u, "of", "of", String(let_.level ?? ""), [...p, "level"]);
      } else {
        const op = let_.product ? "product" : "difference";
        u = unit("value", op === "product" ? "Multiply" : "Difference", col, row, path, op === "difference" ? "how far apart" : undefined);
        link(after, u);
        input(scope, u, "a", "a", String(get(let_, op, "a") ?? ""), [...p, op, "a"], "number");
        input(scope, u, "b", "b", String(get(let_, op, "b") ?? ""), [...p, op, "b"], "number");
      }
      u.outputs.unshift({ id: "out", name: "", type: "control", insert: next });
      valueOut(u, as, let_.where ? "entity" : "number", [...p, "as"]);
      scope.set(as, { unit: u.id, port: `v:${as}` });
      return { exits: [{ unit: u.id, port: "out" }], col: col + 1 };
    }
    let u: Unit;
    if (step.call) {
      const c = step.call as Json;
      u = unit("flow", `Do ${c.activity}`, col, row, path);
      link(after, u);
      input(scope, u, "activity", "activity", String(c.activity ?? ""), [...path, "call", "activity"], "text");
      ((c.args as Json[] | undefined) ?? []).forEach((a, i) => input(scope, u, String(a.name), String(a.name), String(a.value ?? ""), [...path, "call", "args", i, "value"]));
    } else if (step.say) {
      const s = step.say as Json;
      u = unit("action", "Say", col, row, path);
      link(after, u);
      input(scope, u, "text", "text", String(get(s, "text", "value") ?? ""), [...path, "say", "text", "value"], "text");
      target(scope, u, s.to as Json, "to", [...path, "say", "to"], "in");
    } else if (step.tell) {
      const s = step.tell as Json;
      u = unit("action", "Tell", col, row, path);
      link(after, u);
      input(scope, u, "text", "text", String(get(s, "text", "value") ?? ""), [...path, "tell", "text", "value"], "text");
      // `{name}` in the text reads an argument: wire it in too.
      for (const m of String(get(s, "text", "value") ?? "").matchAll(/\{([A-Za-z_][A-Za-z0-9_]*)\}/g)) {
        const src = scope.get(m[1]);
        if (src) wires.push({ from: src.unit, out: src.port, to: u.id, in: "text", type: "entity" });
      }
      target(scope, u, s.to as Json, "to", [...path, "tell", "to"]);
      target(scope, u, s.except as Json, "except", [...path, "tell", "except"]);
    } else if (step.move) {
      const m = step.move as Json;
      u = unit("action", m.offstage ? "Leave" : "Move", col, row, path, m.offstage ? "goes offstage" : undefined);
      link(after, u);
      if (!m.offstage) input(scope, u, "to", "to", String(m.to ?? ""), [...path, "move", "to"]);
    } else if (step.send) {
      const s = step.send as Json;
      u = unit("action", "Send", col, row, path);
      link(after, u);
      target(scope, u, s.to as Json, "to", [...path, "send", "to"]);
      input(scope, u, "event", "event", String(s.event ?? ""), [...path, "send", "event"], "text");
      ((s.args as Json[] | undefined) ?? []).forEach((a, i) => input(scope, u, `a:${a.name}`, String(a.name), String(a.value ?? ""), [...path, "send", "args", i, "value"]));
    } else if (step.wait_ms !== undefined || step.wait !== undefined) {
      u = unit("action", "Wait", col, row, path);
      link(after, u);
      if (step.wait !== undefined) input(scope, u, "ms", "ms", String(step.wait), [...path, "wait"], "number");
      else input(scope, u, "ms", "seconds", String(Number(step.wait_ms) / 1000), [...path, "wait_ms"], "number", "seconds");
    } else if (step.set !== undefined || step.clear !== undefined) {
      const key = step.set !== undefined ? "set" : "clear";
      u = unit("action", key === "set" ? "Set" : "Clear", col, row, path);
      link(after, u);
      input(scope, u, "state", "state", String(step[key] ?? ""), [...path, key], "text");
    } else if (step.done !== undefined) {
      u = unit("answer", "Done", col, row, path, "answers the ask: done");
      link(after, u);
    } else if (step.refuse !== undefined) {
      // A refusal ends the branch: nothing follows it.
      u = unit("answer", "Refuse", col, row, path, "answers the ask: refused");
      link(after, u);
      input(scope, u, "why", "why", String(step.refuse ?? ""), [...path, "refuse"], "text");
      return { exits: [], col: col + 1 };
    } else {
      u = unit("action", "Step", col, row, path);
      link(after, u);
    }
    u.outputs.unshift({ id: "out", name: "", type: "control", insert: next });
    return { exits: [{ unit: u.id, port: "out" }], col: col + 1 };
  };

  const chain = (start: Unit, run: Json | undefined, runPath: Path, scope: Scope, conditions: Json[]) => {
    let after: Exit[] = [{ unit: start.id, port: "out" }];
    let col = 2;
    if (conditions.length) {
      const b = unit("branch", "If", col, row0, undefined, conditions.map(condText).join(" and "));
      link(after, b);
      // When the conditions don't hold, the handler doesn't run.
      after = [control(b, "true", "true", before(runPath, run))];
      b.outputs.push({ id: "false", name: "false", type: "control", faded: true });
      col++;
    }
    emit(run, runPath, { slot: runPath, where: "after" }, after, col, row0, scope);
    row0 = rowNext + 1;
    rowNext = row0;
  };

  const outs = (names: string[]): Port[] => names.map((a) => ({ id: a, name: a, type: "entity" as PortType, arg: a }));
  handlers.forEach((h, i) => {
    const event = String(h.event ?? "");
    const run = h.run as Json | undefined;
    const runPath: Path = ["behaviour", "handlers", i, "run"];
    // changed also carries the machine's state values, named by the author.
    const names =
      event === "changed"
        ? [...new Set([...eventArgs.changed, ...refs(run), ...refs({ conditions: h.conditions } as Json)])]
        : (eventArgs[event] ?? [...new Set([...refs(run), "by"])]);
    const e: Unit = { id: `h${i}`, kind: "event", title: `On ${event}`, inputs: [], outputs: [{ id: "out", name: "", type: "control", insert: before(runPath, run) }, ...outs(names)], col: 1, row: row0 };
    units.push(e);
    const from = h.from as Json | undefined;
    if (from?.entity) e.inputs.push({ id: "from", name: "from", type: "entity", value: String(from.entity) });
    const fq = get(from, "query", "query") as string | undefined;
    if (fq) {
      e.inputs.push({ id: "from", name: "from", type: "list" });
      wires.push({ from: `q:${fq}`, out: "found", to: e.id, in: "from", type: "list" });
    }
    const scope: Scope = new Map(names.map((a) => [a, { unit: e.id, port: a }]));
    chain(e, run, runPath, scope, (h.conditions as Json[] | undefined) ?? []);
  });
  activities.forEach((a, i) => {
    const params = (a.params as string[] | undefined) ?? [];
    const runPath: Path = ["behaviour", "activities", i, "run"];
    const e: Unit = { id: `a${i}`, kind: "entry", title: `Activity ${a.name}`, inputs: [], outputs: [{ id: "out", name: "", type: "control", insert: before(runPath, a.run as Json) }, ...outs(params)], col: 1, row: row0 };
    units.push(e);
    chain(e, a.run as Json, runPath, new Map(params.map((p) => [p, { unit: e.id, port: p }])), []);
  });

  // Queries sit in the first column beside the chains that use them.
  const qs = units.filter((u) => u.kind === "query");
  qs.forEach((q) => {
    const users = wires.filter((w) => w.from === q.id).map((w) => units.find((u) => u.id === w.to)!.row);
    q.row = users.length ? Math.min(...users) : 0;
  });
  const taken = new Set<number>();
  for (const q of qs.sort((a, b) => a.row - b.row)) {
    while (taken.has(q.row)) q.row++;
    taken.add(q.row);
  }
  return { units, wires };
}
