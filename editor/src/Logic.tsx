// The Logic workspace: a wiring graph of who sends what to whom, and the
// selected entity's behaviour written out as steps. The graph is a view of
// the same entities as every other workspace; the Flow view edits a
// workflow in place, and the Inspector beside it edits anything.
import { useMemo, useState } from "react";
import type { Entity, EntityRow, Json, State } from "./api";
import { FlowView } from "./Flow";
import { ThreadView } from "./Thread";
import { Icon } from "./icons";
import { get, iconOf, label } from "./model";
import type { Schema } from "./api";
import { actionSends, condition, describe, ENGINE, handlers, layers, queryRule, runQuery, wiring, type Line, type Wire, type WireKind } from "./logicmodel";

const isQuery = (id: string) => id.includes("#");

// Column and row pitch, and node size, in pixels.
const CW = 310;
const RH = 58;
const NW = 178;
const NH = 38;
// A query node is taller: it shows its rule and what it finds.
const QH = 54;
const PAD = 24;

const kinds: [WireKind, string][] = [["send", "Sends"], ["engine", "Engine events"], ["move", "Moves"], ["say", "Says in"]];

export type LogicMode = "overview" | "flow" | "thread";

/** center is what Follow the thread starts from: the selected entity, or a
 * fact or dialogue file in focus; onPick makes another object the center. */
