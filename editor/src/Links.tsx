// The links of one object, read from the relationship index: what it does
// to the world, the story state it touches, where it is and what it names.
// Every chip goes to the object at the other end, so a link can be
// followed from any workspace and Back returns.
import { useMemo, useState } from "react";
import type { EntityRow, Schema, State } from "./api";
import { Icon } from "./icons";
import { iconOf } from "./model";
import { linksIn, refKind, refName, type LinkGroup } from "./relations";
import { beatLabel, beatOfFact, readBeats } from "./beatsmodel";

const MANY = 8;

/** The icon of the object a ref names. */
export function refIcon(ref: string, rows: Map<string, EntityRow>, schema: Schema): string {
  const r = rows.get(ref.split("#")[0]);
  if (ref.includes("#")) return ref.startsWith("file:") ? "speech" : "hand";
  if (r) return iconOf(r, schema);
  if (ref.startsWith("file:")) return "speech";
  return ref.startsWith("item:") ? "item" : ref.startsWith("flag:") ? "flag" : "fact";
}
const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** onGo gets the ref of the object to go to; onFollow, when given, offers
 * to follow the thread from this object in Logic. */
export function Links({ state, schema, of, onGo, onFollow, narrow }: { state: State; schema: Schema; of: string; onGo: (ref: string) => void; onFollow?: (ref: string) => void; narrow?: boolean }) {
  const rows = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state.entities]);
  const beats = useMemo(() => readBeats(state.entities).all, [state.entities]);
  const groups = useMemo(() => linksIn(state, of), [state, of]);
  const [open, setOpen] = useState<Record<string, boolean>>({});
  if (!groups.length) return null;
  const icon = (ref: string) => refIcon(ref, rows, schema);
  const chip = (ref: string, via: string | undefined, key: string) => {
    const kind = refKind(ref, rows);
    const b = kind === "fact" ? beatOfFact(ref, beats) : undefined;
    const how = via ? ` through ${refName(via, rows)}` : "";
    return (
      <button key={key} className={`chip golink ${kind} ${b ? "storybeat" : ""}`} onClick={() => onGo(b ? b.id : ref)} title={`Go to ${b ? beatLabel(b) : refName(ref, rows)}${how}`}>
        <Icon name={b ? "timeline" : icon(ref)} />
        <span className="t">{b ? beatLabel(b) : refName(ref, rows)}</span>
        {via && <span className="via">· {refName(via, rows)}</span>}
      </button>
    );
  };
  const key = (g: LinkGroup) => `${g.out ? ">" : "<"}${g.kind}${g.words}`;
  return (
    <section className={`links ${narrow ? "narrow" : ""}`} aria-label="Links">
      <div className="sec">
        Links
        {onFollow && (
          <button className="lnk follow" onClick={() => onFollow(of)} title="See what this depends on and what it affects, a few steps out, in Logic">
            <Icon name="link" />Follow the thread
          </button>
        )}
      </div>
      <div className="lrows">
        {groups.map((g) => {
          const k = key(g);
          const all = open[k] || g.items.length <= MANY;
          const shown = all ? g.items : g.items.slice(0, MANY - 1);
          return (
            <div key={k} className={`lrow ${g.kind}`}>
              <span className="k">{cap(g.words)}</span>
              <span className="chips">
                {shown.map((i) => chip(i.ref, i.via, k + i.ref + (i.via ?? "")))}
                {!all && (
                  <button className="chip more" onClick={() => setOpen({ ...open, [k]: true })}>
                    {g.items.length - shown.length} more
                  </button>
                )}
              </span>
            </div>
          );
        })}
      </div>
    </section>
  );
}
