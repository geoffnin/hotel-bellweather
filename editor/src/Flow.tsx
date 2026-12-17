// The flow graph of one workflow, drawn like Bolt's: units with ports on
// their sides, control wires in the order steps happen and value wires
// carrying arguments and query results. Read-only; edit in the Inspector.
import { useMemo } from "react";
import type { EntityRow } from "./api";
import { flow, type Port, type Unit } from "./flowmodel";

const UW = 196;
const HEAD = 24;
const SUB = 16;
const PR = 20;
const GX = 64;
const GY = 26;
const PAD = 20;

const clip = (s: string, n: number) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);

const height = (u: Unit) => HEAD + (u.sub ? SUB : 0) + Math.max(u.inputs.length, u.outputs.length, 1) * PR + 6;

export function FlowView({ row, onSelect }: { row: EntityRow; onSelect: (id: string) => void }) {
  const { units, wires } = useMemo(() => flow(row), [row]);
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
    const w = Math.max(0, ...units.map((u) => at.get(u.id)!.x + UW)) + PAD;
    return { at, w, h: y };
  }, [units]);
  const byId = useMemo(() => new Map(units.map((u) => [u.id, u])), [units]);
  if (!units.length) return <div className="mapempty">This entity has no workflow.</div>;

  const portY = (u: Unit, list: Port[], id: string) => {
    const i = list.findIndex((p) => p.id === id);
    return HEAD + (u.sub ? SUB : 0) + Math.max(0, i) * PR + PR / 2 + 2;
  };
  return (
    <div className="flowgraph">
      <svg width={layout.w} height={layout.h}>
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
        {units.map((u) => {
          const p = layout.at.get(u.id)!;
          const h = height(u);
          return (
            <g key={u.id} className={`funit k-${u.kind}`} transform={`translate(${p.x} ${p.y})`}>
              <rect className="fbody" width={UW} height={h} rx={6} />
              <rect className="fhead" width={UW} height={HEAD} rx={6} />
              <rect className="fhead" y={HEAD - 6} width={UW} height={6} />
              <text x={10} y={16} className="ftitle">{clip(u.title, 26)}</text>
              {u.sub && <text x={10} y={HEAD + 12} className="fsub">{clip(u.sub, 32)}<title>{u.sub}</title></text>}
              {u.inputs.map((port) => {
                const y = portY(u, u.inputs, port.id);
                return (
                  <g key={`i${port.id}`}>
                    <Pin x={0} y={y} type={port.type} />
                    <text x={10} y={y + 4} className="fport">
                      {port.name}
                      {port.value !== undefined && (
                        <tspan className={`fval ${refLike(port.value) ? "ref" : ""}`} onPointerDown={() => refLike(port.value!) || onSelect(port.value!)}>
                          {port.name ? "  " : ""}
                          {clip(port.value, port.name ? 18 : 24)}
                        </tspan>
                      )}
                    </text>
                  </g>
                );
              })}
              {u.outputs.map((port) => {
                const y = portY(u, u.outputs, port.id);
                return (
                  <g key={`o${port.id}`}>
                    <Pin x={UW} y={y} type={port.type} />
                    <text x={UW - 10} y={y + 4} className="fport" textAnchor="end">{port.name}</text>
                  </g>
                );
              })}
            </g>
          );
        })}
      </svg>
    </div>
  );
}

const refLike = (v: string) => v.startsWith("$") || v === "self" || /\s/.test(v) || /^[\d.]+$/.test(v);

function Pin({ x, y, type }: { x: number; y: number; type: string }) {
  if (type === "control") return <path className="fpin t-control" d={`M${x - 5} ${y - 5}L${x + 4} ${y}L${x - 5} ${y + 5}z`} />;
  return <circle className={`fpin t-${type}`} cx={x} cy={y} r={4.5} />;
}
