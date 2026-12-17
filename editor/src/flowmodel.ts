// A workflow drawn as a flow graph, in the manner of Bolt's flow graphs:
// units with ports, control wires that run left to right in the order
// steps happen, and value wires that carry an event's arguments and a
// query's results to the inputs that use them. It is a view of the
// workflow component's data; nothing here is stored.
import type { EntityRow, Json } from "./api";
import { get } from "./model";

export type PortType = "control" | "entity" | "list" | "text" | "number" | "any";

export interface Port {
  id: string;
  name: string;
  type: PortType;
  /** A literal value shown inline on an input that isn't wired. */
  value?: string;
}

export type UnitKind = "event" | "entry" | "query" | "branch" | "loop" | "action" | "flow";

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

/** The arguments an event carries, as far as the engine fixes them. */
const eventArgs: Record<string, string[]> = { pressed: ["button", "value"], docked: ["dock"], undocked: ["dock"] };

/** `$name` references in a step tree, in the order they appear. */
function refs(step: Json | undefined, out: string[] = []): string[] {
  if (!step) return out;
  for (const v of Object.values(step)) {
    if (typeof v === "string") {
      const m = /^\$([a-z_][a-z0-9_]*)/i.exec(v);
      if (m && !out.includes(m[1])) out.push(m[1]);
    } else if (v && typeof v === "object") {
      if (Array.isArray(v)) for (const x of v) refs(x as Json, out);
      else refs(v as Json, out);
    }
  }
  return out;
}

const condText = (c: Json) => {
  const who = String(c.entity ?? "");
  if (c.running) return `${c.running} is running`;
  if (c.in) return `${who} in ${c.in}`;
  if (c.state) return `${who} ${c.unset ? "not " : ""}${c.state}`;
  return "?";
};

/** The flow graph of one entity's workflow: each handler and activity as
 * a chain of units, and its queries as value units on the left. */