export function LogicView({ state, schema, selected, onSelect, onClear, onChange, mode, onMode, center, onPick }: { state: State; schema: Schema; selected: string[]; onSelect: (id: string, how?: "only" | "toggle") => void; onClear: () => void; onChange?: (id: string, mutate: (e: Entity) => Entity) => void; mode: LogicMode; onMode: (m: LogicMode) => void; center: string; onPick: (ref: string) => void }) {
  const rows = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state]);
  // Queries read fields the editor left out as their zero values, which
  // takes the schema.
  const known = useMemo(() => ({ ...state, schema }), [state, schema]);
  const all = useMemo(() => wiring(known), [known]);
  const [shown, setShown] = useState<Set<WireKind>>(new Set(["send", "engine"]));
  // Overview: who talks to whom. Flow: one workflow's flow graph. Thread:
  // what one object depends on and affects.
  const setMode = onMode;
  // A query node reads from the entities, so what it finds right now is
  // listed on the node, not drawn as arrows into it.
  const wires = all.filter((w) => w.kind !== "member" && shown.has(w.kind));
  const members = (id: string) => all.filter((w) => w.kind === "member" && w.to === id).map((w) => w.from);
  // One arrow per sender, receiver and kind, labelled with all its events.
  const drawn = useMemo(() => {
    const out = new Map<string, Wire & { events: string[] }>();
    for (const w of wires) {
      const k = `${w.kind} ${w.from} ${w.to}`;
      const o = out.get(k);
      if (!o) out.set(k, { ...w, events: [w.event] });
      else {
        if (!o.events.includes(w.event)) o.events.push(w.event);
        o.maybe = o.maybe && w.maybe;
      }
    }
    return [...out.values()];
  }, [wires]);
  const nodes = useMemo(() => {
    const ids = new Set<string>();
    for (const w of wires) ids.add(w.from).add(w.to);
    // Workflows nobody wires to still show, so they can be found.
    for (const r of state.entities) if (get(r.entity, "workflow")) ids.add(r.id);
    return [...ids];
  }, [wires, state]);
  const depth = useMemo(() => layers(nodes, wires), [nodes, wires]);
  const pos = useMemo(() => {
    const cols = new Map<number, string[]>();
    for (const n of nodes) cols.set(depth.get(n) ?? 0, [...(cols.get(depth.get(n) ?? 0) ?? []), n]);
    const out = new Map<string, { x: number; y: number }>();
    const name = (id: string) => (id === ENGINE ? "" : nodeName(rows, id));
    const tallest = Math.max(0, ...[...cols.values()].map((ids) => ids.length));
    for (const [c, ids] of cols) {
      ids.sort((a, b) => (a === ENGINE ? -1 : b === ENGINE ? 1 : name(a).localeCompare(name(b), undefined, { numeric: true })));
      // Shorter columns sit centred against the tallest.
      const top = ((tallest - ids.length) * RH) / 2;
      ids.forEach((id, i) => out.set(id, { x: PAD + c * CW, y: PAD + top + i * RH }));
    }
    return out;
  }, [nodes, depth, rows]);
  const width = Math.max(...[...pos.values()].map((p) => p.x + NW), 0) + PAD + 60;
  const height = Math.max(...[...pos.values()].map((p) => p.y + NH), 0) + PAD;
  const focus = selected.length === 1 ? selected[0] : "";
  const lit = (w: Wire) => !focus || w.from === focus || w.to === focus || w.from.split("#")[0] === focus || w.to.split("#")[0] === focus;

  const toggle = (k: WireKind) => setShown((s) => {
    const n = new Set(s);
    if (n.has(k)) n.delete(k);
    else n.add(k);
    return n;
  });

  return (
    <div className="area logicws">
      <div className="ahead">
        <div className="seg">
          <button className={mode === "overview" ? "on" : ""} aria-pressed={mode === "overview"} onClick={() => setMode("overview")}>Overview</button>
          <button className={mode === "flow" ? "on" : ""} aria-pressed={mode === "flow"} onClick={() => setMode("flow")} title="The selected entity's workflow as a flow graph (double-click an entity)">Flow</button>
          <button className={mode === "thread" ? "on" : ""} aria-pressed={mode === "thread"} onClick={() => setMode("thread")} title="What the selected object depends on and what it affects">Follow the thread</button>
        </div>
        {mode === "overview" && <div className="mapchips">
          {kinds.map(([k, name]) => (
            <button key={k} className={`chip w-${k} ${shown.has(k) ? "on" : ""}`} aria-pressed={shown.has(k)} onClick={() => toggle(k)} title={`Show ${name.toLowerCase()}`}>
              <span className="swatch" />
              {name}
            </button>
          ))}
        </div>}
        {(() => {
          const hint = mode === "thread" ? "Arrows run the way cause runs and read as sentences · choose any box to follow from there · Back returns" : mode === "overview" ? "Arrows run from sender to receiver · dashed means “one of these”, worked out from the world · double-click a workflow for its flow" : "Control wires run in the order steps happen · coloured wires carry values · select a unit, then + adds after it · click an input to type · drag a value output onto an input";
          return <span className="r muted hint" title={hint}>{hint}</span>;
        })()}
      </div>
      {mode === "thread" ? (
        center ? (
          <ThreadView state={state} schema={schema} rows={rows} wires={all} center={center} onPick={onPick} />
        ) : (
          <div className="mapempty">Select anything (a thing, a passage, a beat, a flag in Story) to see what it depends on and what it affects.</div>
        )
      ) : (
      <div className="logicsplit">
        <div className="graph" onPointerDown={(e) => e.target === e.currentTarget && onClear()}>
          {mode === "flow" ? (
            focus && rows.get(focus) && get(rows.get(focus)!.entity, "workflow") ? (
              <FlowView row={rows.get(focus)!} onSelect={(id) => rows.has(id) && onSelect(id)} onChange={onChange && ((m) => onChange(focus, m))} />
            ) : (
              <div className="mapempty">Select an entity with a workflow to see its flow graph.</div>
            )
          ) : nodes.length === 0 ? (
            <div className="mapempty">Nothing in this world sends events or has a workflow yet.</div>
          ) : (
            <svg width={width} height={height} onPointerDown={(e) => e.target === e.currentTarget && onClear()}>
              <defs>
                {[...kinds, ["member", ""] as [WireKind, string]].map(([k]) => (
                  <marker key={k} id={`ah-${k}`} viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto">
                    <path d="M0 0 10 5 0 10z" className={`ah w-${k}`} />
                  </marker>
                ))}
              </defs>
              {drawn.map((w, i) => {
                const a = pos.get(w.from);
                const b = pos.get(w.to);
                if (!a || !b) return null;
                const sx = a.x + NW;
                const sy = a.y + NH / 2;
                const ex = b.x;
                const ey = b.y + NH / 2;
                // Back or same-column arrows loop out to the right.
                const back = ex <= sx;
                const d = back
                  ? `M${sx} ${sy}C${sx + 70} ${sy} ${b.x + NW + 70} ${ey} ${b.x + NW} ${ey}`
                  : `M${sx} ${sy}C${sx + (ex - sx) / 2} ${sy} ${ex - (ex - sx) / 2} ${ey} ${ex} ${ey}`;
                // The label sits at the end where arrows haven't gathered:
                // near the sender, or near the receiver when one sender
                // fans out.
                const fanOut = drawn.filter((o) => o.from === w.from).length;
                const fanIn = drawn.filter((o) => o.to === w.to).length;
                const t = back ? 0.5 : fanOut > fanIn ? 0.8 : 0.22;
                const bez = (p0: number, p1: number, p2: number, p3: number) => (1 - t) ** 3 * p0 + 3 * (1 - t) ** 2 * t * p1 + 3 * (1 - t) * t * t * p2 + t ** 3 * p3;
                const mx = back ? Math.max(sx, b.x + NW) + 52 : bez(sx, sx + (ex - sx) / 2, ex - (ex - sx) / 2, ex);
                const my = back ? (sy + ey) / 2 : bez(sy, sy, ey, ey);
                const text = w.events.join(", ");
                const half = text.length * 3.4 + 7;
                // Keep the label clear of both boxes.
                const lx = back ? mx : Math.max(sx + half + 6, Math.min(mx, ex - half - 8));
                return (
                  <g key={i} className={`wire w-${w.kind} ${w.maybe ? "maybe" : ""} ${lit(w) ? "" : "dim"}`}>
                    <title>{`${w.from === ENGINE ? "The engine" : nodeName(rows, w.from)} → ${nodeName(rows, w.to)}: ${text}${w.args.length ? ` (${w.args.join(", ")})` : ""} · ${w.where}${w.maybe ? " · one of several" : ""}`}</title>
                    <path d={d} markerEnd={back ? undefined : `url(#ah-${w.kind})`} />
                    {(w.kind === "send" || w.kind === "engine") && text && lit(w) && (
                      <g transform={`translate(${lx} ${my})`}>
                        <rect x={-half} y={-8} width={half * 2} height={16} rx={5} />
                        <text y={4}>{text}</text>
                      </g>
                    )}
                  </g>
                );
              })}
              {nodes.map((id) => {
                const p = pos.get(id)!;
                if (isQuery(id)) {
                  const [owner, q] = id.split("#");
                  const found = members(id).map((m) => nodeName(rows, m));
                  const rule = queryRule(rows.get(owner)!, q);
                  return (
                    <g key={id} className={`lnode query ${selected.includes(owner) ? "sel" : ""}`} transform={`translate(${p.x} ${p.y - (QH - NH) / 2})`} data-id={id}
                      role="button" tabIndex={0} aria-label={`Query ${q} of ${nodeName(rows, owner)}, ${found.length ? `now: ${found.join(", ")}` : "finds nothing now"}`}
                      onPointerDown={(e) => { e.stopPropagation(); onSelect(owner); }}
                      onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onSelect(owner); } }}>
                      <title>{`Query ${q} of ${nodeName(rows, owner)}, run at each press against the entities as they are then: ${rule}. In the world file it finds ${found.length ? found.join(", ") : "nothing"}.`}</title>
                      <rect width={NW} height={QH} rx={10} />
                      <foreignObject x={10} y={9} width={18} height={18}><Icon name="search" /></foreignObject>
                      <text x={32} y={17} className="lname">{clip(q, 20)}</text>
                      <text x={32} y={31} className="lsub">{clip(rule.split(" · ").slice(1).join(" · ") || rule, 26)}</text>
                      <text x={10} y={46} className="lsub">{found.length ? `now: ${clip(found.join(", "), 27)}` : "finds nothing now"}</text>
                    </g>
                  );
                }
                const r = rows.get(id);
                const hasFlow = !!get(r?.entity, "workflow");
                return (
                  <g key={id} className={`lnode ${selected.includes(id) ? "sel" : ""} ${id === ENGINE ? "engine" : ""} ${hasFlow ? "flow" : ""}`} transform={`translate(${p.x} ${p.y})`} data-id={id}
                    role={id === ENGINE ? undefined : "button"} tabIndex={id === ENGINE ? undefined : 0} aria-label={id === ENGINE ? undefined : `${nodeName(rows, id)}, ${hasFlow ? `${summaryOf(r!) ? `${summaryOf(r!)} ` : ""}workflow · ${handlers(r!).length} handler${handlers(r!).length === 1 ? "" : "s"}` : id}`}
                    onPointerDown={(e) => {
                      e.stopPropagation();
                      if (id !== ENGINE) onSelect(id, e.shiftKey || e.ctrlKey || e.metaKey ? "toggle" : "only");
                    }}
                    onDoubleClick={() => { if (hasFlow) { onSelect(id); setMode("flow"); } }}
                    onKeyDown={(e) => {
                      if (id === ENGINE || (e.key !== "Enter" && e.key !== " ")) return;
                      e.preventDefault();
                      onSelect(id, e.shiftKey || e.ctrlKey || e.metaKey ? "toggle" : "only");
                    }}>
                    <title>{id === ENGINE ? "The engine raises docked and undocked when a room arrives at or leaves a dock" : `${nodeName(rows, id)} · ${id}${hasFlow ? " · has a workflow" : ""}`}</title>
                    <rect width={NW} height={NH} rx={8} />
                    <foreignObject x={8} y={10} width={18} height={18}>
                      <Icon name={id === ENGINE ? "rule" : r ? iconOf(r, schema) : "box"} />
                    </foreignObject>
                    <text x={30} y={17} className="lname">{clip(id === ENGINE ? "Engine" : nodeName(rows, id), 21)}</text>
                    <text x={30} y={30} className="lsub">{id === ENGINE ? "docked, undocked" : clip(hasFlow ? summaryOf(r!) || `workflow · ${handlers(r!).length} handler${handlers(r!).length === 1 ? "" : "s"}` : id, 30)}</text>
                  </g>
                );
              })}
            </svg>
          )}
        </div>
        <div className="behaviour">
          {focus && rows.get(focus) ? <Behaviour row={rows.get(focus)!} state={known} rows={rows} wires={all} onSelect={onSelect} /> : <div className="empty">Select an entity in the graph, or anywhere else, to read what it does.</div>}
        </div>
      </div>
      )}
    </div>
  );
}

