// The flow graph of one behaviour, drawn like Bolt's: units with ports on
// their sides, control wires in the order steps happen and value wires
// carrying arguments, worked-out values and query results. It edits the
// behaviour in place: + after a control output opens the unit finder,
// Delete removes the selected unit, clicking an input types a value, and
// dragging from a value output to an input wires it.
import { useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent } from "react";
import type { Entity, EntityRow, Json } from "./api";
import { flow, type Insert, type Port, type Unit } from "./flowmodel";
import { freshName, insertStep, removeStep, setInput, templates } from "./flowedit";
import { get } from "./model";

const UW = 196;
const HEAD = 24;
const SUB = 16;
const PR = 20;
const GX = 64;
const GY = 26;
const PAD = 20;

const clip = (s: string, n: number) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);

const height = (u: Unit) => HEAD + (u.sub ? SUB : 0) + Math.max(u.inputs.length, u.outputs.length, 1) * PR + 6;

type Mutate = (e: Entity) => Entity;

interface Editing {
  x: number;
  y: number;
  value: string;
  apply: (value: string) => Mutate;
  label: string;
}

export function FlowView({ row, onSelect, onChange }: { row: EntityRow; onSelect: (id: string) => void; onChange?: (mutate: Mutate) => void }) {
  const { units, wires } = useMemo(() => flow(row), [row]);
  const [chosen, setChosen] = useState<string | null>(null);
  const [editing, setEditing] = useState<Editing | null>(null);
  const [finder, setFinder] = useState<{ x: number; y: number; insert: Insert; query: string } | null>(null);
  const [drag, setDrag] = useState<{ from: Unit; port: Port; x1: number; y1: number; x2: number; y2: number } | null>(null);
  const svg = useRef<SVGSVGElement>(null);
  const editable = !!onChange;

  const layout = useMemo(() => {
    const rows = new Map<number, number>();
    for (const u of units) rows.set(u.row, Math.max(rows.get(u.row) ?? 0, height(u)));
    const top = new Map<number, number>();
    let y = PAD;
    for (const r of [...rows.keys()].sort((a, b) => a - b)) {
      top.set(r, y);
      y += rows.get(r)! + GY;
    }
    const at = new Map(units.map((u) => [u.id, { x: PAD + u.col * (UW + GX), y: top.get(u.row)! }]));
    const w = Math.max(0, ...units.map((u) => at.get(u.id)!.x + UW)) + PAD + 40;
    return { at, w, h: y + 200 };
  }, [units]);
  const byId = useMemo(() => new Map(units.map((u) => [u.id, u])), [units]);
  if (!units.length) return <div className="mapempty">This entity has no behaviour.</div>;

  const portY = (u: Unit, list: Port[], id: string) => {
    const i = list.findIndex((p) => p.id === id);
    return HEAD + (u.sub ? SUB : 0) + Math.max(0, i) * PR + PR / 2 + 2;
  };
  const point = (e: ReactPointerEvent) => {
    const r = svg.current!.getBoundingClientRect();
    return { x: e.clientX - r.left, y: e.clientY - r.top };
  };
  const change = (m: Mutate) => {
    onChange?.(m);
    setEditing(null);
    setFinder(null);
  };
  const remove = (u: Unit | undefined) => {
    if (!u?.step) return;
    const path = u.step;
    change((e) => removeStep(e, path));
    setChosen(null);
  };
  const wf = get(row.entity, "behaviour") as Json | undefined;
  const activities = ((wf?.activities as Json[] | undefined) ?? []).map((a) => String(a.name));
  const found = finder ? templates.filter((t) => `${t.name} ${t.hint}`.toLowerCase().includes(finder.query.toLowerCase())) : [];
  const add = (t: (typeof templates)[number]) => {
    if (!finder) return;
    const step = t.step({ activities, fresh: freshName(wf) });
    const ins = finder.insert;
    change((e) => insertStep(e, ins, step));
  };

  return (
    <div
      className="flowgraph"
      tabIndex={0}
      onKeyDown={(e) => {
        if (editing || finder) return;
        if ((e.key === "Delete" || e.key === "Backspace") && chosen) {
          e.preventDefault();
          remove(byId.get(chosen));
        }
      }}
    >
      {editable && (
        <div className="flowbar">
          <span>{chosen && byId.get(chosen)?.step ? `${byId.get(chosen)!.title} selected` : "Select a unit to add after it or delete it."}</span>
          <button disabled={!chosen || !byId.get(chosen)?.step} onClick={() => remove(byId.get(chosen!))} title="Delete the selected unit and everything inside it (Delete)">
            Delete unit
          </button>
        </div>
      )}
      <div className="flowcanvas">
        <svg
          ref={svg}
          width={layout.w}
          height={layout.h}
          onPointerDown={() => {
            setChosen(null);
            setEditing(null);
            setFinder(null);
          }}
          onPointerMove={(e) => drag && setDrag({ ...drag, ...((p) => ({ x2: p.x, y2: p.y }))(point(e)) })}
          onPointerUp={() => setDrag(null)}
        >
          {wires.map((w, i) => {
            const a = byId.get(w.from);
            const b = byId.get(w.to);
            if (!a || !b) return null;
            const pa = layout.at.get(a.id)!;
            const pb = layout.at.get(b.id)!;
            const sx = pa.x + UW;
            const sy = pa.y + portY(a, a.outputs, w.out);
            const ex = pb.x;
            const ey = pb.y + portY(b, b.inputs, w.in);
            const dx = Math.max(40, Math.abs(ex - sx) / 2);
            return <path key={i} className={`fwire t-${w.type}`} d={`M${sx} ${sy}C${sx + dx} ${sy} ${ex - dx} ${ey} ${ex} ${ey}`} />;
          })}
          {drag && <path className={`fwire t-${drag.port.type} dragging`} d={`M${drag.x1} ${drag.y1}C${drag.x1 + 60} ${drag.y1} ${drag.x2 - 60} ${drag.y2} ${drag.x2} ${drag.y2}`} />}
          {units.map((u) => {
            const p = layout.at.get(u.id)!;
            const h = height(u);
            const sel = chosen === u.id;
            return (
              <g
                key={u.id}
                className={`funit k-${u.kind} ${sel ? "sel" : ""}`}
                transform={`translate(${p.x} ${p.y})`}
                onPointerDown={(e) => {
                  e.stopPropagation();
                  setChosen(u.id);
                  setEditing(null);
                  setFinder(null);
                }}
              >
                <rect className="fbody" width={UW} height={h} rx={6} />
                <rect className="fhead" width={UW} height={HEAD} rx={6} />
                <rect className="fhead" y={HEAD - 6} width={UW} height={6} />
                <text x={10} y={16} className="ftitle">{clip(u.title, 26)}</text>
                {u.sub && <text x={10} y={HEAD + 12} className="fsub">{clip(u.sub, 32)}<title>{u.sub}</title></text>}
                {u.inputs.map((port) => {
                  const y = portY(u, u.inputs, port.id);
                  const ed = port.edit;
                  const open = (e: { stopPropagation(): void }) => {
                    if (!editable || !ed) return;
                    e.stopPropagation();
                    setChosen(u.id);
                    setFinder(null);
                    setEditing({ x: p.x + 8, y: p.y + y - 10, value: ed.raw, label: `${u.title}: ${port.name}`, apply: (v) => (en) => setInput(en, ed.path, ed.as, v) });
                  };
                  return (
                    <g
                      key={`i${port.id}`}
                      className={`fin ${ed && editable ? "editable" : ""} ${drag && ed && port.type !== "text" ? "droppable" : ""}`}
                      onPointerUp={(e) => {
                        if (!drag || !ed || port.type === "text" || !drag.port.arg) return;
                        e.stopPropagation();
                        const value = `$${drag.port.arg}`;
                        setDrag(null);
                        change((en) => setInput(en, ed.path, ed.as === "seconds" ? "seconds" : ed.as, value));
                      }}
                    >
                      <circle cx={0} cy={y} r={9} className="fhit" />
                      <Pin x={0} y={y} type={port.type} />
                      <text x={10} y={y + 4} className="fport" onPointerDown={open}>
                        {port.name}
                        {port.value !== undefined && (
                          <tspan
                            className={`fval ${refLike(port.value) ? "ref" : ""}`}
                            {...(() => {
                              // Typing a value, or following an entity it names, works
                              // from the keyboard too.
                              const act = (e: { stopPropagation(): void }) => {
                                if (editable && ed) return open(e);
                                if (!refLike(port.value!)) onSelect(port.value!);
                              };
                              const actionable = (editable && !!ed) || !refLike(port.value!);
                              return {
                                onPointerDown: act,
                                ...(actionable && {
                                  tabIndex: 0,
                                  role: "button",
                                  "aria-label": editable && ed ? `Edit ${port.name || "value"} of ${u.title}: ${port.value}` : `Select ${port.value}`,
                                  onKeyDown: (e: ReactKeyboardEvent) => {
                                    if (e.key === "Enter" || e.key === " ") {
                                      e.preventDefault();
                                      act(e);
                                    }
                                  },
                                }),
                              };
                            })()}
                          >
                            {port.name ? "  " : ""}
                            {clip(port.value, port.name ? 18 : 24)}
                          </tspan>
                        )}
                        {editable && ed && port.value === undefined && !wires.some((w) => w.to === u.id && w.in === port.id) && <tspan className="fval empty">{port.name ? "  " : ""}…</tspan>}
                      </text>
                    </g>
                  );
                })}
                {u.outputs.map((port) => {
                  const y = portY(u, u.outputs, port.id);
                  const wired = wires.some((w) => w.from === u.id && w.out === port.id);
                  return (
                    <g key={`o${port.id}`} className={port.faded && !wired ? "faded" : ""}>
                      <Pin x={UW} y={y} type={port.type} />
                      {/* Over the pin, so pressing the pin starts a drag. */}
                      {port.arg && editable && (
                        <circle
                          cx={UW}
                          cy={y}
                          r={9}
                          className="fhit grab"
                          onPointerDown={(e) => {
                            e.stopPropagation();
                            e.preventDefault();
                            const s = point(e);
                            setDrag({ from: u, port, x1: p.x + UW, y1: p.y + y, x2: s.x, y2: s.y });
                          }}
                        >
                          <title>Drag to an input to use {port.arg} there</title>
                        </circle>
                      )}
                      <text
                        x={UW - 10}
                        y={y + 4}
                        className="fport"
                        textAnchor="end"
                        onPointerDown={(e) => {
                          const path = port.rename;
                          if (!editable || !path) return;
                          e.stopPropagation();
                          setEditing({ x: p.x + UW - 150, y: p.y + y - 10, value: port.name, label: `Rename ${port.name} (uses of $${port.name} aren't renamed)`, apply: (v) => (en) => setInput(en, path, "plain", v) });
                        }}
                      >
                        {port.name}
                        {port.faded && !wired && <title>Nothing handles this, so the run stops here if it happens</title>}
                      </text>
                      {editable && sel && port.insert && (
                        <g
                          className="fadd"
                          transform={`translate(${UW + 16} ${y})`}
                          onPointerDown={(e) => {
                            e.stopPropagation();
                            setEditing(null);
                            setFinder({ x: p.x + UW + 28, y: p.y + y - 12, insert: port.insert!, query: "" });
                          }}
                        >
                          <circle r={8} />
                          <path d="M-4 0H4M0 -4V4" />
                          <title>Add a unit after {port.name || "this"}</title>
                        </g>
                      )}
                    </g>
                  );
                })}
              </g>
            );
          })}
        </svg>
        {editing && (
          <div className="flowedit" style={{ left: editing.x, top: editing.y }}>
            <label>{editing.label}</label>
            <input
              autoFocus
              defaultValue={editing.value}
              onKeyDown={(e) => {
                if (e.key === "Enter") change(editing.apply(e.currentTarget.value));
                if (e.key === "Escape") setEditing(null);
              }}
            />
            <small>Enter to set · $name for a value · self · Esc</small>
          </div>
        )}
        {finder && (
          <div className="flowfinder" style={{ left: finder.x, top: finder.y }}>
            <input
              autoFocus
              placeholder="Add a unit…"
              value={finder.query}
              onChange={(e) => setFinder({ ...finder, query: e.target.value })}
              onKeyDown={(e) => {
                if (e.key === "Enter" && found[0]) add(found[0]);
                if (e.key === "Escape") setFinder(null);
              }}
            />
            <ul>
              {found.map((t) => (
                <li key={t.name} onPointerDown={(e) => { e.preventDefault(); add(t); }}>
                  <b>{t.name}</b>
                  <span className="g">{t.group}</span>
                  <small>{t.hint}</small>
                </li>
              ))}
            </ul>
          </div>
        )}
      </div>
    </div>
  );
}

const refLike = (v: string) => v.startsWith("$") || v === "self" || /\s/.test(v) || /^[\d.]+$/.test(v) || v.startsWith("query ");

function Pin({ x, y, type }: { x: number; y: number; type: string }) {
  if (type === "control") return <path className="fpin t-control" d={`M${x - 5} ${y - 5}L${x + 4} ${y}L${x - 5} ${y + 5}z`} />;
  return <circle className={`fpin t-${type}`} cx={x} cy={y} r={4.5} />;
}