export function flow(row: EntityRow): Flow {
  const wf = get(row.entity, "workflow") as Json | undefined;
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
  const input = (scope: Scope, unit: Unit, id: string, name: string, value: string | undefined, type: PortType = typeOf(name)) => {
    const p: Port = { id, name, type };
    const m = value ? /^\$([a-z_][a-z0-9_]*)/i.exec(value) : null;
    const src = m ? scope.get(m[1]) : undefined;
    if (src) wires.push({ from: src.unit, out: src.port, to: unit.id, in: id, type });
    else if (value) p.value = value;
    unit.inputs.push(p);
  };
  const target = (scope: Scope, unit: Unit, t: Json | undefined, name = "to") => {
    if (!t) return;
    if (t.self) return input(scope, unit, name, name, "self");
    if (t.entity) return input(scope, unit, name, name, String(t.entity));
    if (t.arg) return input(scope, unit, name, name, `$${t.arg}`);
    const q = t.query as Json | undefined;
    if (q) {
      unit.inputs.push({ id: name, name, type: "list" });
      wires.push({ from: `q:${q.query}`, out: "found", to: unit.id, in: name, type: "list" });
      for (const a of (q.args as Json[] | undefined) ?? []) {
        const qid = `q:${q.query}`;
        const m = /^\$([a-z_][a-z0-9_]*)/i.exec(String(a.value ?? ""));
        const src = m ? scope.get(m[1]) : undefined;
        if (src) wires.push({ from: src.unit, out: src.port, to: qid, in: String(a.name), type: "entity" });
      }
    }
  };
  const unit = (kind: UnitKind, title: string, col: number, row: number, sub?: string): Unit => {
    const u: Unit = { id: `u${n++}`, kind, title, sub, inputs: [], outputs: [], col, row };
    units.push(u);
    return u;
  };
  const link = (from: { unit: string; port: string }[], to: Unit) => {
    to.inputs.unshift({ id: "in", name: "", type: "control" });
    for (const f of from) wires.push({ from: f.unit, out: f.port, to: to.id, in: "in", type: "control" });
  };

  /** Draws a step after the given control outputs, at a column and row,
   * and returns the control outputs that follow it. */
  const emit = (step: Json | undefined, after: { unit: string; port: string }[], col: number, row: number, scope: Scope): { exits: { unit: string; port: string }[]; col: number } => {
    if (!step) return { exits: after, col };
    const seq = get(step, "sequence", "steps") as Json[] | undefined;
    if (seq) {
      let at = { exits: after, col };
      for (const s of seq) at = emit(s, at.exits, at.col, row, scope);
      return at;
    }
    const par = get(step, "parallel", "steps") as Json[] | undefined;
    if (par) {
      const exits: { unit: string; port: string }[] = [];
      let end = col;
      par.forEach((s, i) => {
        const r = i === 0 ? row : ++rowNext;
        const at = emit(s, after, col, r, scope);
        exits.push(...at.exits);
        end = Math.max(end, at.col);
      });
      return { exits, col: end };
    }
    const when = step.when as Json | undefined;
    if (when) {
      const u = unit("branch", "If", col, row, ((when.conditions as Json[] | undefined) ?? []).map(condText).join(" and "));
      link(after, u);
      u.outputs.push({ id: "true", name: "true", type: "control" }, { id: "false", name: "false", type: "control" });
      const a = emit(when.then as Json, [{ unit: u.id, port: "true" }], col + 1, row, scope);
      const exits = [...a.exits];
      let end = a.col;
      if (when.otherwise) {
        const b = emit(when.otherwise as Json, [{ unit: u.id, port: "false" }], col + 1, ++rowNext, scope);
        exits.push(...b.exits);
        end = Math.max(end, b.col);
      } else exits.push({ unit: u.id, port: "false" });
      return { exits, col: end };
    }
    const each = step.for_each as Json | undefined;
    if (each) {
      const fe = each;
      const u = unit("loop", fe.in_turn ? "For each, in turn" : "For each, at once", col, row, fe.gap_ms ? `${Number(fe.gap_ms) / 1000} s apart` : undefined);
      link(after, u);
      target(scope, u, fe.over as Json, "over");
      const as = String(fe.as ?? "item");
      u.outputs.push({ id: "body", name: "each", type: "control" }, { id: "item", name: as, type: "entity" }, { id: "done", name: "done", type: "control" });
      const inner = new Map(scope).set(as, { unit: u.id, port: "item" });
      const r = ++rowNext;
      emit(fe.each as Json, [{ unit: u.id, port: "body" }], col + 1, r, inner);
      return { exits: [{ unit: u.id, port: "done" }], col: col + 1 };
    }
    let u: Unit;
    if (step.call) {
      const c = step.call as Json;
      u = unit("flow", `Do ${c.activity}`, col, row);
      link(after, u);
      for (const a of (c.args as Json[] | undefined) ?? []) input(scope, u, String(a.name), String(a.name), String(a.value ?? ""));
    } else if (step.say) {
      const s = step.say as Json;
      u = unit("action", "Say", col, row);
      link(after, u);
      input(scope, u, "text", "text", String(get(s, "text", "value") ?? ""), "text");
      if (s.to) target(scope, u, s.to as Json, "in");
    } else if (step.move) {
      const m = step.move as Json;
      u = unit("action", m.offstage ? "Leave" : "Move", col, row, m.offstage ? "goes offstage" : undefined);
      link(after, u);
      if (!m.offstage) input(scope, u, "to", "to", String(m.to ?? ""));
    } else if (step.send) {
      const s = step.send as Json;
      u = unit("action", `Send ${s.event}`, col, row);
      link(after, u);
      target(scope, u, s.to as Json);
      for (const a of (s.args as Json[] | undefined) ?? []) input(scope, u, `a:${a.name}`, String(a.name), String(a.value ?? ""));
    } else if (step.wait_ms !== undefined) {
      u = unit("action", "Wait", col, row);
      link(after, u);
      input(scope, u, "ms", "seconds", String(Number(step.wait_ms) / 1000), "number");
    } else if (step.set !== undefined || step.clear !== undefined) {
      u = unit("action", step.set !== undefined ? "Set" : "Clear", col, row);
      link(after, u);
      input(scope, u, "state", "state", String(step.set ?? step.clear), "text");
    } else {
      u = unit("action", "Step", col, row);
      link(after, u);
    }
    u.outputs.unshift({ id: "out", name: "", type: "control" });
    return { exits: [{ unit: u.id, port: "out" }], col: col + 1 };
  };

  const chain = (start: Unit, run: Json | undefined, scope: Scope, conditions: Json[]) => {
    let after = [{ unit: start.id, port: "out" }];
    let col = 2;
    if (conditions.length) {
      const b = unit("branch", "If", col, row0, conditions.map(condText).join(" and "));
      link(after, b);
      b.outputs.push({ id: "true", name: "true", type: "control" }, { id: "false", name: "false", type: "control" });
      after = [{ unit: b.id, port: "true" }];
      col++;
    }
    emit(run, after, col, row0, scope);
    row0 = rowNext + 1;
    rowNext = row0;
  };

  handlers.forEach((h, i) => {
    const event = String(h.event ?? "");
    const run = h.run as Json | undefined;
    const names = eventArgs[event] ?? refs(run);
    const e: Unit = { id: `h${i}`, kind: "event", title: `On ${event}`, inputs: [], outputs: [{ id: "out", name: "", type: "control" }, ...names.map((a) => ({ id: a, name: a, type: "entity" as PortType }))], col: 1, row: row0 };
    units.push(e);
    const from = h.from as Json | undefined;
    if (from?.entity) e.inputs.push({ id: "from", name: "from", type: "entity", value: String(from.entity) });
    const fq = get(from, "query", "query") as string | undefined;
    if (fq) {
      e.inputs.push({ id: "from", name: "from", type: "list" });
      wires.push({ from: `q:${fq}`, out: "found", to: e.id, in: "from", type: "list" });
    }
    const scope: Scope = new Map(names.map((a) => [a, { unit: e.id, port: a }]));
    chain(e, run, scope, (h.conditions as Json[] | undefined) ?? []);
  });
  activities.forEach((a, i) => {
    const params = (a.params as string[] | undefined) ?? [];
    const e: Unit = { id: `a${i}`, kind: "entry", title: `Activity ${a.name}`, inputs: [], outputs: [{ id: "out", name: "", type: "control" }, ...params.map((p) => ({ id: p, name: p, type: "entity" as PortType }))], col: 1, row: row0 };
    units.push(e);
    chain(e, a.run as Json, new Map(params.map((p) => [p, { unit: e.id, port: p }])), []);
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
