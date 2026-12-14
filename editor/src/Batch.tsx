import { useState } from "react";
import type { Entity, EntityRow, Schema, State } from "./api";
import { Icon } from "./icons";
import { AddComponent, dots, newComponent } from "./Inspector";
import { addable, iconOf, label, refOptions, title } from "./model";

/** Edits several selected rows at once, as one undo step. */
export function Batch({ rows, state, schema, onChange, onSelect }: { rows: EntityRow[]; state: State; schema: Schema; onChange: (ids: string[], mutate: (e: Entity) => Entity) => void; onSelect: (id: string) => void }) {
  const [place, setPlace] = useState("");
  const ids = rows.map((r) => r.id);
  const byId = new Map(state.entities.map((r) => [r.id, r]));
  // Components every selected row could take, and components any of them has.
  const canAdd = schema.components.map((c) => c.name).filter((c) => rows.some((r) => !r.components.includes(c)) && rows.every((r) => r.components.includes(c) || addable(r, schema).includes(c)));
  const present = schema.components.map((c) => c.name).filter((c) => rows.some((r) => r.components.includes(c)));
  const placed = rows.filter((r) => r.components.includes("location"));
  const places = refOptions(state, schema.messages["bellweather.world.v2.Location"]?.fields.find((f) => f.name === "in")?.ref);
  return (
    <>
      <div className="ent">
        <div className="ic"><Icon name="table" /></div>
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="nm">Edit {rows.length} entities</div>
          <div className="id">One undo step for all of them.</div>
        </div>
      </div>
      <div className="sec">
        Components
        <span className="r">
          <AddComponent label="Add to all" options={canAdd} onAdd={(c) => onChange(ids, (e) => (e[c] ? e : ({ ...e, [c]: newComponent(c, schema) } as Entity)))} />
        </span>
      </div>
      <div className="batch">
        {present.map((c) => {
          const n = rows.filter((r) => r.components.includes(c)).length;
          return (
            <div className="brow" key={c}>
              <span className={`dot ${dots[c] ?? ""}`} />
              {title(c)}
              <span className="muted">{n === rows.length ? "all" : `${n} of ${rows.length}`}</span>
              <button className="btn sm r" onClick={() => onChange(ids, (e) => { const next = { ...e }; delete next[c]; return next; })}>Remove from all</button>
            </div>
          );
        })}
      </div>
      {placed.length > 0 && (
        <>
          <div className="sec">Location</div>
          <div className="f batchf">
            <label htmlFor="batch-place">Move {placed.length === rows.length ? "all" : `the ${placed.length} with a location`} to</label>
            <div className="v">
              <select id="batch-place" value={place} onChange={(e) => setPlace(e.target.value)}>
                <option value="">Choose a place…</option>
                {places.map((p) => (
                  <option key={p.id} value={p.id}>{label(p, byId)} · {p.id}</option>
                ))}
              </select>
              <button className="btn sm pri" disabled={!place} onClick={() => { onChange(placed.map((r) => r.id), (e) => ({ ...e, location: { ...(e.location as object), in: place } }) as Entity); setPlace(""); }}>Move</button>
            </div>
          </div>
        </>
      )}
      <div className="sec">Selected</div>
      <div className="uses">
        {rows.map((r) => (
          <button key={r.id} onClick={() => onSelect(r.id)}>
            <Icon name={iconOf(r, schema)} />
            {label(r, byId)} <span className="muted mono">{r.id}</span>
          </button>
        ))}
      </div>
    </>
  );
}
