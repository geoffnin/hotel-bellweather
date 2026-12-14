// The Data workspace: every entity as a row of one table, filtered by
// queries, with cells that edit in place.
import { useMemo } from "react";
import type { Entity, EntityRow, Schema, State } from "./api";
import { Commit } from "./fields";
import { Icon } from "./icons";
import { dots, newComponent } from "./Inspector";
import { addable, componentCounts, get, hasUnreviewedAI, iconOf, label, refOptions, summary, title } from "./model";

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
    <div className="area queries">
      <div className="abody">
        <div className="sec">Saved queries</div>
        {saved.map((s) => (
          <button key={s.q} className={`qrow ${query.trim() === s.q ? "on" : ""}`} onClick={() => onQuery(s.q)}>
            <Icon name={s.icon} />
            {s.label}
            <span className="n">{s.n}</span>
          </button>
        ))}
        <button className={`qrow ${query.trim() === "is:problem" ? "on" : ""}`} onClick={() => onQuery("is:problem")}>
          <Icon name="warn" />
          Problems
          <span className={`n ${problems ? "bad" : ""}`}>{problems}</span>
        </button>
        <button className={`qrow ${query.trim() === "is:unreviewed" ? "on" : ""}`} onClick={() => onQuery("is:unreviewed")}>
          <Icon name="sparkle" />
          AI text not reviewed
          <span className="n">{unreviewed}</span>
        </button>
        <div className="sec">By component</div>
        {schema.components.map((c) => (
          <button key={c.name} className={`qrow ${query.trim() === `has:${c.name}` ? "on" : ""}`} onClick={() => onQuery(`has:${c.name}`)}>
            <span className={`dot ${dots[c.name] ?? ""}`} />
            {title(c.name)}
            <span className="n">{counts[c.name] ?? 0}</span>
          </button>
        ))}
      </div>
    </div>
  );
}

function plural(s: string): string {
  return s.endsWith("y") ? `${s.slice(0, -1)}ies` : `${s}s`;
}

/** Components with no settings: a cell for them is just a checkbox. */
function isMarker(schema: Schema, component: string): boolean {
  const message = schema.components.find((c) => c.name === component)?.message ?? "";
  return (schema.messages[message]?.fields.length ?? 0) === 0;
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
  // A column for each component some visible row has, in schema order.
  const columns = schema.components.map((c) => c.name).filter((c) => rows.some((r) => r.components.includes(c)));
  const places = refOptions(state, schema.messages["bellweather.world.v2.Location"]?.fields.find((f) => f.name === "in")?.ref);
  return (
    <div className="area center data">
      <div className="qbar">
        <Icon name="search" />
        <input aria-label="Query" placeholder="has:location -has:room is:item  or a name" value={query} onChange={(e) => onQuery(e.target.value)} spellCheck={false} />
        <span className="muted">{rows.length} row{rows.length === 1 ? "" : "s"}</span>
      </div>
      <div className="abody tablewrap">
        <table className="sheet" aria-multiselectable="true">
          <thead>
            <tr>
              <th className="idx">#</th>
              <th>Name</th>
              <th>Id</th>
              {columns.map((c) => (
                <th key={c} title={`has:${c}`}>
                  <span className={`dot ${dots[c] ?? ""}`} />
                  {title(c)}
                </th>
              ))}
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
                    <Icon name={iconOf(r, schema)} />
                    <Commit
                      a={{ "aria-label": `Name of ${r.id}`, placeholder: label(r, byId) }}
                      value={(get(r.entity, "name", "value") as string) ?? ""}
                      onCommit={(v) => onChange(r.id, (e) => { const next = { ...e }; if (v) next.name = { ...(e.name as object), value: v }; else delete next.name; return next; })}
                    />
                    {bad && <span title={r.issue ? `This entity ${r.issue}` : "Named in the load error"}><Icon name="warn" className="warn" /></span>}
                  </td>
                  <td className="mono muted">{r.id}</td>
                  {columns.map((c) => (
                    <td key={c} className={`c-${c}`}>
                      <Cell row={r} component={c} schema={schema} byId={byId} places={places} onChange={onChange} />
                    </td>
                  ))}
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

function Cell({ row, component: c, schema, byId, places, onChange }: { row: EntityRow; component: string; schema: Schema; byId: Map<string, EntityRow>; places: EntityRow[]; onChange: (id: string, mutate: (e: Entity) => Entity) => void }) {
  const has = row.components.includes(c);
  if (isMarker(schema, c)) {
    // A component with no settings is a checkbox, where it can go at all.
    if (!has && !addable(row, schema).includes(c)) return <span className="none" title={`${title(c)} can't be combined with this entity's components yet`}>—</span>;
    return (
      <input
        type="checkbox"
        aria-label={`${title(c)} on ${row.id}`}
        checked={has}
        onChange={(e) => {
          // Read the box now: React puts it back until the server answers.
          const on = e.target.checked;
          onChange(row.id, (en) => { const next = { ...en }; if (on) next[c] = en[c] ?? newComponent(c, schema); else delete next[c]; return next; });
        }}
      />
    );
  }
  if (!has) return <span className="none">—</span>;
  if (c === "location") {
    const v = (get(row.entity, "location", "in") as string) ?? "";
    const known = !v || places.some((p) => p.id === v);
    return (
      <select aria-label={`Location of ${row.id}`} value={v} className={known ? "" : "bad"} onChange={(e) => { const to = e.target.value; onChange(row.id, (en) => { const next = { ...en }; if (to) next.location = { ...(en.location as object), in: to }; else delete next.location; return next; }); }}>
        <option value="">Offstage</option>
        {!known && <option value={v}>{v} (missing)</option>}
        {places.map((p) => <option key={p.id} value={p.id}>{label(p, byId)}</option>)}
      </select>
    );
  }
  if (c === "description") {
    return (
      <Commit
        a={{ "aria-label": `Description of ${row.id}` }}
        value={(get(row.entity, "description", "text", "value") as string) ?? ""}
        onCommit={(v) => onChange(row.id, (en) => { const d = { ...(en.description as object) } as Record<string, unknown>; d.text = { ...(d.text as object), value: v }; return { ...en, description: d } as Entity; })}
      />
    );
  }
  const text = summary(row.entity, c, byId);
  return <span className="sum" title={text}>{text || <span className="none">set</span>}</span>;
}
