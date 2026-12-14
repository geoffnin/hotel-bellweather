import { useMemo, useState } from "react";
import type { EntityRow, NewEntityRequest, Schema, State, Template } from "./api";
import { Icon } from "./icons";
import { ID, label, refOptions, slug } from "./model";

/** Picks a template and place from what is selected: inside a zone a room,
 * inside a room an item, beside an exit another exit from the same room. */
/** Example names shown in the Name box, by template. */
const examples: Record<string, string | undefined> = { room: "Boiler room", npc: "The night porter", zone: "Basement" };

export function defaults(selected: EntityRow | undefined, templates: Template[]): { template: string; in: string } {
  const can = (name: string) => templates.some((t) => t.name === name && t.create);
  const first = templates.find((t) => t.create)?.name ?? "";
  if (!selected) return { template: can("room") ? "room" : first, in: "" };
  const c = selected.components;
  const get = (k: string, f: string) => ((selected.entity[k] as Record<string, string> | undefined)?.[f]) ?? "";
  if (c.includes("zone") && can("room")) return { template: "room", in: selected.id };
  if (c.includes("room") && can("item")) return { template: "item", in: selected.id };
  if (c.includes("exit") && can("exit")) return { template: "exit", in: get("exit", "from") };
  if (selected.template && can(selected.template)) return { template: selected.template, in: get("location", "in") };
  return { template: first, in: "" };
}

export function NewEntity({ state, schema, selected, onCreate, onClose }: { state: State; schema: Schema; selected?: EntityRow; onCreate: (req: NewEntityRequest) => void; onClose: () => void }) {
  const offered = schema.templates.filter((t) => t.create);
  const start = defaults(selected, schema.templates);
  const [template, setTemplate] = useState(start.template);
  const [name, setName] = useState("");
  const [id, setId] = useState("");
  const [idTouched, setIdTouched] = useState(false);
  const spec = offered.find((t) => t.name === template) ?? offered[0];
  const placesFor = (t: Template) => (t.in ? refOptions(state, t.in) : []);
  const places = placesFor(spec);
  const [place, setPlace] = useState(start.in);
  const taken = useMemo(() => new Set(state.entities.map((e) => e.id)), [state]);
  const named = spec.name !== "exit";
  const finalId = idTouched ? id : slug(name || spec.label.toLowerCase(), taken);
  const placeOk = !spec.in || places.some((p) => p.id === place) || (spec.offstage && place === "");
  const problem = !ID.test(finalId) ? "Ids use lower-case letters, digits, - and _, and start with a letter." : taken.has(finalId) ? `${finalId} is already taken.` : !placeOk ? "Choose where it goes." : "";
  const submit = () => !problem && onCreate({ template: spec.name, id: finalId, name: named ? name.trim() : "", in: spec.in ? place : "" });
  return (
    <div className="modal-bg" onMouseDown={onClose}>
      <div className="modal" onMouseDown={(e) => e.stopPropagation()} onKeyDown={(e) => e.key === "Escape" && onClose()} role="dialog" aria-modal="true" aria-label="New entity">
        <h2>New entity</h2>
        <div className="body" onKeyDown={(e) => { if (e.key === "Enter" && e.target instanceof HTMLInputElement) submit(); }}>
          <div className="kinds" role="group" aria-label="Template">
            {offered.map((t) => (
              <button key={t.name} className={t.name === spec.name ? "on" : ""} title={t.hint} onClick={() => { setTemplate(t.name); if (!placesFor(t).some((p) => p.id === place)) setPlace(""); }}>
                <Icon name={t.icon} />
                {t.label}
              </button>
            ))}
          </div>
          <p className="muted" style={{ margin: 0 }}>{spec.hint} A template is only a starting set of components; add or remove any later.</p>
          {named && (
            <div className="f"><label htmlFor="new-name">Name</label><input id="new-name" autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder={examples[spec.name] ?? "umbrella"} /></div>
          )}
          <div className="f"><label htmlFor="new-id">Id</label><input id="new-id" autoFocus={!named} className="mono" value={finalId} onChange={(e) => { setIdTouched(true); setId(e.target.value); }} /></div>
          {spec.in && (
            <div className="f">
              <label htmlFor="new-in">{spec.in_label}</label>
              <select id="new-in" value={place} onChange={(e) => setPlace(e.target.value)}>
                <option value="">{spec.offstage ? "Offstage (placed later by a rule)" : "— choose —"}</option>
                {places.map((p) => <option key={p.id} value={p.id}>{label(p)} · {p.id}</option>)}
              </select>
            </div>
          )}
          {spec.name === "exit" && <p className="muted">One exit entity is a two-way passage. Set its direction, target and way back in the inspector.</p>}
          {problem && <p className="muted" style={{ color: "var(--red)" }}>{problem}</p>}
        </div>
        <div className="foot">
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn pri" disabled={!!problem} onClick={submit}>Create {spec.label.toLowerCase()}</button>
        </div>
      </div>
    </div>
  );
}
