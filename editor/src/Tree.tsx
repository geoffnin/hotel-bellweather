import { useEffect, useRef, useState } from "react";
import type { Entity, Problem } from "./api";
import { colour, keep, label, matches, shortName, type Node, type Tree as T } from "./model";

// Tree lists every entity: nested by Placed, then the offstage ones in
// groups.
export function Tree(props: { tree: T; selected: string; filter: string; problems: Problem[]; onSelect: (id: string) => void }) {
  const { tree, filter } = props;
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const [groupsOpen, setGroupsOpen] = useState<Set<string>>(new Set());
  const toggleGroup = (k: string) => {
    const n = new Set(groupsOpen);
    if (n.has(k)) {
      n.delete(k);
    } else {
      n.add(k);
    }
    setGroupsOpen(n);
  };
  const toggle = (k: string) => {
    const n = new Set(closed);
    if (n.has(k)) {
      n.delete(k);
    } else {
      n.add(k);
    }
    setClosed(n);
  };
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    box.current?.querySelector(".trow.sel")?.scrollIntoView({ block: "nearest" });
  }, [props.selected]);
  const bad = new Set(props.problems.map((p) => p.entity ?? ""));
  const filtering = filter.trim() !== "";
  const roots = keep(tree.roots, filter);
  const placed = count(roots);
  const row = (e: Entity, depth: number, kids: number, key: string) => (
    <div
      key={key}
      role="treeitem"
      aria-level={depth + 1}
      aria-selected={e.id === props.selected}
      aria-expanded={kids > 0 ? !closed.has(key) || filtering : undefined}
      className={"trow" + (e.id === props.selected ? " sel" : "") + (filtering && !matches(e, filter) ? " path" : "")}
      style={{ paddingLeft: 10 + depth * 18 }}
      onClick={() => props.onSelect(e.id)}
    >
      <button
        className="caret"
        tabIndex={-1}
        aria-hidden={kids === 0}
        onClick={(ev) => {
          ev.stopPropagation();
          if (kids > 0) {
            toggle(key);
          }
        }}
      >
        {kids > 0 ? (closed.has(key) && !filtering ? "▸" : "▾") : ""}
      </button>
      <span className="n">{label(e)}</span>
      {label(e) !== e.id && <span className="id">{e.id}</span>}
      {bad.has(e.id) && <span className="warn" title="Has a problem">!</span>}
      <span className="grow" />
      <span className="badges" aria-hidden="true">
        {e.components.map((c, i) => (
          <i key={i} title={shortName(c.type)} style={{ background: colour(c.type) }} />
        ))}
      </span>
    </div>
  );
  const walk = (n: Node, depth: number): React.ReactNode[] => {
    const key = n.e.id;
    const out: React.ReactNode[] = [row(n.e, depth, n.children.length, key)];
    if (!closed.has(key) || filtering) {
      for (const c of n.children) {
        out.push(...walk(c, depth + 1));
      }
    }
    return out;
  };
  const groups = tree.offstage
    .map((g) => ({ ...g, entities: g.entities.filter((e) => matches(e, filter)) }))
    .filter((g) => g.entities.length > 0);
  const off = groups.reduce((s, g) => s + g.entities.length, 0);
  return (
    <div className="tree" role="tree" aria-label="Entities" ref={box}>
      <div className="thead">Placed · {placed}</div>
      {roots.flatMap((n) => walk(n, 0))}
      <div className="thead">Offstage · {off}</div>
      {groups.flatMap((g) => {
        if (g.entities.length === 1) {
          return [row(g.entities[0], 0, 0, "off:" + g.entities[0].id)];
        }
        const key = "group:" + g.name;
        const open = groupsOpen.has(key) || filtering || g.entities.some((e) => e.id === props.selected);
        return [
          <div
            key={key}
            role="treeitem"
            aria-level={1}
            aria-expanded={open}
            aria-selected={false}
            className="trow grp"
            onClick={() => toggleGroup(key)}
          >
            <span className="caret">{open ? "▾" : "▸"}</span>
            <span className="n">{g.name}</span>
            <span className="id">{g.entities.length}</span>
          </div>,
          ...(open ? g.entities.map((e) => row(e, 1, 0, "off:" + e.id)) : []),
        ];
      })}
    </div>
  );
}

function count(nodes: Node[]): number {
  return nodes.reduce((s, n) => s + 1 + count(n.children), 0);
}
