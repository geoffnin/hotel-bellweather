// Follow the thread: the selected object in the middle, what it depends on
// to the left and what it affects to the right, a few steps out each way.
// Every arrow runs the way cause runs and reads as a sentence ("reception
// bell sets door revealed"); beside the graph the same routes are written
// out. Choosing any object makes it the middle, and Back returns.
import { Fragment, useMemo, useState, type ReactNode } from "react";
import type { EntityRow, Schema, State } from "./api";
import { Icon } from "./icons";
import { refIcon } from "./Links";
import { refKind, refName } from "./relations";
import { beatLabel, readBeats } from "./beatsmodel";
import { causes, routes, trace, type Cause, type Strand } from "./threadmodel";
import type { Wire } from "./logicmodel";
import { nodeName } from "./Logic";

const CW = 330;
const NW = 206;
const NH = 42;
const RH = 54;
const PAD = 24;
const WIDE = 6;

interface Placed {
  ref: string;
  x: number;
  y: number;
  side: "up" | "down" | "mid";
  cause?: Cause;
  parent?: string;
  /** A "+N more" stand-in for the children of parent left out. */
  more?: number;
}

export function ThreadView({ state, schema, rows, wires, center, onPick }: { state: State; schema: Schema; rows: Map<string, EntityRow>; wires: Wire[]; center: string; onPick: (ref: string) => void }) {
  const [depth, setDepth] = useState(3);
  // Nodes whose cut list of children was opened, for this center.
  const [open, setOpen] = useState<{ center: string; refs: Set<string> }>({ center, refs: new Set() });
  const opened = open.center === center ? open.refs : new Set<string>();
  const all = useMemo(() => causes(state.links ?? [], wires), [state.links, wires]);
  const beats = useMemo(() => readBeats(state.entities).all, [state.entities]);
  const up = useMemo(() => trace(all, center, false, depth, WIDE, opened), [all, center, depth, opened]);
  const down = useMemo(() => trace(all, center, true, depth, WIDE, opened), [all, center, depth, opened]);

  const name = (ref: string) => {
    const b = beats.get(ref);
    if (b) return beatLabel(b);
    const k = refKind(ref, rows);
    // A file is often named for the one who speaks it: say which is which.
    if (k === "file") return `the ${refName(ref, rows)} dialogue`;
    return k === "entity" ? nodeName(rows, ref) : refName(ref, rows);
  };
  const kindWord = (ref: string) => {
    if (beats.has(ref)) return "beat";
    const k = refKind(ref, rows);
    if (k === "file") return "dialogue";
    if (k === "fact") return ref.startsWith("flag:") ? "flag" : ref.startsWith("item:") ? "carrying" : "state";
    const r = rows.get(ref);
    return r?.template || r?.components[0] || "";
  };

  const placed = useMemo(() => layout(center, up, down, depth), [center, up, down, depth]);
  const at = new Map(placed.filter((p) => !p.more).map((p) => [p.ref, p]));
  const width = Math.max(...placed.map((p) => p.x + NW), NW) + PAD;
  const height = Math.max(...placed.map((p) => p.y + NH), NH) + PAD;
  const more = (parent: string) => setOpen({ center, refs: new Set([...opened, parent]) });

  return (
    <div className="threadws">
      <div className="threadgraph">
        <div className="threadbar">
          <span>← Depends on</span>
          <label className="steps">
            Steps out
            <select value={depth} onChange={(e) => setDepth(Number(e.target.value))} aria-label="How many steps out to follow">
              {[1, 2, 3, 4, 5].map((n) => <option key={n} value={n}>{n}</option>)}
            </select>
          </label>
          <span className="grow" />
          <span>Affects →</span>
        </div>
        <svg width={width} height={height} role="group" aria-label={`What ${name(center)} depends on and affects`}>
          <defs>
            <marker id="ah-thread" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto">
              <path d="M0 0 10 5 0 10z" className="ah thread" />
            </marker>
          </defs>
          {placed.map((p) => {
            const parent = p.parent !== undefined ? at.get(p.parent) : undefined;
            if (!parent) return null;
            // Arrows run the way cause runs: into the parent on the left,
            // out of it on the right.
            const [a, b] = p.side === "up" ? [p, parent] : [parent, p];
            const sx = a.x + NW;
            const sy = a.y + NH / 2;
            const ex = b.x;
            const ey = b.y + NH / 2;
            const d = `M${sx} ${sy}C${sx + (ex - sx) / 2} ${sy} ${ex - (ex - sx) / 2} ${ey} ${ex} ${ey}`;
            const words = p.more ? "" : p.cause!.verb;
            const shown = clip(words, 21);
            const half = shown.length * 3.15 + 7;
            // The label sits at the end that fans out, clear of its box.
            const lx = p.side === "up" ? sx + half + 8 : ex - half - 10;
            const ly = p.side === "up" ? sy : ey;
            return (
              <g key={`e${p.side}${p.ref}${p.more ?? ""}`} className={`wire thread ${p.more ? "maybe" : ""}`}>
                {!p.more && <title>{`${name(a.ref)} ${p.cause!.verb} ${name(b.ref)}${p.cause!.via ? `, through ${name(p.cause!.via)}` : ""}`}</title>}
                <path d={d} markerEnd={p.more ? undefined : "url(#ah-thread)"} />
                {shown && (
                  <g transform={`translate(${lx} ${ly})`}>
                    <rect x={-half} y={-8} width={half * 2} height={16} rx={5} />
                    <text y={4}>{shown}</text>
                  </g>
                )}
              </g>
            );
          })}
          {placed.map((p) => {
            if (p.more) {
              return (
                <g key={`more${p.side}${p.parent}`} className="lnode morenode" transform={`translate(${p.x} ${p.y + 6})`} role="button" tabIndex={0}
                  aria-label={`Show ${p.more} more`} onClick={() => more(p.parent!)} onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); more(p.parent!); } }}>
                  <rect width={NW} height={NH - 12} rx={8} />
                  <text x={NW / 2} y={20} className="lsub" textAnchor="middle">{p.more} more</text>
                </g>
              );
            }
            const mid = p.side === "mid";
            const via = p.cause?.via;
            const sub = mid ? kindWord(p.ref) : via ? `through ${name(via)}` : kindWord(p.ref);
            const pick = () => { if (!mid) onPick(p.ref); };
            return (
              <g key={`n${p.side}${p.ref}`} className={`lnode tnode ${mid ? "sel" : ""} ${beats.has(p.ref) ? "beatnode" : ""} ${refKind(p.ref, rows) === "fact" ? "factnode" : ""}`} transform={`translate(${p.x} ${p.y})`}
                role={mid ? undefined : "button"} tabIndex={mid ? undefined : 0} aria-label={mid ? undefined : `${name(p.ref)}, ${p.side === "up" ? `${p.cause!.verb} ${name(p.parent!)}` : `${p.cause!.back} ${name(p.parent!)}`}`}
                onClick={pick} onKeyDown={(e) => { if (!mid && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); pick(); } }}>
                <title>{`${name(p.ref)}${mid ? "" : " · follow from here"}`}</title>
                <rect width={NW} height={NH} rx={8} />
                <foreignObject x={8} y={11} width={18} height={18}>
                  <Icon name={beats.has(p.ref) ? "timeline" : refIcon(p.ref, rows, schema)} />
                </foreignObject>
                <text x={30} y={18} className="lname">{clip(name(p.ref), 25)}</text>
                <text x={30} y={32} className="lsub">{clip(sub, 31)}</text>
              </g>
            );
          })}
        </svg>
        {up.length < 2 && down.length < 2 && <p className="threadnone muted">Nothing in the world acts on {name(center)}, and it acts on nothing. It may still be placed somewhere, or named in a line: see its Links.</p>}
      </div>
      <div className="behaviour threadtext">
        <h3 className="bhead">Follow the thread from <b>{name(center)}</b></h3>
        <Sentences title="What it affects" empty="Nothing that it does changes anything else." center={center} strands={down} name={name} onPick={onPick} down />
        <Sentences title="What it depends on" empty="Nothing else acts on it." center={center} strands={up} name={name} onPick={onPick} />
      </div>
    </div>
  );
}

