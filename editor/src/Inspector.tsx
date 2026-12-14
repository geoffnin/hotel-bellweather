import { useState } from "react";
import type { Entity, EntityRow, Schema, State } from "./api";
import { MessageFields, type Ctx } from "./fields";
import { Icon, kindIcon } from "./icons";
import { addable, blank, kindNames, label, setIn, title, usages } from "./model";

const dots: Record<string, string> = {
  world: "c-world", zone: "c-world", room: "b-room", exit: "b-exit", location: "b-loc", description: "b-desc", intro: "b-desc",
  spawn: "b-loc", portable: "b-port", usable: "b-use", speech: "b-speech", clock: "b-clock",
};

export function Inspector({ row, state, schema, onChange, onDelete, onSelect }: { row?: EntityRow; state: State; schema: Schema; onChange: (id: string, mutate: (e: Entity) => Entity) => void; onDelete: () => void; onSelect: (id: string) => void }) {
  const [adding, setAdding] = useState(false);
  if (!row) {
    return (
      <div className="area insp">
        <div className="ahead"><span className="etype"><Icon name="sliders" />Properties</span></div>
        <div className="empty">Select an entity in the outliner.</div>
      </div>
    );
  }
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  const ctx: Ctx = { schema, state, set: (path, value) => onChange(row.id, (e) => setIn(e, path, value)) };
  const extra = addable(row, schema);
  const used = usages(state, schema, row.id);
  const comps = schema.components.filter((c) => row.components.includes(c.name));
  return (
    <div className="area insp">
      <div className="ahead">
        <span className="etype"><Icon name="sliders" />Properties</span>
        <span className="r">
          <button className="iconbtn" title="Delete entity (Del)" onClick={onDelete}><Icon name="trash" /></button>
        </span>
      </div>
      <div className="abody">
        <div className="ent">
          <div className="ic"><Icon name={kindIcon[row.kind]} /></div>
          <div style={{ flex: 1, minWidth: 0 }}>
            <div className="nm">{label(row, rows)}</div>
            <div className="id mono">{row.id} · {row.file}</div>
          </div>
          <span className="chip">{kindNames[row.kind] ?? "Unknown"}</span>
        </div>
        {row.kind_error && <div className="kinderr">This entity {row.kind_error}.</div>}
        <div className="comp" style={{ borderTop: 0, paddingTop: 0 }}>
          <MessageFields message="bellweather.world.v2.Entity#name" value={row.entity} path={[]} ctx={{ ...ctx, schema: withNameOnly(schema) }} />
        </div>
        <div className="sec">
          Components · {comps.length}
          <span className="r" style={{ position: "relative" }}>
            <button className="btn sm" disabled={!extra.length} onClick={() => setAdding((a) => !a)} title={extra.length ? "" : "Nothing else is supported on this kind yet"}><Icon name="plus" />Add</button>
            {adding && (
              <div className="menu" style={{ right: 0, top: 30 }} onMouseLeave={() => setAdding(false)}>
                {extra.map((c) => {
                  const message = schema.components.find((x) => x.name === c)!.message;
                  return (
                    <button key={c} onClick={() => { setAdding(false); onChange(row.id, (e) => ({ ...e, [c]: blank({ name: c, type: "message", message }, schema) }) as Entity); }}>
                      <span className={`dot ${dots[c] ?? ""}`} />{title(c)}
                    </button>
                  );
                })}
              </div>
            )}
          </span>
        </div>
        {comps.map((c) => {
          const mark = schema.marks.includes(c.name);
          return (
            <div className="comp" key={c.name} data-component={c.name}>
              <div className="ch">
                <span className={`dot ${dots[c.name] ?? ""}`} />
                {title(c.name)}
                <span className="r">
                  {mark ? (
                    <span title="This component decides the entity's kind"><Icon name="lock" /></span>
                  ) : (
                    <button className="x" title={`Remove ${c.name}`} onClick={() => onChange(row.id, (e) => { const next = { ...e }; delete next[c.name]; return next; })}><Icon name="x" /></button>
                  )}
                </span>
              </div>
              <MessageFields message={c.message} value={row.entity[c.name] as Record<string, unknown>} path={[c.name]} ctx={ctx} />
            </div>
          );
        })}
        <div className="sec">Used by · {used.length}</div>
        <div className="uses">
          {used.length === 0 && <span className="muted">Nothing points at this entity.</span>}
          {used.map((u) => (
            <button key={u.id + u.path} onClick={() => onSelect(u.id)}>
              <Icon name={kindIcon[rows.get(u.id)?.kind ?? ""]} />
              {label(rows.get(u.id), rows)} <span className="muted mono">{u.path}</span>
            </button>
          ))}
        </div>
      </div>
    </div>
  );
}

/** A schema whose pseudo message holds only Entity.name, for the header. */
function withNameOnly(schema: Schema): Schema {
  const name = schema.messages["bellweather.world.v2.Entity"].fields.find((f) => f.name === "name")!;
  return { ...schema, messages: { ...schema.messages, "bellweather.world.v2.Entity#name": { fields: [name] } } };
}
