// The Story workspace: the world's story state as objects. Left, every fact
// (flag, entity state, thing carried); middle, a dependency chart of the
// moments that set facts and the moments that need them; right, the chosen
// fact or moment: what sets it, what reads it, and Try from here.
import { useEffect, useMemo, useRef, useState } from "react";
import type { Fact, Moment, State, TryFrom } from "./api";
import { Icon } from "./icons";
import { label } from "./model";
import { COL, NODE_H, factName, factWarning, momentKind, storyGraph, tryFact, tryMoment, type GraphNode } from "./factsmodel";

export interface StorySel {
  fact?: string;
  moment?: string;
}

const kindIcon: Record<string, string> = { flag: "flag", state: "fact", item: "item" };
const momentIcon: Record<string, string> = { action: "hand", exit: "exit", text: "copy", name: "npc", line: "speech", question: "speech", handler: "graph", activity: "graph", clock: "clock", button: "button", take: "item", engine: "rule" };

export function StoryView({ state, sel, onSel, onShow, onDialogue, onTry, onMap }: {
  state: State;
  sel: StorySel;
  onSel: (s: StorySel) => void;
  /** Shows an entity in the Data workspace. */
  onShow: (id: string) => void;
  /** Opens a dialogue file in the Dialogue workspace. */
  onDialogue: (file: string) => void;
  /** Starts a game from a setup in the Playtest workspace. */
  onTry: (from: TryFrom) => void;
  /** Shows where a fact matters on the Map. */
  onMap: (fact: string) => void;
}) {
  const [q, setQ] = useState("");
  const [all, setAll] = useState(false);
  const index = state.facts;
  const rows = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state.entities]);
  const facts = useMemo(() => new Map(index.facts.map((f) => [f.id, f])), [index]);
  const moments = useMemo(() => new Map(index.moments.map((m) => [m.id, m])), [index]);
  const graph = useMemo(() => storyGraph(index, rows, all), [index, rows, all]);
  const nodes = useMemo(() => new Map(graph.nodes.map((n) => [n.id, n])), [graph]);

  const groups: [string, Fact["kind"]][] = [["Flags", "flag"], ["Entity states", "state"], ["Things carried", "item"]];
  const shown = index.facts.filter((f) => !q || `${f.id} ${factName(f, rows)}`.toLowerCase().includes(q.toLowerCase()));

  // What the chosen fact or moment lights up in the chart.
  const lit = useMemo(() => {
    const out = new Set<string>();
    const id = sel.fact ?? sel.moment;
    if (!id) return out;
    out.add(id);
    out.add("text:" + id);
    for (const e of graph.edges) {
      if (e.from === id) out.add(e.to);
      if (e.to === id) out.add(e.from);
    }
    return out;
  }, [sel, graph]);

  // Bring the chosen fact or moment into view when it is chosen elsewhere.
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const id = sel.fact ?? sel.moment;
    const n = id ? nodes.get(id) : undefined;
    const el = box.current;
    if (!n || !el) return;
    const left = n.x - el.clientWidth / 2 + n.w / 2;
    const top = n.y - el.clientHeight / 2;
    if (n.x < el.scrollLeft || n.x + n.w > el.scrollLeft + el.clientWidth || n.y < el.scrollTop || n.y + NODE_H > el.scrollTop + el.clientHeight) {
      el.scrollTo({ left: Math.max(0, left), top: Math.max(0, top), behavior: "smooth" });
    }
  }, [sel, nodes]);

  const pickNode = (n: GraphNode) => onSel(n.kind === "moment" ? { moment: n.id } : { fact: n.fact ?? n.id });
  const fact = sel.fact ? facts.get(sel.fact) : undefined;
  const moment = sel.moment ? moments.get(sel.moment) : undefined;

  const open = (m: Moment) => (m.file ? onDialogue(m.file) : m.entity ? onShow(m.entity) : undefined);
  const momentRow = (id: string) => {
    const m = moments.get(id);
    if (!m) return null;
    const where = m.room && m.room !== m.entity ? label(rows.get(m.room)) || m.room : "";
    return (
      <div key={id} className={`mrow ${sel.moment === id ? "sel" : ""}`}>
        <button className="mbody" onClick={() => onSel({ moment: id })} title="Show this moment in the chart">
          <Icon name={momentIcon[m.kind] ?? "dots"} />
          <span className="n">{m.label}</span>
          <span className="muted">{[momentKind(m), where].filter(Boolean).join(" · ")}</span>
        </button>
        {(m.entity || m.file) && m.kind !== "engine" && (
          <button className="iconbtn" onClick={() => open(m)} title={m.file ? `Open ${m.file} in Dialogue` : `Show ${m.entity} in Data`} aria-label={m.file ? `Open ${m.file}` : `Show ${m.entity}`}>
            <Icon name="link" />
          </button>
        )}
      </div>
    );
  };
  const factChip = (id: string, how = "") => {
    const f = facts.get(id);
    return (
      <button key={how + id} className={`chip fact ${how} ${sel.fact === id ? "on" : ""}`} onClick={() => onSel({ fact: id })} title={how === "not" ? "Needs this unset" : undefined}>
        <Icon name={kindIcon[f?.kind ?? "flag"]} />
        {how === "not" && "not "}
        {f ? factName(f, rows) : id}
      </button>
    );
  };
  const section = (title: string, ids: string[], empty: string) => (
    <>
      <div className="sec">{title} · {ids.length}</div>
      <div className="mlist">{ids.length ? ids.map(momentRow) : <div className="muted pad">{empty}</div>}</div>
    </>
  );
  const tryButton = (from: TryFrom, what: string) => (
    <button className="btn pri" disabled={!!state.problem} onClick={() => onTry(from)} title={state.problem ? "The world doesn't load, so it can't be played" : `Start a game ${from.room ? `in ${label(rows.get(from.room)) || from.room} ` : ""}with ${what}`}>
      <Icon name="play" />
      Try from here
    </button>
  );
  const setupLine = (from: TryFrom) => (
    <p className="muted pad">
      Starts {from.room ? <>in <b>{label(rows.get(from.room)) || from.room}</b></> : "where the game starts"}
      {from.facts.length ? <> with {from.facts.map((f, i) => <span key={f}>{i ? ", " : ""}{facts.get(f) ? factName(facts.get(f)!, rows) : f}</span>)} set</> : " with nothing set"}
      {from.carry.length ? <>, carrying {from.carry.map((c) => label(rows.get(c)) || c).join(", ")}</> : null}. You can change this in Playtest.
    </p>
  );

  return (
    <>
      <div className="area">
        <div className="ahead"><Icon name="fact" /><span className="t">Facts</span><span className="r">{index.facts.length}</span></div>
        <label className="search">
          <Icon name="search" />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Find a fact" aria-label="Find a fact" />
        </label>
        <div className="abody tree" style={{ overflow: "auto" }}>
          {groups.map(([title, kind]) => {
            const list = shown.filter((f) => f.kind === kind);
            if (!list.length) return null;
            return (
              <div key={kind} role="group" aria-label={title}>
                <div className="row grp">{title}</div>
                {list.map((f) => {
                  const warn = factWarning(f);
                  return (
                    <button key={f.id} className={`row fact ${sel.fact === f.id ? "sel" : ""}`} onClick={() => onSel({ fact: f.id })} aria-pressed={sel.fact === f.id}>
                      <Icon name={kindIcon[f.kind]} className="c-fact" />
                      <span className="n">{factName(f, rows)}</span>
                      {warn && <Icon name="warn" className="warn" title={warn} />}
                      <span className="muted counts">{f.sets.length}→{f.reads.length + f.reads_not.length}</span>
                    </button>
                  );
                })}
              </div>
            );
          })}
          {!shown.length && <div className="empty">{index.facts.length ? "No fact matches." : "Nothing in this world sets or reads a flag or a state yet."}</div>}
        </div>
      </div>

      <div className="area storyws">
        <div className="ahead">
          <Icon name="timeline" />
          <span className="t">Story</span>
          <span className="hint muted" title="Left to right: what sets a fact, the fact, and what needs it">What sets each fact, and what needs it</span>
          <span className="r">
            <button className={`chip ${all ? "on" : ""}`} aria-pressed={all} onClick={() => setAll(!all)} title="Also show facts only their own entity uses, such as a radio's on and off">
              Local facts
            </button>
          </span>
        </div>
        <div className="abody graph" ref={box} style={{ overflow: "auto" }} onPointerDown={(e) => e.target === e.currentTarget && onSel({})}>
          {graph.nodes.length === 0 ? (
            <div className="empty">No story facts yet. A fact appears here once something sets a flag or a state and something else reads it.</div>
          ) : (
            <svg width={graph.width} height={graph.height} onPointerDown={(e) => e.target === e.currentTarget && onSel({})} role="group" aria-label="Story chart">
              <defs>
                <marker id="sarrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto"><path d="M0 0 8 4 0 8z" fill="context-stroke" /></marker>
              </defs>
              {graph.edges.map((e) => {
                const a = nodes.get(e.from)!;
                const b = nodes.get(e.to)!;
                const x1 = a.x + a.w, y1 = a.y + NODE_H / 2, x2 = b.x, y2 = b.y + NODE_H / 2;
                const bend = Math.max(40, Math.abs(x2 - x1) / 2);
                const d = e.back ? `M${x1} ${y1} C${x1 + 60} ${y1 - 70}, ${x2 - 60} ${y2 - 70}, ${x2} ${y2}` : `M${x1} ${y1} C${x1 + bend} ${y1}, ${x2 - bend} ${y2}, ${x2} ${y2}`;
                const on = lit.has(e.from) && lit.has(e.to) && (sel.fact === e.from || sel.fact === e.to || sel.moment === e.from || sel.moment === e.to || e.from === "text:" + sel.fact || e.to === "text:" + sel.fact);
                // Loops are drawn only for what is chosen: drawn always,
                // they cross the whole chart.
                if (e.back && !on) return null;
                return <path key={e.from + ">" + e.to + e.role} className={`sedge ${e.role} ${e.back ? "back" : ""} ${on ? "on" : ""}`} d={d} markerEnd="url(#sarrow)" />;
              })}
              {graph.nodes.map((n) => {
                const on = n.kind === "moment" ? sel.moment === n.id : n.kind === "fact" && sel.fact === n.id;
                const dim = lit.size > 0 && !lit.has(n.id);
                return (
                  <g key={n.id} className={`snode ${n.kind} t-${n.type} ${on ? "sel" : ""} ${dim ? "dim" : ""}`} transform={`translate(${n.x} ${n.y})`}
                    role="button" tabIndex={0} aria-label={`${n.label}, ${n.sub || n.type}`}
                    onPointerDown={(e) => { e.stopPropagation(); pickNode(n); }}
                    onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pickNode(n); } }}>
                    <title>{n.warn ? `${n.label} · ${n.warn}` : n.label}</title>
                    <rect width={n.w} height={NODE_H} rx={n.kind === "fact" ? NODE_H / 2 : 8} />
                    <foreignObject x={10} y={12} width={16} height={16}>
                      <Icon name={n.kind === "fact" ? kindIcon[n.type] : n.kind === "text" ? "copy" : momentIcon[n.type] ?? "dots"} />
                    </foreignObject>
                    <text x={31} y={n.sub ? 17 : 24} className="lname">{clip(n.label, n.kind === "fact" ? 18 : 22)}</text>
                    {n.sub && <text x={31} y={31} className="lsub">{clip(n.sub, 26)}</text>}
                    {n.warn && <circle cx={n.w - 10} cy={10} r={4} className="swarn" />}
                  </g>
                );
              })}
            </svg>
          )}
        </div>
        <div className="legend muted">
          <span><i className="lk sets" />sets</span>
          <span><i className="lk clears" />clears</span>
          <span><i className="lk reads" />needs</span>
          <span><i className="lk reads_not" />needs unset</span>
          <span><i className="lk back" />loops back</span>
          <span className="grow" />
          <span>{graph.nodes.filter((n) => n.kind === "fact").length} of {index.facts.length} facts · {Math.ceil(graph.width / COL)} steps deep</span>
        </div>
      </div>

      <div className="area insp storyinsp">
        {fact ? (
          <div style={{ overflow: "auto" }}>
            <div className="ent">
              <div className="ic"><Icon name={kindIcon[fact.kind]} className="c-fact" /></div>
              <div>
                <div className="nm">{factName(fact, rows)}</div>
                <div className="id mono">{fact.id}</div>
              </div>
            </div>
            <p className="pad">
              {fact.kind === "flag" ? "A flag: true for the whole party once set." : fact.kind === "state" ? <>A state of <button className="ref" onClick={() => onShow(fact.entity!)}>{label(rows.get(fact.entity!)) || fact.entity}</button>, shared by the party.</> : <>Whether a player carries <button className="ref" onClick={() => onShow(fact.entity!)}>{label(rows.get(fact.entity!)) || fact.entity}</button>.</>}
              {fact.engine && <> The engine: {fact.engine}.</>}
            </p>
            {factWarning(fact) && <p className="pad warnline"><Icon name="warn" />{factWarning(fact)}</p>}
            {section("Set by", fact.sets, "Nothing sets it.")}
            {fact.clears.length > 0 && section("Cleared by", fact.clears, "")}
            {section("Needed by", fact.reads, "Nothing needs it.")}
            {fact.reads_not.length > 0 && section("Needs it unset", fact.reads_not, "")}
            <div className="sec">Try it</div>
            {setupLine(tryFact(fact.id, index))}
            <div className="pad row2">
              {tryButton(tryFact(fact.id, index), "this fact set")}
              <button className="btn" onClick={() => onMap(fact.id)} title="Ring the rooms where this fact is set or needed"><Icon name="map" />Show on map</button>
            </div>
          </div>
        ) : moment ? (
          <div style={{ overflow: "auto" }}>
            <div className="ent">
              <div className="ic"><Icon name={momentIcon[moment.kind] ?? "dots"} /></div>
              <div>
                <div className="nm">{moment.label}</div>
                <div className="id mono">{moment.file ? `${moment.file} · ${moment.path}` : moment.path ? `${moment.entity} · ${moment.path}` : momentKind(moment)}</div>
              </div>
            </div>
            {(moment.entity || moment.file) && moment.kind !== "engine" && (
              <p className="pad">
                <button className="ref" onClick={() => open(moment)}><Icon name="link" />{moment.file ? `Open ${moment.file.split("/").pop()} in Dialogue` : `Edit ${label(rows.get(moment.entity!)) || moment.entity} in Data`}</button>
              </p>
            )}
            {[["Needs", moment.reads, ""], ["Needs unset", moment.reads_not, "not"], ["Sets", moment.sets, ""], ["Clears", moment.clears, ""]].map(([title, list, how]) =>
              (list as string[]).length ? (
                <div key={title as string}>
                  <div className="sec">{title as string}</div>
                  <div className="chips pad">{(list as string[]).map((f) => factChip(f, how as string))}</div>
                </div>
              ) : null,
            )}
            {moment.kind !== "engine" && (
              <>
                <div className="sec">Try it</div>
                {setupLine(tryMoment(moment.id, index))}
                <div className="pad">{tryButton(tryMoment(moment.id, index), "everything it needs set")}</div>
              </>
            )}
          </div>
        ) : (
          <div className="empty">
            Choose a fact on the left or a box in the chart to see what sets it and what needs it. Try from here starts a game right before that moment.
          </div>
        )}
      </div>
    </>
  );
}

function clip(s: string, n: number) {
  return s.length > n ? s.slice(0, n - 1) + "…" : s;
}