/** What one entity does, written out, with what reaches it from elsewhere. */
function Behaviour({ row, state, rows, wires, onSelect }: { row: EntityRow; state: State; rows: Map<string, EntityRow>; wires: Wire[]; onSelect: (id: string) => void }) {
  const flow = get(row.entity, "workflow") as Json | undefined;
  // What reaches it, listing each source a listening query finds.
  const incoming = [
    ...wires.filter((w) => w.to === row.id && w.kind === "engine"),
    ...wires.filter((w) => w.to === row.id && w.kind === "send" && !isQuery(w.from)),
    ...wires.filter((w) => w.kind === "member" && w.to.split("#")[0] === row.id).map((w) => ({ ...w, event: w.where.replace(/^on /, ""), args: [...w.args, `found by ${w.to.split("#")[1]} now`] })),
  ];
  const outgoing = [
    ...wires.filter((w) => w.from === row.id && w.kind === "send"),
    ...wires.filter((w) => w.from === row.id && w.kind === "member").map((w) => ({ ...w, to: w.to.split("#")[0], event: w.where.replace(/^on /, "") })),
  ];
  const sends = actionSends(row, rows);
  const overlap = String(flow?.overlap ?? "OVERLAP_DROP");
  const queries = (flow?.queries as Json[] | undefined) ?? [];
  const activities = (flow?.activities as Json[] | undefined) ?? [];
  const name = (id: string) => (id === ENGINE ? "The engine" : nodeName(rows, id));
  return (
    <div className="bview">
      <div className="bhead">
        <b>{nodeName(rows, row.id)}</b> <span className="mono muted">{row.id}</span>
      </div>
      {flow && (summaryOf(row) ? <p className="bsummary">{summaryOf(row)}</p> : <p className="bsummary none">No summary yet. Say what this does in a sentence in its workflow's summary, so it reads here and on the graph.</p>)}
      {incoming.length > 0 && (
        <section>
          <h4>Receives</h4>
          {incoming.map((w, i) => (
            <div key={i} className="bline">
              <code>{w.event}</code> from <Ref id={w.from} name={name(w.from)} onSelect={onSelect} />
              {w.args.length > 0 && <span className="muted"> · {w.args.join(", ")}</span>}
              {w.maybe && <span className="muted"> · maybe</span>}
            </div>
          ))}
        </section>
      )}
      {get(row.entity, "button") !== undefined && (
        <section>
          <h4>Button</h4>
          <div className="bline">Pressing it raises <code>pressed</code> with value = {String(get(row.entity, "button", "value") ?? "")} at every handler listening to it{outgoing.length ? "" : ". Nothing listens yet"}.</div>
        </section>
      )}
      {get(row.entity, "state_machine") !== undefined && <MachineSection machine={get(row.entity, "state_machine") as Json} />}
      {sends.length > 0 && (
        <section>
          <h4>Actions</h4>
          <Lines lines={sends} rows={rows} onSelect={onSelect} />
        </section>
      )}
      {flow ? (
        <>
          <section>
            <h4>Workflow</h4>
            <div className="bline muted">{overlap === "OVERLAP_QUEUE" ? "While a run is under way, other events wait their turn." : "While a run is under way, other events are ignored."} Engine events are always handled at once.</div>
            {handlers(row).map((h, i) => {
              const cs = h.conditions.map((c) => condition(c, rows));
              const q = get(h.from, "query", "query");
              const from = h.from ? (q ? ` from what ${q} finds` : ` from ${nodeName(rows, String(get(h.from, "entity") ?? ""))}`) : "";
              return (
                <div key={i} className="bblock">
                  <Lines lines={[{ depth: 0, text: `When ${h.event} arrives${from}${cs.length ? `, if ${cs.map((c) => c.text).join(" and ")}` : ""}:`, ids: cs.flatMap((c) => c.ids) }, ...describe(h.run, rows, 1)]} rows={rows} onSelect={onSelect} />
                </div>
              );
            })}
          </section>
          {activities.length > 0 && (
            <section>
              <h4>Activities</h4>
              {activities.map((a, i) => (
                <div key={i} className="bblock">
                  <Lines lines={[{ depth: 0, text: `${a.name}${(a.params as string[] | undefined)?.length ? ` ($${(a.params as string[]).join(", $")})` : ""}:`, ids: [] }, ...describe(a.run as Json, rows, 1)]} rows={rows} onSelect={onSelect} />
                </div>
              ))}
            </section>
          )}
          {queries.length > 0 && (
            <section>
              <h4>Queries</h4>
              {queries.map((q, i) => {
                const found = runQuery(state, row, String(q.name ?? ""));
                const where = ((q.where as Json[] | undefined) ?? []).map((m) => `${m.field} ${m.not ? "!=" : "="} ${m.equals}`);
                return (
                  <div key={i} className="bblock">
                    <div className="bline">
                      <b>{String(q.name)}</b>
                      {(q.params as string[] | undefined)?.length ? <span className="muted"> (${(q.params as string[]).join(", $")})</span> : null}: entities with {((q.with as string[] | undefined) ?? []).join(" and ") || "anything"}
                      {where.length > 0 && <> where {where.join(" and ")}</>}
                      {q.select ? <>, giving their {String(q.select)}</> : null}
                    </div>
                    <div className="bline d1 muted">
                      Can find:{" "}
                      {found.length ? found.map((id, j) => (
                        <span key={id}>{j > 0 && ", "}<Ref id={id} name={name(id)} onSelect={onSelect} /></span>
                      )) : "nothing yet"}
                    </div>
                  </div>
                );
              })}
            </section>
          )}
        </>
      ) : (
        sends.length === 0 && incoming.length === 0 && outgoing.length === 0 && <div className="muted">No workflow. Add one in the Inspector to give this entity behaviour.</div>
      )}
      {outgoing.length > 0 && (
        <section>
          <h4>Sends to</h4>
          {[...new Set(outgoing.map((w) => w.to))].map((id) => (
            <div key={id} className="bline">
              <Ref id={id} name={name(id)} onSelect={onSelect} />: {[...new Set(outgoing.filter((w) => w.to === id).map((w) => w.event))].map((e) => <code key={e}>{e}</code>)}
            </div>
          ))}
        </section>
      )}
    </div>
  );
}

function Lines({ lines, rows, onSelect }: { lines: Line[]; rows: Map<string, EntityRow>; onSelect: (id: string) => void }) {
  return (
    <>
      {lines.map((l, i) => (
        <div key={i} className={`bline d${Math.min(l.depth, 6)}`}>
          {l.text}
          {l.ids.filter((id) => rows.has(id)).length > 0 && (
            <span className="refs">
              {[...new Set(l.ids)].filter((id) => rows.has(id)).map((id) => (
                <button key={id} className="ref" onClick={() => onSelect(id)} title={`Inspect ${id}`}><Icon name="eye" /></button>
              ))}
            </span>
          )}
        </div>
      ))}
    </>
  );
}

function Ref({ id, name, onSelect }: { id: string; name: string; onSelect: (id: string) => void }) {
  if (id.startsWith("@")) return <b>{name}</b>;
  return <button className="link" onClick={() => onSelect(id)}>{name}</button>;
}

/** A short name for a node: an unnamed exit is its room and direction,
 * such as `Hallway, west`. */
/** A workflow's summary, as its author wrote it. */
export function summaryOf(row: EntityRow): string {
  return String(get(row.entity, "workflow", "summary", "value") ?? "").trim();
}

export function nodeName(rows: Map<string, EntityRow>, id: string): string {
  const r = rows.get(id);
  if (!r) return id;
  const named = get(r.entity, "name", "value");
  if (r.components.includes("exit") && !(typeof named === "string" && named.trim())) {
    const from = rows.get(String(get(r.entity, "exit", "from") ?? ""));
    const dir = String(get(r.entity, "exit", "direction") ?? "");
    if (from) return `${label(from)}, ${dir}`;
  }
  return label(r, rows);
}

function clip(s: string, n: number) {
  return s.length > n ? s.slice(0, n - 1) + "…" : s;
}

/** A state machine's states, with their values, and its transitions. It
 * keeps the state and raises `changed`; handlers decide what that means. */
function MachineSection({ machine }: { machine: Json }) {
  const states = (machine.states as Json[] | undefined) ?? [];
  const transitions = (machine.transitions as Json[] | undefined) ?? [];
  return (
    <section>
      <h4>State machine</h4>
      {states.map((s, i) => {
        const values = ((s.values as Json[] | undefined) ?? []).map((v) => `${String(v.name)} = ${String(v.value)}`);
        return (
          <div key={i} className="bline">
            <code>{String(s.id ?? "")}</code>{i === 0 && <span className="muted"> · starts here</span>}
            {values.length > 0 && <span className="muted"> · {values.join(", ")}</span>}
          </div>
        );
      })}
      {transitions.map((t, i) => {
        const from = (t.from as string[] | undefined) ?? [];
        return (
          <div key={`t${i}`} className="bline">
            <code>{String(t.name ?? "")}</code>: {from.length ? from.join(", ") : "any state"} → {String(t.to ?? "")}
            {((t.conditions as unknown[] | undefined) ?? []).length > 0 && <span className="muted"> · if its conditions hold</span>}
          </div>
        );
      })}
      <div className="bline muted">Sending it a transition's event, or <code>become</code> with a state, changes its state and raises <code>changed</code>.</div>
    </section>
  );
}
