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

  /** Arrow keys move between rows and open or close them, like a file tree;
   * Enter or Space selects. */
  const keys = (e: React.KeyboardEvent<HTMLDivElement>, r: EntityRow, opts: { open?: boolean; hasKids?: boolean }) => {
    const rows = [...(e.currentTarget.closest(".tree")?.querySelectorAll<HTMLElement>("[role=treeitem]") ?? [])];
    const at = rows.indexOf(e.currentTarget);
    // Moving selects too, as in Blender's outliner, so Delete acts on the
    // row that has focus.
    const move = (i: number) => {
      const to = rows[Math.max(0, Math.min(rows.length - 1, i))];
      to?.focus();
      if (to?.dataset.id) onSelect(to.dataset.id);
    };
    switch (e.key) {
      case "Enter":
      case " ":
        onSelect(r.id);
        break;
      case "ArrowDown":
        move(at + 1);
        break;
      case "ArrowUp":
        move(at - 1);
        break;
      case "ArrowRight":
        if (opts.hasKids && !opts.open) toggle(r.id);
        else move(at + 1);
        break;
      case "ArrowLeft":
        if (opts.hasKids && opts.open) toggle(r.id);
        break;
      case "Home":
        move(0);
        break;
      case "End":
        move(rows.length - 1);
        break;
      default:
        return;
    }
    e.preventDefault();
  };

  const row = (r: EntityRow, depth: number, opts: { open?: boolean; hasKids?: boolean; extra?: React.ReactNode } = {}) => (
    <div
      key={r.id}
      className={`row ${r.id === selected ? "sel" : ""}`}
      style={{ paddingLeft: 10 + depth * 16 }}
      onClick={() => onSelect(r.id)}
      onDoubleClick={() => opts.hasKids && toggle(r.id)}
      onKeyDown={(e) => keys(e, r, opts)}
      role="treeitem"
      tabIndex={0}
      aria-selected={r.id === selected}
      aria-expanded={opts.hasKids ? !!opts.open : undefined}
      aria-level={depth + 1}
      data-id={r.id}
    >
      <span className="ch" aria-hidden="true" onClick={(e) => { e.stopPropagation(); if (opts.hasKids) toggle(r.id); }}>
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
                  {tree.unplaced.flatMap((n) => node(n, 1))}
                </>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
}
