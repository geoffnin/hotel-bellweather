// The left panel: the location hierarchy (what is where), or saved queries.
// Drag entities onto a place to move them there, or onto Offstage.
import { useEffect, useMemo, useState, type RefObject } from "react";
import type { Entity, EntityRow, Schema, State } from "./api";
import { Icon } from "./icons";
import { flatten, get, hierarchy, iconOf, label, refAccepts, type TreeNode } from "./model";
import { Queries } from "./Sheet";

type How = "only" | "toggle" | "range";
const OFFSTAGE = "\u0000offstage";

type TreeProps = { state: State; schema: Schema; broken: string[]; selected: string[]; onSelect: (id: string, how: How, order: string[]) => void; onChangeMany: (ids: string[], mutate: (e: Entity) => Entity) => void; renaming: string; onRename: (id: string) => void; orderRef: RefObject<string[] | null> };

export function Left(props: TreeProps & { query: string; onQuery: (q: string) => void; onNew: () => void }) {
  const [tab, setTab] = useState<"tree" | "queries">("tree");
  return (
    <div className="area queries">
      <div className="tabs left">
        <div className="tabs" role="tablist" aria-label="Left panel">
        <button role="tab" aria-selected={tab === "tree"} className={tab === "tree" ? "on" : ""} onClick={() => setTab("tree")}><Icon name="tree" />Hierarchy</button>
        <button role="tab" aria-selected={tab === "queries"} className={tab === "queries" ? "on" : ""} onClick={() => setTab("queries")}><Icon name="filter" />Queries</button>
        </div>
        <button className="iconbtn r" title="New entity (N), under the selected one" aria-label="New entity" onClick={props.onNew}><Icon name="plus" /></button>
      </div>
      <div className="abody">
        {tab === "tree" ? <Tree {...props} /> : <Queries state={props.state} schema={props.schema} query={props.query} broken={props.broken} onQuery={props.onQuery} />}
      </div>
    </div>
  );
}

