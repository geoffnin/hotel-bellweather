import { useEffect, useMemo, useRef, useState } from "react";
import type { Entity, EntityRow, NewEntityRequest, State } from "./api";
import { Icon } from "./icons";
import { get, label, slug } from "./model";
import { factName, roomOf, roomsTouching } from "./factsmodel";
import { gateText } from "./sheetmodel";
import { beatLabel, beatOfFact, beatRooms, readBeats } from "./beatsmodel";
import { causes } from "./threadmodel";
import { adjacent, busiest, chip, heading, key, links, mapOf, maps, moveCells, plotOf, withPlot, wordsUsed, type Cell, type Link, type MapDef } from "./mapmodel";

// Grid pitch and room box size, in map units (pixels at zoom 1).
const W = 220;
const H = 124;
const BW = 136;
const BH = 64;

interface View {
  x: number;
  y: number;
  zoom: number;
}

interface Drag {
  ids: string[];
  start: { x: number; y: number };
  dx: number;
  dy: number;
  moved: boolean;
}

export interface MapProps {
  state: State;
  selected: string[];
  onSelect: (id: string, how?: "only" | "toggle") => void;
  onClear: () => void;
  onChangeMany: (ids: string[], mutate: (e: Entity) => Entity) => void;
  onArrange: () => void;
  onCreate: (req: NewEntityRequest) => void;
  onError: (text: string) => void;
  /** The story fact whose rooms are ringed, or "". */
  lens: string;
  onLens: (fact: string) => void;
}

/** An exit being drawn from a room, or a thing being carried to another. */
interface Pull {
  kind: "exit" | "thing";
  id: string;
  at: { x: number; y: number };
  moved: boolean;
}

const center = (c: Cell) => ({ x: c.x * W, y: c.y * H });

