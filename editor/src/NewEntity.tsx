import { useMemo, useState } from "react";
import type { EntityRow, Kind, State } from "./api";
import { Icon, kindIcon } from "./icons";
import { ID, kindNames, label, slug } from "./model";

const kinds: { kind: Kind; in: Kind[]; inLabel: string; optional?: boolean }[] = [
  { kind: "room", in: ["zone"], inLabel: "Zone" },
  { kind: "item", in: ["room"], inLabel: "Starts in", optional: true },
  { kind: "npc", in: ["room"], inLabel: "Starts in", optional: true },
  { kind: "exit", in: ["room"], inLabel: "Leads from" },
  { kind: "zone", in: [], inLabel: "" },
];

/** Picks a sensible kind and place from what is selected. */
export function defaults(selected: EntityRow | undefined): { kind: Kind; in: string } {
  if (!selected) return { kind: "room", in: "" };
  switch (selected.kind) {
    case "zone":
      return { kind: "room", in: selected.id };
    case "room":
      return { kind: "item", in: selected.id };
    case "item":
    case "npc":
      return { kind: selected.kind, in: ((selected.entity.location as { in?: string })?.in) ?? "" };
    case "exit":
      return { kind: "exit", in: ((selected.entity.exit as { from?: string })?.from) ?? "" };
    default:
      return { kind: "zone", in: "" };
  }
}

export function NewEntity({ state, selected, onCreate, onClose }: { state: State; selected?: EntityRow; onCreate: (req: { kind: Kind; id: string; name: string; in: string }) => void; onClose: () => void }) {
  const start = defaults(selected);
  const [kind, setKind] = useState<Kind>(start.kind);
  const [name, setName] = useState("");
  const [id, setId] = useState("");
  const [idTouched, setIdTouched] = useState(false);
  const spec = kinds.find((k) => k.kind === kind)!;
  const places = state.entities.filter((r) => (spec.in as string[]).includes(r.kind));
  const [place, setPlace] = useState(start.in);
  const taken = useMemo(() => new Set(state.entities.map((e) => e.id)), [state]);
  const finalId = idTouched ? id : slug(name || kindNames[kind].toLowerCase(), taken);
  const placeOk = places.some((p) => p.id === place) || (spec.optional && place === "") || spec.in.length === 0;
  const problem = !ID.test(finalId) ? "Ids use lower-case letters, digits, - and _, and start with a letter." : taken.has(finalId) ? `${finalId} is already taken.` : !placeOk ? `Choose where it goes.` : "";
  const submit = () => !problem && onCreate({ kind, id: finalId, name: kind === "exit" ? "" : name.trim(), in: spec.in.length ? place : "" });
  return (
    <div className="modal-bg" onMouseDown={onClose}>
      <div className="modal" onMouseDown={(e) => e.stopPropagation()} onKeyDown={(e) => e.key === "Escape" && onClose()} role="dialog" aria-modal="true" aria-label="New entity">
        <h2>New entity</h2>
        <div className="body" onKeyDown={(e) => { if (e.key === "Enter" && e.target instanceof HTMLInputElement) submit(); }}>
          <div className="kinds">
            {kinds.map((k) => (
              <button key={k.kind} className={k.kind === kind ? "on" : ""} onClick={() => { setKind(k.kind); if (!state.entities.some((r) => r.id === place && (k.in as string[]).includes(r.kind))) setPlace(""); }}>
                <Icon name={kindIcon[k.kind]} />
                {kindNames[k.kind]}
              </button>
            ))}
          </div>
          {kind !== "exit" && (
            <div className="f"><label htmlFor="new-name">Name</label><input id="new-name" autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder={kind === "room" ? "Boiler room" : kind === "npc" ? "The night porter" : kind === "zone" ? "Basement" : "umbrella"} /></div>
          )}
          <div className="f"><label htmlFor="new-id">Id</label><input id="new-id" autoFocus={kind === "exit"} className={`mono ${problem && finalId ? "" : ""}`} value={finalId} onChange={(e) => { setIdTouched(true); setId(e.target.value); }} /></div>
          {spec.in.length > 0 && (
            <div className="f">
              <label htmlFor="new-in">{spec.inLabel}</label>
              <select id="new-in" value={place} onChange={(e) => setPlace(e.target.value)}>
                <option value="">{spec.optional ? "Offstage (placed later by a rule)" : "— choose —"}</option>
                {places.map((p) => <option key={p.id} value={p.id}>{label(p)} · {p.id}</option>)}
              </select>
            </div>
          )}
          {kind === "exit" && <p className="muted">One exit entity is a two-way passage. Set its direction, target and way back in the inspector.</p>}
          {problem && <p className="muted" style={{ color: "var(--red)" }}>{problem}</p>}
        </div>
        <div className="foot">
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn pri" disabled={!!problem} onClick={submit}>Create {kindNames[kind].toLowerCase()}</button>
        </div>
      </div>
    </div>
  );
}
