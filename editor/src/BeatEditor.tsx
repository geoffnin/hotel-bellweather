// The beat panel in the Story workspace: the beat itself, edited in place.
// A beat is intent: what happens, told as story; what in the world it
// happens through; and, if a playtest should track it, how one can tell it
// has happened. The raw fields stay under "Every field".
import { useState, type ReactNode } from "react";
import type { Entity, Moment, Schema, State } from "./api";
import { Commit, MessageFields, type Ctx } from "./fields";
import { Icon } from "./icons";
import { APPEND, edit, label } from "./model";
import { linkOwner, type Beat } from "./beatsmodel";
import { factName } from "./factsmodel";
import { refName } from "./relations";
import { refIcon } from "./Links";

type Path = (string | number)[];

const observeKinds = [
  { k: "", text: "Not tracked", hint: "Only the author's intent: playtests don't watch for it" },
  { k: "lobby", text: "Lobby", hint: "Players are in the lobby, before the game starts" },
  { k: "start", text: "Start", hint: "The game starts" },
  { k: "flag", text: "Flag", hint: "A flag is set" },
  { k: "enters", text: "Room", hint: "Someone walks into a room" },
  { k: "conditions", text: "States", hint: "Every state listed holds" },
] as const;

/** A link in words: an action or line by its label, anything else by name. */
export function linkName(ref: string, rows: Map<string, import("./api").EntityRow>, moments: Map<string, Moment>): string {
  const m = moments.get(ref);
  if (m) return m.label;
  if (ref.includes("#")) return `${refName(linkOwner(ref), rows)} · ${ref.split("#")[1]}`;
  return refName(ref, rows);
}

