import { useMemo, useState } from "react";
import type { EntityRow, State } from "./api";
import { Icon, kindIcon } from "./icons";
import { label, outline, type Node } from "./model";

const kindClass: Record<string, string> = { world: "c-world", zone: "c-world", room: "c-room", exit: "c-exit", item: "c-item", npc: "c-npc", "": "c-world" };

export function Outliner({ state, selected, onSelect, onNew, broken }: { state: State; selected: string; onSelect: (id: string) => void; onNew: () => void; broken: string[] }) {
  const [query, setQuery] = useState("");
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const rows = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state]);
  const tree = useMemo(() => outline(state), [state]);
  const toggle = (id: string) => setClosed((c) => {
    const n = new Set(c);
    if (n.has(id)) n.delete(id);
    else n.add(id);
    return n;
  });

  const row = (r: EntityRow, depth: number, opts: { open?: boolean; hasKids?: boolean; extra?: React.ReactNode } = {}) => (
    <div
      key={r.id}
      className={`row ${r.id === selected ? "sel" : ""}`}
      style={{ paddingLeft: 10 + depth * 16 }}
      onClick={() => onSelect(r.id)}
      onDoubleClick={() => opts.hasKids && toggle(r.id)}
      data-id={r.id}
    >
      <span className="ch" onClick={(e) => { e.stopPropagation(); if (opts.hasKids) toggle(r.id); }}>
        {opts.hasKids ? (opts.open ? "▾" : "▸") : ""}
      </span>
      <Icon name={kindIcon[r.kind]} className={kindClass[r.kind]} />
      <span className="n">{label(r, rows)}</span>
      {broken.includes(r.id) && <Icon name="warn" className="warn" title="Mentioned in the load error" />}
      {opts.extra}
    </div>
  );

  const node = (n: Node, depth: number): React.ReactNode[] => {
    const open = !closed.has(n.row.id);
    const out: React.ReactNode[] = [row(n.row, depth, { open, hasKids: n.children.length > 0, extra: n.row.kind === "zone" ? <span className="file">{n.row.file}</span> : undefined })];
    if (open) for (const c of n.children) out.push(...node(c, depth + 1));
    return out;
  };

  const q = query.trim().toLowerCase();
  const matches = q ? state.entities.filter((r) => r.id.includes(q) || label(r, rows).toLowerCase().includes(q) || r.kind === q) : [];

  return (
    <div className="area" style={{ minHeight: 0 }}>
      <div className="ahead">
        <span className="etype"><Icon name="tree" />Outliner</span>
        <span className="r">
          <button className="btn sm" onClick={onNew} title="New entity (N)"><Icon name="plus" />New</button>
        </span>
      </div>
      <label className="search">
        <Icon name="search" />
        <input placeholder="Filter by name, id or kind" value={query} onChange={(e) => setQuery(e.target.value)} />
      </label>
      <div className="abody">
        <div className="tree" role="tree">
          {q ? (
            matches.length ? matches.map((r) => row(r, 0, { extra: <span className="file">{r.kind}</span> })) : <div className="empty">Nothing matches.</div>
          ) : (
            <>
              {tree.world.map((r) => row(r, 0))}
              {tree.zones.flatMap((z) => node(z, 0))}
              {tree.offstage.length > 0 && (
                <>
                  <div className="row grp"><span className="ch" /><Icon name="eye" /><span className="n">Offstage</span><span className="file">{tree.offstage.length}</span></div>
                  {tree.offstage.map((r) => row(r, 1))}
                </>
              )}
              {tree.unplaced.length > 0 && (
                <>
                  <div className="row grp"><span className="ch" /><Icon name="warn" className="warn" /><span className="n">Not placed</span><span className="file">{tree.unplaced.length}</span></div>
                  {tree.unplaced.map((r) => row(r, 1))}
                </>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
}
