// The Data workspace: every entity as a row of one table, filtered by
// queries. Rows show only what every entity has (name, id, template);
// components are edited in the inspector, since they differ per entity.
import { useMemo } from "react";
import type { Entity, EntityRow, Schema, State } from "./api";
import { Commit } from "./fields";
import { Icon } from "./icons";
import { dots } from "./Inspector";
import { componentCounts, get, hasUnreviewedAI, iconOf, label, title } from "./model";

export function Queries({ state, schema, query, broken, onQuery }: { state: State; schema: Schema; query: string; broken: string[]; onQuery: (q: string) => void }) {
  const counts = componentCounts(state);
  const byTemplate: Record<string, number> = {};
  for (const r of state.entities) byTemplate[r.template || "none"] = (byTemplate[r.template || "none"] ?? 0) + 1;
  const saved: { q: string; label: string; icon: string; n: number }[] = [
    { q: "", label: "Everything", icon: "folder", n: state.entities.length },
    ...schema.templates.filter((t) => byTemplate[t.name]).map((t) => ({ q: `is:${t.name}`, label: plural(t.label), icon: t.icon, n: byTemplate[t.name] })),
  ];
  if (byTemplate.none) saved.push({ q: "is:none", label: "No template", icon: "box", n: byTemplate.none });
  const problems = state.entities.filter((r) => r.issue || broken.includes(r.id)).length;
  const unreviewed = state.entities.filter((r) => hasUnreviewedAI(r.entity)).length;
  return (
    <>
        <div className="sec">Saved queries</div>
        {saved.map((s) => (
          <button key={s.q} className={`qrow ${query.trim() === s.q ? "on" : ""}`} aria-pressed={query.trim() === s.q} onClick={() => onQuery(s.q)}>
            <Icon name={s.icon} />
            {s.label}
            <span className="n">{s.n}</span>
          </button>
        ))}
        <button className={`qrow ${query.trim() === "is:problem" ? "on" : ""}`} aria-pressed={query.trim() === "is:problem"} onClick={() => onQuery("is:problem")}>
          <Icon name="warn" />
          Problems
          <span className={`n ${problems ? "bad" : ""}`}>{problems}</span>
        </button>
        <button className={`qrow ${query.trim() === "is:unreviewed" ? "on" : ""}`} aria-pressed={query.trim() === "is:unreviewed"} onClick={() => onQuery("is:unreviewed")}>
          <Icon name="sparkle" />
          AI text not reviewed
          <span className="n">{unreviewed}</span>
        </button>
        <div className="sec">By component</div>
        {schema.components.map((c) => (
          <button key={c.name} className={`qrow ${query.trim() === `has:${c.name}` ? "on" : ""}`} aria-pressed={query.trim() === `has:${c.name}`} onClick={() => onQuery(`has:${c.name}`)}>
            <span className={`dot ${dots[c.name] ?? ""}`} />
            {title(c.name)}
            <span className="n">{counts[c.name] ?? 0}</span>
          </button>
        ))}
    </>
  );
}

function plural(s: string): string {
  return s.endsWith("y") ? `${s.slice(0, -1)}ies` : `${s}s`;
}

export function Sheet({ state, schema, rows, query, selected, broken, onQuery, onSelect, onChange }: {
  state: State;
  schema: Schema;
  rows: EntityRow[];
  query: string;
  selected: string[];
  broken: string[];
  onQuery: (q: string) => void;
  onSelect: (id: string, how: "only" | "toggle" | "range") => void;
  onChange: (id: string, mutate: (e: Entity) => Entity) => void;
}) {
  const byId = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state]);
  const templates = useMemo(() => new Map(schema.templates.map((t) => [t.name, t.label])), [schema]);
  return (
    <div className="area center data">
      <div className="qbar">
        <Icon name="search" />
        <input aria-label="Query" placeholder="has:location -has:room is:item  or a name" value={query} onChange={(e) => onQuery(e.target.value)} spellCheck={false} />
        <span className="muted">{rows.length} row{rows.length === 1 ? "" : "s"}</span>
      </div>
      <div className="abody tablewrap">
        <table className="sheet" role="grid" aria-label="Entities" aria-multiselectable="true">
          <thead>
            <tr>
              <th className="idx">#</th>
              <th>Name</th>
              <th>Id</th>
              <th>Template</th>
              <th>Components</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r, i) => {
              const on = selected.includes(r.id);
              const bad = r.issue || broken.includes(r.id);
              return (
                <tr
                  key={r.id}
                  className={`${on ? "sel" : ""} ${bad ? "bad" : ""}`}
                  aria-selected={on}
                  data-id={r.id}
                  onMouseDown={(e) => {
                    if (e.target instanceof HTMLElement && e.target.closest("input,select,textarea,button")) {
                      if (!on) onSelect(r.id, "only");
                      return;
                    }
                    // Shift and Ctrl clicks pick rows; keep the browser from selecting text too.
                    if (e.shiftKey || e.metaKey || e.ctrlKey) e.preventDefault();
                    onSelect(r.id, e.shiftKey ? "range" : e.metaKey || e.ctrlKey ? "toggle" : "only");
                  }}
                >
                  <td className="idx">{i + 1}</td>
                  <td className="name">
                    <div>
                      <Icon name={iconOf(r, schema)} />
                      <Commit
                        a={{ "aria-label": `Name of ${r.id}`, placeholder: label(r, byId) }}
                        value={(get(r.entity, "name", "value") as string) ?? ""}
                        onCommit={(v) => onChange(r.id, (e) => { const next = { ...e }; if (v) next.name = { ...(e.name as object), value: v }; else delete next.name; return next; })}
                      />
                      {bad && <span title={r.issue ? `This entity ${r.issue}` : "Named in the load error"}><Icon name="warn" className="warn" /></span>}
                    </div>
                  </td>
                  <td className="mono muted">{r.id}</td>
                  <td className="muted">{templates.get(r.template) ?? "—"}</td>
                  <td className="dots" title={r.components.map(title).join(", ")}>
                    {r.components.map((c) => <span key={c} className={`dot ${dots[c] ?? ""}`} />)}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
        {rows.length === 0 && (
          <div className="empty">
            No entity matches. <button className="link" onClick={() => onQuery("")}>Show everything</button>
          </div>
        )}
      </div>
    </div>
  );
}