function Tree({ state, schema, broken, selected, onSelect, onChangeMany, renaming, onRename, orderRef }: TreeProps) {
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [over, setOver] = useState("");
  const tree = useMemo(() => hierarchy(state), [state]);
  const byId = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state]);
  const order = useMemo(() => [...flatten(tree.roots, collapsed), ...flatten(tree.offstage, collapsed), ...flatten(tree.lost, collapsed)], [tree, collapsed]);
  // Arrow keys follow the rows as shown here while the tree is the list in use.
  useEffect(() => {
    orderRef.current = order;
    return () => {
      orderRef.current = null;
    };
  }, [order, orderRef]);
  // Places a location can name, by component (the schema's (ref) option).
  const placeKinds = refAccepts(schema.messages["bellweather.world.v2.Location"]?.fields.find((f) => f.name === "in")?.ref);

  const dragged = (e: React.DragEvent) => {
    const id = e.dataTransfer.getData("text/x-entity");
    const ids = selected.includes(id) ? selected : [id];
    // Exits hang off the room they lead from; they aren't moved by location.
    return ids.filter((x) => byId.get(x) && !byId.get(x)!.components.includes("exit"));
  };
  const canTake = (target: string) => target === OFFSTAGE || (byId.get(target)?.components.some((c) => placeKinds.includes(c)) ?? false);
  const drop = (e: React.DragEvent, target: string) => {
    e.preventDefault();
    setOver("");
    const ids = dragged(e).filter((id) => id !== target);
    if (!ids.length || !canTake(target)) return;
    onChangeMany(ids, (en) => {
      const next = { ...en };
      if (target === OFFSTAGE) delete next.location;
      else next.location = { ...(en.location as object), in: target };
      return next;
    });
  };
  const dropProps = (target: string) => ({
    onDragOver: (e: React.DragEvent) => {
      if (!canTake(target)) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = "move";
      if (over !== target) setOver(target);
    },
    onDragLeave: () => over === target && setOver(""),
    onDrop: (e: React.DragEvent) => drop(e, target),
  });

  const row = (n: TreeNode, depth: number): React.ReactNode => {
    const r: EntityRow = n.row;
    const open = !collapsed.has(r.id);
    const on = selected.includes(r.id);
    const bad = r.issue || broken.includes(r.id);
    return (
      <div key={r.id} role="treeitem" aria-selected={on} aria-expanded={n.children.length ? open : undefined}>
        <div
          className={`trow ${on ? "on" : ""} ${over === r.id ? "drop" : ""} ${r.components.includes("exit") ? "dim" : ""}`}
          style={{ paddingLeft: 8 + depth * 14 }}
          data-id={r.id}
          draggable
          onDragStart={(e) => { e.dataTransfer.setData("text/x-entity", r.id); e.dataTransfer.effectAllowed = "move"; }}
          onMouseDown={(e) => {
            if (e.target instanceof HTMLElement && e.target.closest("button.tw")) return;
            if (e.shiftKey || e.metaKey || e.ctrlKey) e.preventDefault();
            // A plain press on a row of a multi-selection may start dragging
            // them all; narrow the selection only on a click (no drag).
            else if (on && selected.length > 1) return;
            onSelect(r.id, e.shiftKey ? "range" : e.metaKey || e.ctrlKey ? "toggle" : "only", order);
          }}
          onClick={(e) => {
            if (!e.shiftKey && !e.metaKey && !e.ctrlKey && on && selected.length > 1) onSelect(r.id, "only", order);
          }}
          {...dropProps(r.id)}
        >
          {n.children.length ? (
            <button className="tw" aria-label={`${open ? "Collapse" : "Expand"} ${label(r, byId)}`} onClick={() => setCollapsed((s) => { const c = new Set(s); if (open) c.add(r.id); else c.delete(r.id); return c; })}>
              <Icon name={open ? "down" : "chev"} />
            </button>
          ) : <span className="tw" />}
          <Icon name={iconOf(r, schema)} />
          {renaming === r.id ? (
            <RenameBox
              value={(get(r.entity, "name", "value") as string) ?? ""}
              onDone={(v) => {
                onRename("");
                if (v !== null && v !== ((get(r.entity, "name", "value") as string) ?? "")) {
                  onChangeMany([r.id], (en) => { const next = { ...en }; if (v) next.name = { ...(en.name as object), value: v }; else delete next.name; return next; });
                }
              }}
            />
          ) : (
            <span className="tl" onDoubleClick={() => !r.components.includes("exit") && onRename(r.id)}>{label(r, byId)}</span>
          )}
          {bad && <Icon name="warn" className="warn" />}
          {n.children.length > 0 && !open && <span className="n">{n.children.length}</span>}
        </div>
        {open && n.children.length > 0 && <div role="group">{n.children.map((c) => row(c, depth + 1))}</div>}
      </div>
    );
  };

  return (
    <div role="tree" aria-label="Hierarchy" aria-multiselectable="true">
      {tree.roots.map((n) => row(n, 0))}
      <div className={`sec tdrop ${over === OFFSTAGE ? "drop" : ""}`} {...dropProps(OFFSTAGE)} title="Defined but not placed anywhere yet; a rule can place them during play. Drag here to take something offstage.">
        Offstage · {tree.offstage.length}
      </div>
      {tree.offstage.length === 0 && <div className="muted pad">Nothing. Drag an entity here to take it out of play.</div>}
      {tree.offstage.map((n) => row(n, 0))}
      {tree.lost.length > 0 && (
        <>
          <div className="sec bad">In a missing place · {tree.lost.length}</div>
          {tree.lost.map((n) => row(n, 0))}
        </>
      )}
    </div>
  );
}


/** An inline name editor: Enter or leaving keeps the text, Escape drops it
 * (onDone gets null). */
function RenameBox({ value, onDone }: { value: string; onDone: (v: string | null) => void }) {
  const [draft, setDraft] = useState(value);
  const [done, setDone] = useState(false);
  const finish = (v: string | null) => {
    if (done) return;
    setDone(true);
    onDone(v === null ? null : v.trim());
  };
  return (
    <input
      className="rename"
      aria-label="Name"
      autoFocus
      value={draft}
      onFocus={(e) => e.target.select()}
      onChange={(e) => setDraft(e.target.value)}
      onMouseDown={(e) => e.stopPropagation()}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.key === "Enter") finish(draft);
        else if (e.key === "Escape") finish(null);
      }}
      onBlur={() => finish(draft)}
    />
  );
}