export function BeatEditor({ beat: b, state, schema, onChange, onGo, kicker, actions, observedHow, warnings, footer }: {
  beat: Beat;
  state: State;
  schema: Schema;
  onChange: (id: string, mutate: (e: Entity) => Entity) => void;
  /** Goes to what a link names. */
  onGo: (ref: string) => void;
  kicker: string;
  actions: ReactNode;
  /** How the world sets what marks the beat, under Observed when. */
  observedHow: ReactNode;
  warnings: string[];
  footer: ReactNode;
}) {
  const row = state.entities.find((r) => r.id === b.id);
  const raw = (row?.entity.beat ?? {}) as Record<string, unknown>;
  const set = (path: Path, value: unknown) => onChange(b.id, edit(["beat", ...path], value));
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  const moments = new Map(state.facts.moments.map((m) => [m.id, m]));
  const rooms = state.entities.filter((r) => r.components.includes("room"));
  const stateFacts = state.facts.facts.filter((f) => f.kind === "state");
  const o = b.observed;
  const kind = o.lobby ? "lobby" : o.start ? "start" : o.flag ? "flag" : o.enters ? "enters" : o.conditions.length ? "conditions" : "";
  const [rawOpen, setRawOpen] = useState(false);

  const observeAs = (k: string) => {
    if (k === kind) return;
    if (k === "") set(["observed"], undefined);
    else if (k === "lobby") set(["observed"], { lobby: true });
    else if (k === "start") set(["observed"], { start: true });
    else if (k === "flag") set(["observed"], { flag: state.flags[0] ?? "" });
    else if (k === "enters") set(["observed"], { enters: rooms[0]?.id ?? "" });
    else if (k === "conditions") {
      const f = stateFacts[0];
      set(["observed"], f ? { conditions: [{ entity: f.entity, state: f.id.split(".").slice(1).join(".") }] } : {});
    }
  };
  const ctx: Ctx = { schema, state, set: (path, value) => onChange(b.id, edit(path, value)) };

  // What a beat can link to, grouped as an author looks for it.
  const has = (c: string) => (r: (typeof state.entities)[number]) => r.components.includes(c);
  const others = state.entities.filter((r) => !r.components.includes("beat") && !r.components.includes("world"));
  const groups: [string, { ref: string; text: string }[]][] = [
    ["Actions, handlers and lines with an id", state.facts.moments.filter((m) => /#[a-z]/.test(m.id) && !m.id.includes("[")).map((m) => ({ ref: m.id, text: m.label }))],
    ["Places", others.filter(has("room")).map((r) => ({ ref: r.id, text: label(r, rows) }))],
    ["Things and people", others.filter((r) => !["room", "exit", "zone", "floor", "dock"].some((c) => r.components.includes(c))).map((r) => ({ ref: r.id, text: label(r, rows) || r.id }))],
    ["Ways between places", others.filter(has("exit")).map((r) => ({ ref: r.id, text: label(r, rows) }))],
    ["Story facts", state.facts.facts.map((f) => ({ ref: f.id, text: factName(f, rows) }))],
    ["Dialogue", state.dialogues.map((d) => ({ ref: "file:" + d, text: refName("file:" + d, rows) }))],
  ];

  return (
    <div className="beated">
      <header className="behead">
        <span className="k">{kicker}</span>
        <div className="btitle">
          <Commit value={b.title} onCommit={(v) => onChange(b.id, edit(["name", "value"], v))} a={{ "aria-label": "Beat title", placeholder: "Name the beat" }} />
        </div>
        <div className="row2">{actions}</div>
      </header>
      {warnings.length > 0 && (
        <div className="bwarn" role="status">
          {warnings.map((w) => <p key={w}><Icon name="warn" />{w}</p>)}
          <p className="muted">The world still loads and plays; this only matters to the story.</p>
        </div>
      )}

      <Section icon="fact" title="Story">
        <div className="bprose">
          <Commit long grow value={b.story} onCommit={(v) => set(["story", "value"], v)} a={{ "aria-label": "Story", placeholder: "What happens, told as story." }} />
        </div>
      </Section>

      <Section icon="link" title="Happens through">
        {b.links.length === 0 && <p className="bnote muted">What in the world makes this happen: the things, places and people, an action or a line. Linking them lets every workspace show this beat where it happens.</p>}
        <div className="chips blinks">
          {b.links.map((ref, i) => (
            <span key={ref + i} className="chip golink">
              <button className="lnk" onClick={() => onGo(ref)} title={`Go to ${linkName(ref, rows, moments)}`}>
                <Icon name={refIcon(ref, rows, schema)} />
                <span className="t">{linkName(ref, rows, moments)}</span>
              </button>
              <button className="x" aria-label={`Unlink ${linkName(ref, rows, moments)}`} onClick={() => set(["links", i], undefined)}><Icon name="x" /></button>
            </span>
          ))}
        </div>
        <select className="addsel" aria-label="Link the beat to something in the world" value="" onChange={(e) => e.target.value && set(["links", APPEND], e.target.value)}>
          <option value="">{b.links.length ? "+ link something else" : "+ link something in the world"}</option>
          {groups.map(([g, items]) => items.length > 0 && (
            <optgroup key={g} label={g}>
              {items.filter((x) => !b.links.includes(x.ref)).map((x) => <option key={x.ref} value={x.ref}>{x.text}</option>)}
            </optgroup>
          ))}
        </select>
      </Section>

      <Section icon="eye" title="Observed when">
        <div className="seg" role="group" aria-label="How a playtest tells the beat has happened">
          {observeKinds.map((r) => (
            <button key={r.k} className={kind === r.k ? "on" : ""} aria-pressed={kind === r.k} title={r.hint} onClick={() => observeAs(r.k)}>{r.text}</button>
          ))}
        </div>
        {kind === "" && <p className="bnote muted">Not tracked: a playtest can't tell when this happens. That's fine for a beat that is still only an idea.</p>}
        {kind === "lobby" && <p className="bnote">While players are in the lobby, waiting for the party.</p>}
        {kind === "start" && <p className="bnote">When the host starts the game.</p>}
        {kind === "flag" && (
          <label className="bfield">
            <span>Flag</span>
            <select value={o.flag} onChange={(e) => set(["observed", "flag"], e.target.value)}>
              {!state.flags.includes(o.flag) && <option value={o.flag}>{o.flag || "Choose a flag"}</option>}
              {state.flags.map((f) => <option key={f} value={f}>{f.replaceAll("-", " ")}</option>)}
            </select>
          </label>
        )}
        {kind === "enters" && (
          <label className="bfield">
            <span>Room</span>
            <select value={o.enters} onChange={(e) => set(["observed", "enters"], e.target.value)}>
              {!rooms.some((r) => r.id === o.enters) && <option value={o.enters}>{o.enters || "Choose a room"}</option>}
              {rooms.map((r) => <option key={r.id} value={r.id}>{label(r)}</option>)}
            </select>
          </label>
        )}
        {kind === "conditions" && (
          <div className="bconds">
            {o.conditions.map((c, i) => (
              <div key={i} className="bline">
                {c.in ? (
                  <span className="bfixed">{label(rows.get(c.entity)) || c.entity} {c.unset ? "not " : ""}in {label(rows.get(c.in)) || c.in}</span>
                ) : (
                  <>
                    <select aria-label="State" value={`state:${c.entity}.${c.state}`} onChange={(e) => {
                      const id = e.target.value.slice(6);
                      const dot = id.indexOf(".");
                      set(["observed", "conditions", i], { entity: id.slice(0, dot), state: id.slice(dot + 1), ...(c.unset ? { unset: true } : {}) });
                    }}>
                      {!stateFacts.some((f) => f.id === `state:${c.entity}.${c.state}`) && <option value={`state:${c.entity}.${c.state}`}>{c.entity}.{c.state}</option>}
                      {stateFacts.map((f) => <option key={f.id} value={f.id}>{factName(f, rows)}</option>)}
                    </select>
                    <button className={`tog ${c.unset ? "on" : ""}`} aria-pressed={c.unset} title="Holds when it is unset instead" onClick={() => set(["observed", "conditions", i, "unset"], c.unset ? undefined : true)}>not</button>
                  </>
                )}
                <button className="iconbtn brem" title="Remove this condition" aria-label="Remove this condition" onClick={() => set(["observed", "conditions", i], undefined)}><Icon name="x" /></button>
              </div>
            ))}
            {stateFacts.length > 0 && (
              <button className="badd" onClick={() => {
                const f = stateFacts[0];
                set(["observed", "conditions", APPEND], { entity: f.entity, state: f.id.split(".").slice(1).join(".") });
              }}><Icon name="plus" />Add a state</button>
            )}
          </div>
        )}
        {observedHow}
      </Section>

      <details className="fold" open={rawOpen} onToggle={(e) => setRawOpen((e.target as HTMLDetailsElement).open)}>
        <summary><span className="k">Every field</span></summary>
        {rawOpen && (
          <div className="comp" style={{ borderTop: 0, padding: "8px 0 0" }}>
            <MessageFields message={schema.components.find((c) => c.name === "beat")!.message} value={raw} path={["beat"]} ctx={ctx} />
          </div>
        )}
      </details>
      {footer}
    </div>
  );
}

function Section({ icon, title, children }: { icon: string; title: string; children: ReactNode }) {
  return (
    <section className="bsec">
      <h3><Icon name={icon} />{title}</h3>
      {children}
    </section>
  );
}
