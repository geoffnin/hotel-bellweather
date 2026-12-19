import { useMemo, useState } from "react";
import type { Entity, EntityRow, Schema, State } from "./api";
import { MessageFields, type Ctx } from "./fields";
import { FactStrip } from "./FactStrip";
import { ProseSheet } from "./ProseSheet";
import { sheetOf } from "./sheetmodel";
import { readBeats } from "./beatsmodel";
import { Icon } from "./icons";
import { addable, blank, iconOf, label, edit, title, usages } from "./model";

export const dots: Record<string, string> = {
  world: "c-world", zone: "c-world", floor: "c-world", room: "b-room", plot: "b-room", exit: "b-exit", location: "b-loc", description: "b-desc", intro: "b-desc",
  spawn: "b-loc", portable: "b-port", usable: "b-use", speech: "b-speech", clock: "b-clock",
};

/** A new component with its text fields ready to fill in. */
export function newComponent(name: string, schema: Schema): unknown {
  const message = schema.components.find((x) => x.name === name)!.message;
  return blank({ name, type: "message", message }, schema);
}

/** Lets the author add one of the components that fit. */
export function AddComponent({ options, onAdd, label: text = "Add" }: { options: string[]; onAdd: (c: string) => void; label?: string }) {
  const [open, setOpen] = useState(false);
  return (
    <span style={{ position: "relative" }}>
      <button className="btn sm" disabled={!options.length} onClick={() => setOpen((a) => !a)} title={options.length ? "" : "No other component combines with these yet"}>
        <Icon name="plus" />
        {text}
      </button>
      {open && (
        <div className="menu" style={{ right: 0, top: 30 }} onMouseLeave={() => setOpen(false)}>
          {options.map((c) => (
            <button key={c} onClick={() => { setOpen(false); onAdd(c); }}>
              <span className={`dot ${dots[c] ?? ""}`} />
              {title(c)}
            </button>
          ))}
        </div>
      )}
    </span>
  );
}

export function Inspector({ row, state, schema, onChange, onSelect, onFact }: { row: EntityRow; state: State; schema: Schema; onChange: (id: string, mutate: (e: Entity) => Entity) => void; onSelect: (id: string) => void; onFact?: (id: string) => void }) {
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  const ctx: Ctx = { schema, state, set: (path, value) => onChange(row.id, edit(path, value)) };
  const used = usages(state, schema, row.id);
  const comps = schema.components.filter((c) => row.components.includes(c.name));
  const template = schema.templates.find((t) => t.name === row.template);
  const beats = useMemo(() => readBeats(state.entities).all, [state.entities]);
  const sheet = sheetOf(row, rows, beats);
  // With a sheet to read, the components fold away under it, as a beat's
  // workings do in Story; the fold remembers whether it was left open.
  const [open, setOpen] = useState(() => localStorage.getItem("inspector.workings") === "open");
  const toggle = (o: boolean) => {
    setOpen(o);
    localStorage.setItem("inspector.workings", o ? "open" : "closed");
  };
  const folded = sheet.length > 0 && !open;
  return (
    <>
      <div className="ent">
        <div className="ic"><Icon name={iconOf(row, schema)} /></div>
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="nm">{label(row, rows)}</div>
          <div className="id mono">{row.id}</div>
        </div>
        <span className="chip" title="The template these components match. Templates are only starting points.">{template?.label ?? "Entity"}</span>
      </div>
      {row.issue && <div className="kinderr">This entity {row.issue}.</div>}
      <div className="comp" style={{ borderTop: 0, paddingTop: 0 }}>
        <MessageFields message="bellweather.world.v2.Entity#name" value={row.entity} path={[]} ctx={{ ...ctx, schema: withNameOnly(schema) }} />
      </div>
      {onFact && <FactStrip state={state} entity={row.id} onFact={onFact} />}
      {sheet.length > 0 && <ProseSheet sections={sheet} onSelect={onSelect} onEdit={(c) => {
        toggle(true);
        // Once the fold is open, bring that component into view.
        requestAnimationFrame(() => document.querySelector(`.comp[data-component="${c}"]`)?.scrollIntoView({ block: "start", behavior: "smooth" }));
      }} />}
      {sheet.length > 0 && (
        <button className="workings" aria-expanded={open} onClick={() => toggle(!open)}>
          <Icon name={open ? "down" : "chev"} />
          How the world does it · {comps.length} component{comps.length === 1 ? "" : "s"}
        </button>
      )}
      {!folded && (
      <>
      <div className="sec">
        Components · {comps.length}
        <span className="r">
          <AddComponent options={addable(row, schema)} onAdd={(c) => onChange(row.id, (e) => ({ ...e, [c]: newComponent(c, schema) }) as Entity)} />
        </span>
      </div>
      {comps.map((c) => (
        <div className="comp" key={c.name} data-component={c.name}>
          <div className="ch">
            <span className={`dot ${dots[c.name] ?? ""}`} />
            {title(c.name)}
            <span className="r">
              <button className="x" title={`Remove ${c.name}`} onClick={() => onChange(row.id, (e) => { const next = { ...e }; delete next[c.name]; return next; })}><Icon name="x" /></button>
            </span>
          </div>
          <MessageFields message={c.message} value={row.entity[c.name] as Record<string, unknown>} path={[c.name]} ctx={ctx} />
        </div>
      ))}
      </>
      )}
      <div className="sec">Used by · {used.length}</div>
      <div className="uses">
        {used.length === 0 && <span className="muted">Nothing points at this entity.</span>}
        {used.map((u) => {
          const r = rows.get(u.id);
          return (
            <button key={u.id + u.path} onClick={() => onSelect(u.id)}>
              <Icon name={r ? iconOf(r, schema) : "box"} />
              {label(r, rows)} <span className="muted mono">{u.path}</span>
            </button>
          );
        })}
      </div>
    </>
  );
}

/** A schema whose pseudo message holds only Entity.name, for the header. */
function withNameOnly(schema: Schema): Schema {
  const name = schema.messages["bellweather.world.v2.Entity"].fields.find((f) => f.name === "name")!;
  return { ...schema, messages: { ...schema.messages, "bellweather.world.v2.Entity#name": { fields: [name] } } };
}
