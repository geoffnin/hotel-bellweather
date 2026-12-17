// The New entity dialog, after Godot's "Create New Node": search the
// templates, see what each one starts with, and create. The new entity goes
// under the selected one when it fits there, gets the template's name, and
// the hierarchy then offers an inline rename.
import { useEffect, useMemo, useRef, useState } from "react";
import type { EntityRow, NewEntityRequest, Schema, State, Template } from "./api";
import { Icon } from "./icons";
import { get, label, refAccepts, refOptions, slug, title } from "./model";

const RECENT = "world-editor.recent-templates";

function recent(): string[] {
  try {
    return JSON.parse(localStorage.getItem(RECENT) ?? "[]") as string[];
  } catch {
    return [];
  }
}

/** Where a new entity from this template goes: the selected entity if it
 * can hold it, else the nearest place up its location chain, else offstage
 * where allowed, else the first place that fits. "" means no place. */
export function placeFor(t: Template, selected: EntityRow | undefined, state: State): string {
  if (!t.in) return "";
  const accepts = refAccepts(t.in);
  const byId = new Map(state.entities.map((r) => [r.id, r]));
  const seen = new Set<string>();
  for (let cur = selected; cur && !seen.has(cur.id); ) {
    seen.add(cur.id);
    if (cur.components.some((c) => accepts.includes(c))) return cur.id;
    const up = (get(cur.entity, "location", "in") as string) || (get(cur.entity, "exit", "from") as string);
    cur = up ? byId.get(up) : undefined;
  }
  return t.offstage ? "" : (refOptions(state, t.in)[0]?.id ?? "");
}

export function NewEntity({ state, schema, selected, onCreate, onClose }: { state: State; schema: Schema; selected?: EntityRow; onCreate: (req: NewEntityRequest) => void; onClose: () => void }) {
  const offered = schema.templates.filter((t) => t.create);
  const [search, setSearch] = useState("");
  const recents = useMemo(() => recent().map((n) => offered.find((t) => t.name === n)).filter((t): t is Template => !!t), [offered]);
  const words = search.toLowerCase().split(/\s+/).filter(Boolean);
  // Best first, as in Godot: names that start with the search, then names
  // that contain it, then templates whose hint or components mention it.
  const rank = (t: Template) => {
    const l = t.label.toLowerCase();
    const q = search.trim().toLowerCase();
    return !q ? 0 : l.startsWith(q) ? 0 : l.includes(q) ? 1 : 2;
  };
  const matches = offered
    .filter((t) => words.every((w) => [t.label, t.name, t.hint, ...t.starts].some((s) => s.toLowerCase().includes(w))))
    .sort((a, b) => rank(a) - rank(b));
  const [pick, setPick] = useState(() => recents[0]?.name ?? (selected?.components.includes("room") ? "item" : selected?.components.includes("zone") ? "room" : offered[0]?.name));
  const [picked, setPicked] = useState(false);
  const spec = (search && !picked ? matches[0] : matches.find((t) => t.name === pick)) ?? matches[0];
  const byId = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state]);
  const taken = useMemo(() => new Set(state.entities.map((e) => e.id)), [state]);
  const place = spec ? placeFor(spec, selected, state) : "";
  const list = useRef<HTMLDivElement>(null);
  const bg = useRef<HTMLDivElement>(null);
  // A modal: make the rest of the page inert (no Tab, no screen reader),
  // and give focus back to where it was on close.
  useEffect(() => {
    const before = document.activeElement;
    const others = [...(bg.current?.parentElement?.children ?? [])].filter((el): el is HTMLElement => el !== bg.current && el instanceof HTMLElement && !el.inert);
    for (const el of others) el.inert = true;
    return () => {
      for (const el of others) el.inert = false;
      if (before instanceof HTMLElement && before.isConnected) before.focus();
    };
  }, []);
  useEffect(() => {
    list.current?.querySelector(".on")?.scrollIntoView({ block: "nearest" });
  }, [spec]);

  const create = (t: Template | undefined = spec) => {
    if (!t) return;
    localStorage.setItem(RECENT, JSON.stringify([t.name, ...recent().filter((n) => n !== t.name)].slice(0, 5)));
    const where = placeFor(t, selected, state);
    // Like Godot, a new one is named after its template; rename it next.
    // Exits take their label from their direction instead.
    const exit = t.name === "exit";
    onCreate({ template: t.name, id: slug(exit ? `${where || "new"}-exit` : t.label, taken), name: exit ? "" : t.label, in: where });
  };
  const move = (d: number) => {
    if (!matches.length) return;
    const i = Math.max(0, matches.findIndex((t) => t.name === spec?.name));
    setPick(matches[(i + d + matches.length) % matches.length].name);
    setPicked(true);
  };
  const row = (t: Template) => (
    <button key={t.name} role="option" aria-selected={t.name === spec?.name} className={`trow ${t.name === spec?.name ? "on" : ""}`} onClick={() => { setPick(t.name); setPicked(true); }} onDoubleClick={() => create(t)}>
      <Icon name={t.icon} />
      <span className="tl">{t.label}</span>
    </button>
  );
  const where = !spec?.in ? "Nowhere: it isn't placed in anything." : place ? `Under ${label(byId.get(place), byId)} (${place})` : spec.offstage ? "Offstage, until a rule places it" : "Nothing fits yet; choose a place in the inspector.";

  return (
    <div className="modal-bg" ref={bg} onMouseDown={onClose}>
      <div
        className="modal create"
        onMouseDown={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === "Escape") onClose();
          else if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); move(e.key === "ArrowDown" ? 1 : -1); }
          // Cancel and Create handle their own Enter.
          else if (e.key === "Enter" && !(e.target as HTMLElement).closest(".foot")) { e.preventDefault(); create(); }
        }}
        role="dialog"
        aria-modal="true"
        aria-label="Create new entity"
      >
        <h2>Create new entity</h2>
        <div className="cbody">
          <div className="cside">
            <div className="sec">Recent</div>
            {recents.length ? recents.map(row) : <div className="muted pad">Templates you use show up here.</div>}
          </div>
          <div className="cmain">
            <div className="qbar">
              <Icon name="search" />
              <input aria-label="Search templates" autoFocus placeholder="Search: room, portable, talk…" value={search} onChange={(e) => { setSearch(e.target.value); setPicked(false); }} spellCheck={false} />
            </div>
            <div className="sec">Templates</div>
            <div className="clist" role="listbox" aria-label="Templates" ref={list}>
              {matches.map(row)}
              {!matches.length && <div className="muted pad">No template matches.</div>}
            </div>
          </div>
        </div>
        {spec && (
          <div className="cdesc">
            <div><strong>{spec.label}.</strong> {spec.hint}</div>
            <div className="muted">Starts with: {spec.starts.length ? spec.starts.map(title).join(", ") : "no components"}. Add or remove any later.</div>
            <div className="muted">Goes: {where}</div>
          </div>
        )}
        <div className="foot">
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn pri" disabled={!spec} onClick={() => create()}>Create</button>
        </div>
      </div>
    </div>
  );
}