function Sentences({ title, empty, center, strands, name, onPick, down }: { title: string; empty: string; center: string; strands: Strand[]; name: (ref: string) => string; onPick: (ref: string) => void; down?: boolean }) {
  const ways = routes(strands);
  const obj = (ref: string): ReactNode => (ref === center ? <b>{name(ref)}</b> : <button className="link" onClick={() => onPick(ref)}>{name(ref)}</button>);
  return (
    <section>
      <h4>{title}</h4>
      {ways.length === 0 ? (
        <p className="muted">{empty}</p>
      ) : (
        <ul className="thread">
          {ways.map((route) => (
            <li key={route.map((s) => s.ref).join(">")}>
              {obj(center)}
              {route.map((s, i) => (
                <Fragment key={s.ref}>
                  {i ? ", which " : " "}
                  {down ? s.cause!.verb : s.cause!.back} {obj(s.ref)}
                  {s.cause!.via && <span className="muted"> (through {name(s.cause!.via)})</span>}
                </Fragment>
              ))}
              .
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

/** Places the center in the middle column, what it depends on in columns
 * to its left and what it affects to its right, each side as a tidy tree
 * centred on the middle row. */
export function layout(center: string, up: Strand[], down: Strand[], depth: number): Placed[] {
  const upDepth = Math.min(depth, Math.max(0, ...up.map((s) => s.depth)));
  const midX = PAD + upDepth * CW;
  const side = (strands: Strand[], dir: "up" | "down"): { nodes: Placed[]; rows: number } => {
    const kids = new Map<string, Strand[]>();
    for (const s of strands) if (s.depth > 0) kids.set(s.parent!, [...(kids.get(s.parent!) ?? []), s]);
    const out: Placed[] = [];
    let row = 0;
    const x = (d: number) => (dir === "up" ? midX - d * CW : midX + d * CW);
    // Returns the row a node sits on: a leaf takes the next row, a parent
    // sits midway along its children.
    const place = (ref: string, d: number, owner?: Strand): number => {
      const list = kids.get(ref) ?? [];
      const ys = list.map((k) => place(k.ref, d + 1, k));
      const cut = (d === 0 ? strands[0]?.more : owner?.more) ?? 0;
      if (cut) {
        ys.push(row);
        out.push({ ref: `+${ref}`, x: x(d + 1), y: row, side: dir, parent: ref, more: cut });
        row++;
      }
      const y = ys.length ? (ys[0] + ys[ys.length - 1]) / 2 : row++;
      if (owner) out.push({ ref, x: x(d), y, side: dir, cause: owner.cause, parent: owner.parent });
      return y;
    };
    const y = place(center, 0);
    return { nodes: out.map((n) => ({ ...n, y: n.y - y })), rows: row };
  };
  const u = side(up, "up");
  const dn = side(down, "down");
  // Rows are relative to the center's row; shift so nothing is above the top.
  const all = [...u.nodes, ...dn.nodes];
  const top = Math.min(0, ...all.map((n) => n.y));
  const toPx = (r: number) => PAD + (r - top) * RH;
  return [{ ref: center, x: midX, y: toPx(0), side: "mid" }, ...all.map((n) => ({ ...n, y: toPx(n.y) }))];
}

function clip(s: string, n: number) {
  return s.length > n ? s.slice(0, n - 1) + "…" : s;
}