export function MapView({ state, selected, onSelect, onClear, onChangeMany, onArrange, onCreate, onError, lens, onLens: setLens }: MapProps) {
  const all = useMemo(() => maps(state), [state]);
  const rows = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state]);
  // Open the map of the selected room, else the one with the most rooms.
  const [mapId, setMapId] = useState(() => {
    const m = mapFor(rows, selected[0] ?? "");
    return all.some((d) => d.id === m) ? m : busiest(all, state);
  });
  const current = all.find((m) => m.id === mapId) ?? all[0];
  // Docks are drawn like rooms: a slot that a moving room, such as an
  // elevator car, fills while it is there.
  const rooms = state.entities.filter((r) => (r.components.includes("room") || r.components.includes("dock")) && current && mapOf(r) === current.id);
  const placed = rooms.filter((r) => plotOf(r));
  const unplaced = rooms.filter((r) => !plotOf(r));
  const allLinks = useMemo(() => links(state), [state]);
  const world = state.entities.find((r) => r.components.includes("world"));
  const start = get(world?.entity, "spawn", "start");
  const entry = get(world?.entity, "spawn", "entry");

  // What the one selected thing acts on, and what acts on it, where both
  // ends are on this map: drawn as arrows between their rooms, so the
  // map shows what a lever or a bell does across the floor.
  const one = selected.length === 1 ? selected[0] : "";
  const allCauses = useMemo(() => causes(state.links ?? [], []), [state.links]);
  const thread = useMemo(() => {
    if (!one) return [];
    const here = new Set(placed.map((r) => r.id));
    const out: { from: string; to: string; words: string[]; exit?: string }[] = [];
    for (const c of allCauses) {
      if (c.from !== one && c.to !== one) continue;
      const a = roomOf(c.from, rows);
      const b = roomOf(c.to, rows);
      if (!here.has(a) || !here.has(b)) continue;
      const other = c.from === one ? c.to : c.from;
      const words = `${c.from === one ? c.verb : c.back} ${label(rows.get(other), rows) || other}`;
      const exit = rows.get(other)?.components.includes("exit") ? other : undefined;
      if (a === b && !exit) continue;
      const o = out.find((x) => x.from === a && x.to === b);
      if (o) {
        if (!o.words.includes(words)) o.words.push(words);
      } else out.push({ from: a, to: b, words: [words], exit });
    }
    return out;
  }, [one, allCauses, rows, placed]);
  const linkedExits = new Set(thread.map((t) => t.exit).filter(Boolean) as string[]);

  const box = useRef<HTMLDivElement>(null);
  const [view, setView] = useState<View>({ x: 0, y: 0, zoom: 1 });
  // Zoomed out, the map shows rooms by name only: exit labels, counts,
  // things and handles come back as you zoom in.
  const far = view.zoom < 0.85;
  const [drag, setDrag] = useState<Drag>();
  const [pull, setPull] = useState<Pull>();
  const pan = useRef<{ x: number; y: number; vx: number; vy: number; moved: boolean }>(undefined);

  const fit = () => {
    const el = box.current;
    if (!el) return;
    const cells = placed.map((r) => plotOf(r)!);
    if (!cells.length) return setView({ x: el.clientWidth / 2, y: el.clientHeight / 2, zoom: 1 });
    const xs = cells.map((c) => c.x * W);
    const ys = cells.map((c) => c.y * H);
    const [x0, x1, y0, y1] = [Math.min(...xs) - W / 2, Math.max(...xs) + W / 2, Math.min(...ys) - H / 2, Math.max(...ys) + H];
    const zoom = Math.max(0.3, Math.min(1.25, (el.clientWidth - 80) / (x1 - x0), (el.clientHeight - 80) / (y1 - y0)));
    setView({ zoom, x: el.clientWidth / 2 - ((x0 + x1) / 2) * zoom, y: el.clientHeight / 2 - ((y0 + y1) / 2) * zoom });
  };
  // Fit when the map changes; later edits keep the view where it is.
  useEffect(() => fit(), [current?.id]);

  // Follow what is selected elsewhere (a room, an exit, a thing) onto its map.
  // Only a new selection, or the selection moving to another map, moves
  // the map: an unrelated edit leaves a map the lens or the author chose.
  const firstSel = selected[0];
  const selMap = mapFor(rows, firstSel ?? "");
  const selMapKnown = !!selMap && all.some((d) => d.id === selMap);
  useEffect(() => {
    if (selMapKnown) setMapId(selMap);
  }, [firstSel, selMap, selMapKnown]);

  const toMap = (e: { clientX: number; clientY: number }) => {
    const r = box.current!.getBoundingClientRect();
    return { x: (e.clientX - r.left - view.x) / view.zoom, y: (e.clientY - r.top - view.y) / view.zoom };
  };

  const onWheel = (e: React.WheelEvent) => {
    const r = box.current!.getBoundingClientRect();
    const px = e.clientX - r.left;
    const py = e.clientY - r.top;
    const zoom = Math.max(0.3, Math.min(2, view.zoom * Math.exp(-e.deltaY * 0.0015)));
    setView({ zoom, x: px - ((px - view.x) * zoom) / view.zoom, y: py - ((py - view.y) * zoom) / view.zoom });
  };

  const downBackground = (e: React.PointerEvent) => {
    if (e.button !== 0 && e.button !== 1) return;
    (e.target as Element).setPointerCapture?.(e.pointerId);
    pan.current = { x: e.clientX, y: e.clientY, vx: view.x, vy: view.y, moved: false };
  };
  const downRoom = (e: React.PointerEvent, id: string) => {
    if (e.button !== 0) return;
    e.stopPropagation();
    (e.target as Element).setPointerCapture?.(e.pointerId);
    const toggle = e.shiftKey || e.ctrlKey || e.metaKey;
    // Dragging a selected room moves every selected room on this map.
    const ids = selected.includes(id) && !toggle ? selected.filter((s) => placed.some((r) => r.id === s)) : [id];
    setDrag({ ids, start: { x: e.clientX, y: e.clientY }, dx: 0, dy: 0, moved: false });
  };
  /** The placed room under a point of the map, if any. */
  const roomAt = (p: { x: number; y: number }) =>
    placed.find((r) => {
      const c = center(plotOf(r)!);
      return Math.abs(p.x - c.x) <= BW / 2 && Math.abs(p.y - c.y) <= BH / 2;
    });
  /** The room docked in dock, if a point of the map is on the car drawn
   * inside it (the box at 12..BW-12 across, 28..52 down). */
  const carAt = (dock: EntityRow, p: { x: number; y: number }) => {
    const c = center(plotOf(dock)!);
    const x = p.x - (c.x - BW / 2);
    const y = p.y - (c.y - BH / 2);
    if (x < 12 || x > BW - 12 || y < 28 || y > 52) return undefined;
    return state.entities.find((o) => o.components.includes("room") && get(o.entity, "location", "in") === dock.id);
  };
  const downPull = (e: React.PointerEvent, kind: Pull["kind"], id: string) => {
    if (e.button !== 0) return;
    e.stopPropagation();
    (e.target as Element).setPointerCapture?.(e.pointerId);
    setPull({ kind, id, at: toMap(e), moved: false });
  };
  const endPull = (e: React.PointerEvent) => {
    const p = pull!;
    setPull(undefined);
    if (!p.moved) return onSelect(p.id, e.shiftKey || e.ctrlKey || e.metaKey ? "toggle" : "only");
    const at = toMap(e);
    let target = roomAt(at);
    if (p.kind === "thing") {
      const from = get(rows.get(p.id)?.entity, "location", "in");
      // Dropped on the car drawn in a dock, it goes in the car.
      if (target?.components.includes("dock")) target = carAt(target, at) ?? target;
      if (!target || target.id === from) return;
      // A dock holds only a moving room, never things.
      if (target.components.includes("dock")) return onError(`${label(target)} is a dock: only a room such as an elevator car can be there. Drop it in a room, or on the car drawn in the dock.`);
      const to = target.id;
      onSelect(p.id);
      onChangeMany([p.id], (en) => ({ ...en, location: { ...((en.location as object) ?? {}), in: to } }));
      return;
    }
    const from = rows.get(p.id)!;
    if (!target || target.id === from.id) return;
    const { direction, back } = heading(plotOf(from)!, plotOf(target)!);
    if (wordsUsed(state, from.id).has(direction)) return onError(`${label(from)} already has a way ${direction}. Draw from another side, or add the exit in the Data workspace.`);
    if (wordsUsed(state, target.id).has(back)) return onError(`${label(target)} already has a way ${back}, which would be the way back.`);
    const id = slug(`${from.id}-${direction}`, new Set(state.entities.map((r) => r.id)));
    onCreate({ template: "exit", id, name: "", in: from.id, exit: { to: target.id, direction, back } });
  };
  const move = (e: React.PointerEvent) => {
    if (pull) {
      const at = toMap(e);
      setPull({ ...pull, at, moved: pull.moved || Math.hypot(at.x - pull.at.x, at.y - pull.at.y) > 4 / view.zoom });
      return;
    }
    if (pan.current) {
      const p = pan.current;
      const dx = e.clientX - p.x;
      const dy = e.clientY - p.y;
      if (Math.abs(dx) + Math.abs(dy) > 3) p.moved = true;
      setView((v) => ({ ...v, x: p.vx + dx, y: p.vy + dy }));
    } else if (drag) {
      const px = (e.clientX - drag.start.x) / view.zoom;
      const py = (e.clientY - drag.start.y) / view.zoom;
      const moved = drag.moved || Math.abs(px) + Math.abs(py) > 4;
      setDrag({ ...drag, moved, dx: Math.round(px / W), dy: Math.round(py / H) });
    }
  };
  const up = (e: React.PointerEvent) => {
    if (pull) return endPull(e);
    if (pan.current) {
      if (!pan.current.moved) onClear();
      pan.current = undefined;
      return;
    }
    if (!drag) return;
    setDrag(undefined);
    const id = drag.ids[0];
    if (!drag.moved) {
      onSelect(id, e.shiftKey || e.ctrlKey || e.metaKey ? "toggle" : "only");
      return;
    }
    if (!selected.includes(id)) onSelect(id);
    if (!drag.dx && !drag.dy) return;
    const { cells, blocked } = moveCells(state, current.id, drag.ids, drag.dx, drag.dy);
    if (blocked) return onError(`${label(rows.get(blocked))} is already on that cell.`);
    onChangeMany([...cells.keys()], (en) => withPlot(en, cells.get(en.id)!));
  };

  // Double-click an empty cell for a new room there.
  const newRoom = (e: React.MouseEvent) => {
    const p = toMap(e);
    if (roomAt(p)) return;
    const c = { x: Math.round(p.x / W), y: Math.round(p.y / H) };
    if (placed.some((r) => key(plotOf(r)!) === key(c))) return;
    const id = slug("room", new Set(state.entities.map((r) => r.id)));
    onCreate({ template: "room", id, name: "New room", in: current.id, plot: c });
  };

  // Rooms dragged in from the unplaced list.
  const drop = (e: React.DragEvent) => {
    const id = e.dataTransfer.getData("text/x-room");
    if (!id) return;
    e.preventDefault();
    const p = toMap(e);
    const c = { x: Math.round(p.x / W), y: Math.round(p.y / H) };
    const other = placed.find((r) => key(plotOf(r)!) === key(c));
    if (other) return onError(`${label(other)} is already on that cell.`);
    onSelect(id);
    onChangeMany([id], (en) => withPlot(en, c));
  };

  const cellOf = (r: EntityRow): Cell => {
    const p = plotOf(r)!;
    return drag?.moved && drag.ids.includes(r.id) ? { x: p.x + drag.dx, y: p.y + drag.dy } : p;
  };
  const blocked = drag?.moved && (drag.dx || drag.dy) ? moveCells(state, current?.id ?? "", drag.ids, drag.dx, drag.dy).blocked : undefined;
  const here = new Set(placed.map((r) => r.id));
  const contents = (id: string) => state.entities.filter((r) => !r.components.includes("room") && !r.components.includes("floor") && get(r.entity, "location", "in") === id);
  const things = (id: string) => contents(id).length;
  const exitsOf = (id: string) => allLinks.filter((l) => l.from === id || (l.to === id && l.back)).length;

  // Ways that leave this map, or reach a room not drawn here, show as marks.
  const marks = new Map<string, { l: Link; other: string; dir: string }[]>();
  for (const l of allLinks) {
    for (const [a, b, dir] of [[l.from, l.to, l.direction], [l.to, l.from, l.back]] as const) {
      if (!dir || !here.has(a) || here.has(b)) continue;
      marks.set(a, [...(marks.get(a) ?? []), { l, other: b, dir }]);
    }
  }
  const goTo = (id: string) => {
    const m = mapFor(rows, id);
    if (m && all.some((d) => d.id === m)) setMapId(m);
    onSelect(id);
  };

  const beats = useMemo(() => readBeats(state.entities), [state.entities]);
  // What gates a passage, in words, for its tooltip.
  const gates = (l: Link) =>
    [l.hidden && `hidden until ${gateText(l.hidden, rows, beats.all, l.exit.id)}`, l.locked && `locked until ${gateText(l.locked, rows, beats.all, l.exit.id)}`, l.intoDock && "locked while nothing is docked"].filter(Boolean).join("; ");
  // The lens is a beat's id or a fact id (which has a colon).
  const lensBeat = lens && !lens.includes(":") ? beats.all.get(lens) : undefined;
  const lensRooms = useMemo(() => (lensBeat ? beatRooms(lensBeat, state.facts, rows) : lens ? roomsTouching(lens, state.facts) : undefined), [lens, lensBeat, state.facts, rows]);
  const beatWord = lensBeat ? `beat ${lensBeat.number}` : "";
  // Short enough to sit inside a room's box.
  const lensText = (u: { sets: boolean; clears: boolean; reads: boolean } | undefined) =>
    lensBeat
      ? u?.sets ? `${beatWord} happens here` : u?.clears ? `${beatWord} is undone here` : `part of ${beatWord}`
      : [u?.sets && "set", u?.clears && "cleared", u?.reads && "needed"].filter(Boolean).join(", ").replace(/, ([^,]*)$/, " and $1") + " here";
  // A new lens opens the map of the first room it rings, unless this one
  // already shows one.
  useEffect(() => {
    const shown = (id: string) => here.has(id) || here.has((get(rows.get(id)?.entity, "location", "in") as string) ?? "");
    if (!lensRooms?.size || [...lensRooms.keys()].some(shown)) return;
    const first = [...lensRooms.keys()][0];
    const m = mapFor(rows, first) || mapFor(rows, (get(rows.get(first)?.entity, "location", "in") as string) ?? "");
    if (m && all.some((d) => d.id === m)) setMapId(m);
    // Only a new lens moves the map.
  }, [lens]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!current) return <div className="empty">This world has no zones yet. Add one in the Data workspace.</div>;

  return (
    <div className="area mapws">
      <div className="ahead">
        <MapPicker all={all} current={current} rows={rows} state={state} onPick={setMapId} />
        <label className="lens" title="Ring the rooms where a beat happens or something waits for it">
          <Icon name="timeline" />
          <select value={lens} onChange={(e) => setLens(e.target.value)} aria-label="Story lens">
            <option value="">No story lens</option>
            {beats.story.length > 0 && (
              <optgroup label="Beats">
                {beats.story.map((b) => <option key={b.id} value={b.id}>{beatLabel(b)}</option>)}
              </optgroup>
            )}
            <optgroup label="Other story facts">
              {state.facts.facts.filter((f) => f.id === lens || !beatOfFact(f.id, beats.all)).map((f) => <option key={f.id} value={f.id}>{factName(f, rows)}</option>)}
            </optgroup>
          </select>
        </label>
        <span className="r">
          <span className="muted hint" title="Double-click for a room · drag a room's + to another for an exit · drag dots to move things">Double-click for a room · drag a room's + to another for an exit · drag dots to move things</span>
          <button className="btn sm" onClick={fit} title="Fit the map in view"><Icon name="expand" />Fit</button>
        </span>
      </div>
      <div className="abody" ref={box} onWheel={onWheel} onDragOver={(e) => e.preventDefault()} onDrop={drop}>
        <svg className={`mapsvg ${pull?.moved ? "pulling" : ""} ${far ? "far" : ""}`} onPointerDown={downBackground} onPointerMove={move} onPointerUp={up} onDoubleClick={newRoom}>
          <defs>
            <pattern id="grid" width={W * view.zoom} height={H * view.zoom} patternUnits="userSpaceOnUse" x={view.x - (W / 2) * view.zoom} y={view.y - (H / 2) * view.zoom}>
              <circle cx={(W / 2) * view.zoom} cy={(H / 2) * view.zoom} r={1.3} className="griddot" />
            </pattern>
            <marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
              <path d="M0 0 10 5 0 10z" className="arrowhead" />
            </marker>
            <marker id="tharrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto">
              <path d="M0 0 10 5 0 10z" className="tharrowhead" />
            </marker>
          </defs>
          <rect width="100%" height="100%" fill="url(#grid)" />
          <g transform={`translate(${view.x} ${view.y}) scale(${view.zoom})`}>
            {allLinks.filter((l) => here.has(l.from) && here.has(l.to)).map((l) => (
              <ExitLine key={l.exit.id} l={l} why={gates(l)} a={cellOf(rows.get(l.from)!)} b={cellOf(rows.get(l.to)!)} others={placed.filter((r) => r.id !== l.from && r.id !== l.to).map(cellOf)} selected={selected.includes(l.exit.id)} linked={linkedExits.has(l.exit.id)} onSelect={(how) => onSelect(l.exit.id, how)} />
            ))}
            {thread.map((t) => {
              const a = center(plotOf(rows.get(t.from)!)!);
              const b = center(plotOf(rows.get(t.to)!)!);
              if (t.from === t.to) return null;
              const dx = b.x - a.x;
              const dy = b.y - a.y;
              const len = Math.hypot(dx, dy) || 1;
              // Leave and arrive at the boxes' edges, bowed to one side so
              // the arrow doesn't lie on an exit line.
              const k = Math.min((BW / 2 + 6) / Math.abs(dx || 1e-9), (BH / 2 + 6) / Math.abs(dy || 1e-9));
              const s0 = { x: a.x + dx * k, y: a.y + dy * k };
              const e0 = { x: b.x - dx * k, y: b.y - dy * k };
              const bow = Math.min(70, len * 0.25);
              const c = { x: (s0.x + e0.x) / 2 + (dy / len) * bow, y: (s0.y + e0.y) / 2 - (dx / len) * bow };
              const mid = { x: 0.25 * s0.x + 0.5 * c.x + 0.25 * e0.x, y: 0.25 * s0.y + 0.5 * c.y + 0.25 * e0.y };
              const text = t.words.length > 1 ? `${t.words[0]} +${t.words.length - 1}` : t.words[0];
              const tw = Math.min(text.length, 34) * (far ? 8.3 : 6.3) + 14;
              return (
                <g key={`thread${t.from}${t.to}`} className="mthread">
                  <title>{t.words.join("\n")}</title>
                  <path d={`M${s0.x} ${s0.y}Q${c.x} ${c.y} ${e0.x} ${e0.y}`} markerEnd="url(#tharrow)" />
                  <g transform={`translate(${mid.x} ${mid.y})`}>
                    <rect x={-tw / 2} y={far ? -12 : -10} width={tw} height={far ? 24 : 20} rx={far ? 12 : 10} />
                    <text y={4}>{clip(text, 34)}</text>
                  </g>
                </g>
              );
            })}
            {placed.map((r) => {
              const c = center(cellOf(r));
              const sel = selected.includes(r.id);
              const moving = drag?.moved && drag.ids.includes(r.id);
              const fill = get(r.entity, "plot", "fill") as string | undefined;
              const icons = (get(r.entity, "plot", "icons") as string[] | undefined) ?? [];
              const n = things(r.id);
              const ex = exitsOf(r.id);
              if (r.components.includes("dock")) {
                const docked = state.entities.filter((o) => o.components.includes("room") && get(o.entity, "location", "in") === r.id);
                return (
                  <g key={r.id} className={`mroom mdock ${sel ? "sel" : ""} ${moving ? "moving" : ""} ${moving && blocked ? "blocked" : ""} ${lensRooms && !docked.some((d) => lensRooms.has(d.id)) ? "lensoff" : ""}`} transform={`translate(${c.x - BW / 2} ${c.y - BH / 2})`} onPointerDown={(e) => downRoom(e, r.id)} data-id={r.id}>
                    {lensRooms && docked.some((d) => lensRooms.has(d.id)) && (
                      <>
                        <rect x={-5} y={-5} width={BW + 10} height={BH + 10} rx={13} className={`mlens ${docked.some((d) => lensRooms.get(d.id)?.sets) ? "sets" : docked.some((d) => lensRooms.get(d.id)?.clears) ? "clears" : "reads"}`} />
                        <text x={BW / 2} y={BH + 16} className="mlenstext">{docked.filter((d) => lensRooms.has(d.id)).map((d) => label(d)).join(", ")}: {lensText({ sets: docked.some((d) => lensRooms.get(d.id)?.sets), clears: docked.some((d) => lensRooms.get(d.id)?.clears), reads: docked.some((d) => lensRooms.get(d.id)?.reads) })}</text>
                      </>
                    )}
                    <title>{`${label(r)}: a dock. ${docked.length ? `${docked.map((d) => label(d)).join(", ")} is here at the start.` : "Empty at the start."} Exits into it lead to whatever room is docked.`}</title>
                    <rect width={BW} height={BH} rx={9} className="mbox" />
                    {far && <text x={BW / 2} y={BH / 2 + 6} className="mname big dim">{clip(label(r), 11)}</text>}
                    <text x={BW / 2} y={20} className="msub">{clip(label(r), 20)} · dock</text>
                    {docked.length ? docked.slice(0, 1).map((d) => (
                      <g key={d.id} className={selected.includes(d.id) ? "sel" : ""} onPointerDown={(e) => { e.stopPropagation(); onSelect(d.id, e.shiftKey || e.ctrlKey || e.metaKey ? "toggle" : "only"); }}>
                        <rect x={12} y={28} width={BW - 24} height={24} rx={6} className="mcar" />
                        <text x={BW / 2} y={44} className="mcartext">{clip(label(d), 18)}</text>
                      </g>
                    )) : <text x={BW / 2} y={44} className="msub">empty</text>}
                    {(marks.get(r.id) ?? []).map((m, i) => (
                      <g key={m.l.exit.id + m.dir} className="mmark" transform={`translate(0 ${-14 - i * 20})`} onPointerDown={(e) => { e.stopPropagation(); }} onClick={() => goTo(m.other)}>
                        <rect x={0} y={-9} width={markText(m.dir, rows.get(m.other)).length * 6.2 + 14} height={17} rx={8.5} />
                        <text x={7} y={4}>{markText(m.dir, rows.get(m.other))}</text>
                      </g>
                    ))}
                  </g>
                );
              }
              return (
                <g key={r.id} className={`mroom ${sel ? "sel" : ""} ${moving ? "moving" : ""} ${moving && blocked ? "blocked" : ""} ${lensRooms && !lensRooms.has(r.id) ? "lensoff" : ""}`} transform={`translate(${c.x - BW / 2} ${c.y - BH / 2})`} onPointerDown={(e) => downRoom(e, r.id)} data-id={r.id}>
                  {lensRooms?.has(r.id) && (
                    <>
                      <rect x={-5} y={-5} width={BW + 10} height={BH + 10} rx={13} className={`mlens ${lensRooms.get(r.id)!.sets ? "sets" : lensRooms.get(r.id)!.clears ? "clears" : "reads"}`} />
                    </>
                  )}
                  <rect width={BW} height={BH} rx={9} className="mbox" />
                  {fill && <rect x={9} y={10} width={9} height={9} rx={2} fill={fill} />}
                  {far ? <text x={BW / 2} y={BH / 2 + 6} className="mname big">{clip(label(r), 11)}<title>{label(r)}</title></text> : <text x={BW / 2} y={28} className="mname">{clip(label(r), 17)}</text>}
                  {lensRooms?.has(r.id) ? (
                    <text x={BW / 2} y={44} className="mlenstext">{clip(lensText(lensRooms.get(r.id)), 24)}<title>{lensText(lensRooms.get(r.id))}</title></text>
                  ) : (
                    <text x={BW / 2} y={44} className="msub">{ex} exit{ex === 1 ? "" : "s"}{n ? ` · ${n} thing${n === 1 ? "" : "s"}` : ""}</text>
                  )}
                  {icons.length > 0 && <text x={BW - 9} y={20} className="micons">{icons.slice(0, 3).join(" ")}</text>}
                  {contents(r.id).slice(0, 7).map((t, i) => (
                    <circle key={t.id} cx={BW / 2 - (Math.min(7, contents(r.id).length) - 1) * 7 + i * 14} cy={BH - 9} r={4.5}
                      className={`mthing t-${t.template} ${selected.includes(t.id) ? "sel" : ""} ${pull?.id === t.id && pull.moved ? "carried" : ""}`}
                      onPointerDown={(e) => downPull(e, "thing", t.id)}>
                      <title>{`${label(t)}: drag to another room to move it`}</title>
                    </circle>
                  ))}
                  <g className="handle" onPointerDown={(e) => downPull(e, "exit", r.id)}>
                    <title>Drag to another room to add an exit</title>
                    <circle cx={BW} cy={BH / 2} r={9} className="hhit" />
                    <circle cx={BW} cy={BH / 2} r={5.5} />
                    <path d={`M${BW - 3} ${BH / 2}h6M${BW} ${BH / 2 - 3}v6`} />
                  </g>
                  {(r.id === start || r.id === entry) && (
                    <text x={BW / 2} y={BH + 16} className="mspawn">{[r.id === start && "⚑ Start", r.id === entry && "◎ Entry"].filter(Boolean).join("  ")}</text>
                  )}
                  {(marks.get(r.id) ?? []).map((m, i) => (
                    <g key={m.l.exit.id + m.dir} className="mmark" transform={`translate(0 ${-14 - i * 20})`} onPointerDown={(e) => { e.stopPropagation(); }} onClick={() => goTo(m.other)}>
                      <title>{`${m.dir} to ${label(rows.get(m.other))}${gates(m.l) ? ` (${gates(m.l)})` : ""}: click to go there`}</title>
                      <rect x={0} y={-9} width={markText(m.dir, rows.get(m.other)).length * 6.2 + 14} height={17} rx={8.5} className={[m.l.hidden && "hidden", m.l.locked && "locked"].filter(Boolean).join(" ")} />
                      <text x={7} y={4}>{markText(m.dir, rows.get(m.other))}</text>
                    </g>
                  ))}
                </g>
              );
            })}
            {pull?.moved && (() => {
              const r = rows.get(pull.id);
              const home = pull.kind === "exit" ? r : rows.get(get(r?.entity, "location", "in") as string);
              const p = home && plotOf(home);
              if (!p) return null;
              const c = center(p);
              const over = roomAt(pull.at);
              return (
                <g className={`rubber ${pull.kind}`}>
                  {over && over.id !== home!.id && <rect x={center(plotOf(over)!).x - BW / 2 - 4} y={center(plotOf(over)!).y - BH / 2 - 4} width={BW + 8} height={BH + 8} rx={12} className="target" />}
                  {pull.kind === "exit" ? <line x1={c.x + BW / 2} y1={c.y} x2={pull.at.x} y2={pull.at.y} /> : <circle cx={pull.at.x} cy={pull.at.y} r={6} className={`mthing t-${r?.template}`} />}
                </g>
              );
            })()}
          </g>
        </svg>
        {placed.length === 0 && unplaced.length === 0 && <div className="mapempty">No rooms on this map yet. Make one in the Data workspace with its location set to {current.label}.</div>}
        {unplaced.length > 0 && (
          <div className="tray">
            <div className="trayhead">
              Unplaced · {unplaced.length}
              <button className="btn sm" onClick={onArrange} title="Place unplaced rooms from their exits, as one undo step">Arrange</button>
            </div>
            {unplaced.map((r) => (
              <div key={r.id} className={`trow ${selected.includes(r.id) ? "sel" : ""}`} draggable onDragStart={(e) => e.dataTransfer.setData("text/x-room", r.id)} onClick={() => onSelect(r.id)} title="Drag onto the map to place it">
                <Icon name="room" />{label(r)}
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

function ExitLine({ l, why, a, b, others, selected, linked, onSelect }: { l: Link; why: string; a: Cell; b: Cell; others: Cell[]; selected: boolean; linked: boolean; onSelect: (how: "only" | "toggle") => void }) {
  const p = center(a);
  const q = center(b);
  const dx = q.x - p.x;
  const dy = q.y - p.y;
  const len = Math.hypot(dx, dy) || 1;
  // Start and end on the boxes' edges, not their centers.
  const t = Math.min((BW / 2) / Math.abs(dx || 1e-9), (BH / 2) / Math.abs(dy || 1e-9));
  const s = { x: p.x + dx * t, y: p.y + dy * t };
  const e = { x: q.x - dx * t, y: q.y - dy * t };
  let d: string;
  let mid: { x: number; y: number };
  if (adjacent(a, b) || (a.x === b.x && a.y === b.y)) {
    d = `M${s.x} ${s.y}L${e.x} ${e.y}`;
    mid = { x: (s.x + e.x) / 2, y: (s.y + e.y) / 2 };
  } else {
    // Rooms that aren't neighbours, like a secret passage: a curve that
    // bows away from the rooms in between.
    // It bows whichever way and however far keeps it off other rooms, and
    // its label sits where it is farthest from any room.
    const at = (c: { x: number; y: number }, t: number) => ({
      x: (1 - t) * (1 - t) * s.x + 2 * (1 - t) * t * c.x + t * t * e.x,
      y: (1 - t) * (1 - t) * s.y + 2 * (1 - t) * t * c.y + t * t * e.y,
    });
    const clear = (pt: { x: number; y: number }) =>
      Math.min(...others.map((o) => { const q = center(o); return Math.max(Math.abs(pt.x - q.x) / (BW / 2 + 34), Math.abs(pt.y - q.y) / (BH / 2 + 12)); }), 9);
    const ts = [0.5, 0.4, 0.6, 0.3, 0.7, 0.2, 0.8];
    const path = [0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9];
    const options = [0.28, 0.5, 0.8].flatMap((f) => [1, -1].map((k) => {
      const bow = Math.min(240, len * f) * k;
      return { x: (s.x + e.x) / 2 - (dy / len) * bow, y: (s.y + e.y) / 2 + (dx / len) * bow };
    }));
    // Fewest rooms crossed first, then the gentlest bow.
    const crossing = (c: { x: number; y: number }) => Math.min(1, ...path.map((t) => clear(at(c, t))));
    const c = options.reduce((b, o) => (crossing(o) > crossing(b) + 0.05 ? o : b), options[0]);
    d = `M${s.x} ${s.y}Q${c.x} ${c.y} ${e.x} ${e.y}`;
    const best = ts.reduce((b, t) => (clear(at(c, t)) > clear(at(c, b)) + 0.05 ? t : b), 0.5);
    mid = at(c, best);
  }
  const far = !adjacent(a, b);
  // A locked passage shows a lock in its label; a hidden one is drawn
  // faint and dotted, with no symbol to learn.
  const text = l.locked ? `🔒 ${chip(l)}` : chip(l);
  // The lock is drawn about two characters wide.
  const tw = (text.length + (l.locked ? 1 : 0)) * 6.4 + 14;
  const pick = (ev: React.PointerEvent) => {
    ev.stopPropagation();
    onSelect(ev.shiftKey || ev.ctrlKey || ev.metaKey ? "toggle" : "only");
  };
  return (
    <g className={`mexit ${selected ? "sel" : ""} ${linked ? "linked" : ""} ${l.hidden ? "hidden" : ""} ${l.locked ? "locked" : ""} ${far ? "far" : ""} ${l.sound ? "sound" : ""}`} onPointerDown={pick} data-id={l.exit.id}>
      <title>{`${label(l.exit)}${why ? ` · ${why}` : ""}${l.sound ? " · voices carry" : ""}${l.back ? "" : " · one way"}`}</title>
      <path d={d} className="hit" />
      <path d={d} className="line" markerEnd={l.back ? undefined : "url(#arrow)"} />
      <g transform={`translate(${mid.x} ${mid.y})`}>
        <rect x={-tw / 2} y={-9} width={tw} height={18} rx={5} />
        <text y={4}>{text}</text>
      </g>
    </g>
  );
}

/** Picks the map to show: one list grouped by zone, however many there
 * are, with steps up and down through a zone's floors. */
function MapPicker({ all, current, rows, state, onPick }: { all: MapDef[]; current: MapDef; rows: Map<string, EntityRow>; state: State; onPick: (id: string) => void }) {
  const zones = [...new Set(all.map((m) => m.zone))];
  const floors = all.filter((m) => m.zone === current.zone);
  const at = floors.findIndex((m) => m.id === current.id);
  const count = (id: string) => state.entities.filter((r) => (r.components.includes("room") || r.components.includes("dock")) && mapOf(r) === id).length;
  const short = (m: MapDef) => (m.floor ? label(rows.get(m.floor)) : "Whole zone");
  return (
    <div className="mappick">
      <select aria-label="Map" value={current.id} onChange={(e) => onPick(e.target.value)}>
        {zones.map((z) => (
          <optgroup key={z} label={label(rows.get(z))}>
            {all.filter((m) => m.zone === z).map((m) => (
              <option key={m.id} value={m.id}>{`${short(m)} · ${count(m.id)}`}</option>
            ))}
          </optgroup>
        ))}
      </select>
      {floors.length > 1 && (
        <>
          <button className="iconbtn" disabled={at <= 0} onClick={() => onPick(floors[at - 1].id)} title={at > 0 ? `Up to ${short(floors[at - 1])}` : "Top floor"}>▲</button>
          <button className="iconbtn" disabled={at >= floors.length - 1} onClick={() => onPick(floors[at + 1].id)} title={at < floors.length - 1 ? `Down to ${short(floors[at + 1])}` : "Bottom floor"}>▼</button>
          <span className="muted">{label(rows.get(current.zone))} · floor {at + 1} of {floors.length}</span>
        </>
      )}
    </div>
  );
}

/** The map an entity is drawn on: a room's or dock's location, or for a
 * room docked somewhere (an elevator car), its dock's. */
function mapFor(rows: Map<string, EntityRow>, id: string): string {
  let r = rows.get(id);
  // An exit is on its from-room's map; a thing is on its room's.
  if (r && !(r.components.includes("room") || r.components.includes("dock"))) r = rows.get(roomOf(id, rows));
  if (!r || !(r.components.includes("room") || r.components.includes("dock"))) return "";
  const at = rows.get(mapOf(r));
  return at?.components.includes("dock") ? mapOf(at) : mapOf(r);
}

function clip(s: string, n: number) {
  return s.length > n ? s.slice(0, n - 1) + "…" : s;
}

/** A way off the map: `↑ Upstairs`, `N → Lounge`. */
function markText(dir: string, to: EntityRow | undefined) {
  const d = chip({ direction: dir, back: "" }).replace(" →", "");
  return `${d}${d === "↑" || d === "↓" ? "" : " →"} ${clip(label(to), 14)}`;
}
