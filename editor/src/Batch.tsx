import type { Entity, EntityRow, Json, Schema, State } from "./api";
import { MessageFields, type Ctx } from "./fields";
import { Icon } from "./icons";
import { AddComponent, dots, newComponent } from "./Inspector";
import { addable, common, iconOf, label, setIn, title } from "./model";

/** Edits several selected rows at once: the components they all have, as
 * one undo step per change. */
export function Batch({ rows, state, schema, onChange, onSelect }: { rows: EntityRow[]; state: State; schema: Schema; onChange: (ids: string[], mutate: (e: Entity) => Entity) => void; onSelect: (id: string) => void }) {
  const ids = rows.map((r) => r.id);
  const byId = new Map(state.entities.map((r) => [r.id, r]));
  const ctx: Ctx = { schema, state, set: (path, value) => onChange(ids, (e) => setIn(e, path, value)) };
  // Only the components every selected row has: their intersection.
  const shared = schema.components.filter((c) => rows.every((r) => r.components.includes(c.name)));
  const some = schema.components.filter((c) => !shared.includes(c) && rows.some((r) => r.components.includes(c.name)));
  const canAdd = schema.components.map((c) => c.name).filter((c) => rows.some((r) => !r.components.includes(c)) && rows.every((r) => r.components.includes(c) || addable(r, schema).includes(c)));
  return (
    <>
      <div className="ent">
        <div className="ic"><Icon name="table" /></div>
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="nm">{rows.length} entities</div>
          <div className="id">A change here applies to all of them, as one undo step.</div>
        </div>
      </div>
      <div className="sec">
        Shared components · {shared.length}
        <span className="r">
          <AddComponent label="Add to all" options={canAdd} onAdd={(c) => onChange(ids, (e) => (e[c] ? e : ({ ...e, [c]: newComponent(c, schema) } as Entity)))} />
        </span>
      </div>
      {shared.length === 0 && <div className="muted pad">These entities have no component in common.</div>}
      {shared.length > 0 && <div className="muted pad">Fields that differ between them are shown empty.</div>}
      {shared.map((c) => (
        <div className="comp" key={c.name} data-component={c.name}>
          <div className="ch">
            <span className={`dot ${dots[c.name] ?? ""}`} />
            {title(c.name)}
            <span className="r">
              <button className="x" title={`Remove ${c.name} from all`} onClick={() => onChange(ids, (e) => { const next = { ...e }; delete next[c.name]; return next; })}><Icon name="x" /></button>
            </span>
          </div>
          <MessageFields message={c.message} value={common(rows.map((r) => r.entity[c.name])) as Json} path={[c.name]} ctx={ctx} />
        </div>
      ))}
      {some.length > 0 && <div className="muted pad">Also on some of them: {some.map((c) => title(c.name)).join(", ")}. Select fewer rows to edit those.</div>}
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
