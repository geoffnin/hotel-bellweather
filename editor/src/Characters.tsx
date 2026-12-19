// The Characters workspace: who a character is (their profile), and a tone
// matrix of what they say about each topic, shown as 5×5 views. The author
// writes anchors; an AI writes variants and fills the points between, and
// a judge says how well each AI line fits its point, so doubtful ones come
// back to the author. A Matching tab tunes the local topic matcher the
// game server ships with.
import { useEffect, useMemo, useRef, useState } from "react";
import { api, type Calibration, type Entity, type Json, type State, type TopicCase, type TopicMatch, type AxisScore } from "./api";
import { Commit } from "./fields";
import { Icon } from "./icons";
import { label } from "./model";
import {
  counts, coverage, defaultAxes, defaultView, editAsks, editProfile, editSample, fromScores, nearest, pairs, pointWords, sheetBlocks,
  putFilled, readProfile, sampleAt, samplesOf, status, stepWord, steps, subjectKey, subjectLabel, subjects, unsure, viewPoints,
  type Axis, type Profile, type Subject, type Text, type View,
} from "./profilemodel";

type Change = (id: string, mutate: (e: Entity) => Entity, exact?: boolean) => void;

export function CharactersView({ state, sheet, id, onPick, onChange, onError, onShow }: {
  state: State;
  /** The markdown template a new profile starts from. */
  sheet: string;
  id: string;
  onPick: (id: string) => void;
  onChange: Change;
  onError: (text: string) => void;
  onShow: (id: string) => void;
}) {
  const people = state.entities.filter((r) => r.components.includes("speech"));
  const row = people.find((r) => r.id === id) ?? people[0];
  // The topics the character's dialogue lines answer, so the matrix offers
  // them before any sample exists.
  const file = String(((row?.entity.speech as Json) ?? {}).dialogue ?? "");
  const [lineTopics, setLineTopics] = useState<Map<string, string[]>>(new Map());
  useEffect(() => {
    if (!file || !row) return;
    api.dialogue(file).then((r) => {
      const ts = [...new Set(((r.dialogue.lines as Json[]) ?? []).map((l) => String(l.topic ?? "")).filter(Boolean))];
      setLineTopics((m) => new Map(m).set(row.id, ts));
    }).catch(() => undefined);
  }, [file, row?.id]);
  const [tab, setTab] = useState<"profile" | "matrix" | "matching">("matrix");
  const names = useMemo(() => new Map(state.entities.map((r) => [r.id, label(r)])), [state.entities]);
  const name = (t: string) => names.get(t) ?? t;
  const p = readProfile(row?.entity);

  return (
    <>
      <section className="area" aria-label="Characters">
        <div className="ahead"><Icon name="npc" /><h2 className="h">Characters</h2></div>
        <div className="people">
          {people.map((r) => {
            const pr = readProfile(r.entity);
            const subs = pr ? subjects(pr, []) : [];
            const total = subs.reduce((n, s) => n + (pr ? counts(pr, s).anchors : 0), 0);
            const doubt = subs.reduce((n, s) => n + (pr ? counts(pr, s).unsure : 0), 0);
            return (
              <button key={r.id} className={`person${r.id === row?.id ? " on" : ""}`} onClick={() => onPick(r.id)}>
                <Icon name="npc" />
                <span className="nm">{label(r)}</span>
                <span className="meta">{pr ? `${total} anchor${total === 1 ? "" : "s"}${doubt ? ` · ${doubt} unsure` : ""}` : "no profile"}</span>
              </button>
            );
          })}
          {!people.length && <p className="hint">No one here can talk yet. Characters are entities with speech.</p>}
        </div>
      </section>
      {!row ? (
        <section className="area"><div className="empty">Add a character first.</div></section>
      ) : !p ? (
        <section className="area">
          <div className="empty">
            <p>{label(row)} has no profile yet.</p>
            <button className="btn" onClick={() => onChange(row.id, (e) => ({ ...e, profile: { sheet: { value: sheet }, axes: defaultAxes } }))}><Icon name="plus" />Start a profile</button>
          </div>
        </section>
      ) : (
        <CharacterPanes key={row.id} sheet={sheet} row={row.entity} p={p} tab={tab} onTab={setTab} name={name} onChange={onChange} onError={onError} onShow={onShow} lineTopics={lineTopics.get(row.id) ?? []} topics={state.entities.filter((r) => r.entity.name || r.components.includes("aliases")).map((r) => r.id)} />
      )}
    </>
  );
}

function CharacterPanes({ sheet, row, p, tab, onTab, name, onChange, onError, onShow, lineTopics, topics }: {
  sheet: string;
  row: Entity;
  p: Profile;
  tab: "profile" | "matrix" | "matching";
  onTab: (t: "profile" | "matrix" | "matching") => void;
  name: (id: string) => string;
  onChange: Change;
  onError: (t: string) => void;
  onShow: (id: string) => void;
  lineTopics: string[];
  topics: string[];
}) {
  // Topics picked with "+ Topic" that have no sample or ask yet.
  const [added, setAdded] = useState<string[]>([]);
  const subs = subjects(p, [...lineTopics, ...added]);
  const [subKey, setSubKey] = useState(subjectKey(subs.find((s) => s.topic === "key") ?? subs[2] ?? subs[0]));
  const sub = subs.find((s) => subjectKey(s) === subKey) ?? subs[0];
  const [view, setView] = useState<View>(() => defaultView(p.axes.length));
  const [cell, setCell] = useState<number[]>(() => Array(p.axes.length).fill(0));
  const [busy, setBusy] = useState("");
  // The player's line the Matching pane tries; n counts sends from the left.
  const [probe, setProbe] = useState({ line: "", n: 0 });
  const change = (mutate: (e: Entity) => Entity, exact = false) => onChange(row.id, mutate, exact);

  // Axes can change under a view; keep it in range.
  const n = p.axes.length;
  const v: View = view.hold.length === n && view.x < n && view.y < n ? view : defaultView(n);
  const at = cell.length === n ? cell : Array(n).fill(0);

  const fill = async (points: number[][]) => {
    setBusy(`Writing ${points.length} line${points.length === 1 ? "" : "s"}…`);
    try {
      const out = await api.fill({ entity: row.id, on: sub.on, topic: sub.topic, points });
      const ok = out.filled.filter((f) => !f.error);
      change((e) => putFilled(e, sub, ok.map((f) => ({ at: f.at, text: f.text as Text, fit: f.fit }))), true);
      const bad = out.filled.length - ok.length;
      if (bad) onError(`${bad} line${bad === 1 ? "" : "s"} couldn't be judged: ${out.filled.find((f) => f.error)?.error}`);
    } catch (e) {
      onError((e as Error).message);
    } finally {
      setBusy("");
    }
  };

  return (
    <>
      <section className="area chars" aria-label={`${name(row.id)}'s profile and tone matrix`}>
        <div className="ahead">
          <Icon name="npc" />
          <h2 className="h">{name(row.id)}</h2>
          <button className="link" onClick={() => onShow(row.id)}>{row.id}</button>
          <div className="tabs" role="tablist" style={{ marginLeft: "auto" }}>
            {(["profile", "matrix", "matching"] as const).map((t) => (
              <button key={t} role="tab" aria-selected={tab === t} className={tab === t ? "on" : ""} onClick={() => onTab(t)}>
                {t === "profile" ? "Profile" : t === "matrix" ? "Tone matrix" : "Matching"}
              </button>
            ))}
          </div>
        </div>
        {tab === "profile" && <ProfileSheet row={row} template={sheet} change={change} />}
        {tab === "matrix" && (
          <Matrix p={p} sub={sub} subs={subs} name={name} topics={topics} view={v} onView={setView} cell={at} onCell={setCell} onSub={(s) => { if (s.topic && !added.includes(s.topic)) setAdded([...added, s.topic]); setSubKey(subjectKey(s)); }} busy={busy} onFill={fill} />
        )}
        {tab === "matching" && <Matching row={row} p={p} name={name} topics={topics} subs={subs} change={change} onError={onError} probe={probe.line} onProbe={(line) => setProbe((q) => ({ line, n: q.n + 1 }))} />}
      </section>
      <section className="area" aria-label={tab === "matrix" ? "Point" : tab === "profile" ? "Tone axes" : "Try a player's line"}>
        {tab === "matrix" && <CellPanel row={row} p={p} sub={sub} at={at} name={name} change={change} onError={onError} onCell={setCell} onFill={fill} busy={busy} />}
        {tab === "profile" && <AxesPanel p={p} change={change} />}
        {tab === "matching" && <TryLine row={row} p={p} name={name} onError={onError} probe={probe} onGo={(s, c) => { setSubKey(subjectKey(s)); setCell(c); onTab("matrix"); }} />}
      </section>
    </>
  );
}

function ProfileSheet({ row, template, change }: { row: Entity; template: string; change: (m: (e: Entity) => Entity) => void }) {
  const md = String((((row.profile as Json) ?? {}).sheet as Text | undefined)?.value ?? "");
  const [reading, setReading] = useState(false);
  return (
    <div className="psheet">
      <div className="sheethead">
        <p className="hint">One markdown page: everything a writer needs to put words in their mouth. Players never see it; the AI reads it, without the grey hints, whenever it writes for them.</p>
        <div className="seg" role="tablist">
          <button role="tab" aria-selected={!reading} className={!reading ? "on" : ""} onClick={() => setReading(false)}>Edit</button>
          <button role="tab" aria-selected={reading} className={reading ? "on" : ""} onClick={() => setReading(true)}>Read</button>
        </div>
      </div>
      {reading ? (
        <div className="mdread">
          {sheetBlocks(md).map((b, i) => (b.kind === "heading" ? <h3 key={i}>{b.text}</h3> : b.kind === "hint" ? <p key={i} className="mdhint">{b.text}</p> : <p key={i}>{b.text}</p>))}
        </div>
      ) : (
        <Commit long grow mono value={md} a={{ "aria-label": "Profile", placeholder: "Who they are, how they talk, what they want…" }} onCommit={(v) => change((e) => editProfile(e, (j) => ({ ...j, sheet: { value: v } })))} />
      )}
      {!md.trim() && <button className="btn" onClick={() => change((e) => editProfile(e, (j) => ({ ...j, sheet: { value: template } })))}>Start from the template</button>}
    </div>
  );
}

/** The right pane beside the profile: the matrix's tone axes. */
function AxesPanel({ p, change }: { p: Profile; change: (m: (e: Entity) => Entity) => void }) {
  // Edits apply to the axes of the entity they're queued on, so two quick
  // edits don't undo each other.
  const setAxes = (mutate: (axes: Axis[]) => Axis[]) => change((e) => editProfile(e, (j) => ({ ...j, axes: mutate(readProfile(e)?.axes ?? []) })));
  return (
    <div className="cellp">
      <div className="ahead"><Icon name="sliders" /><h2 className="h">Tone axes</h2></div>
      <div className="cbody">
      <p className="hint">Each runs in five steps from one end to the other, with neutral in the middle. One to four axes; samples keep their steps in this order.</p>
      <table className="axes">
        <thead><tr><th>Axis</th><th>Low end</th><th>High end</th><th /></tr></thead>
        <tbody>
          {p.axes.map((a, i) => (
            <tr key={i}>
              <td><Commit value={a.id} a={{ "aria-label": "Axis id" }} onCommit={(v) => setAxes((axes) => axes.map((b, j) => (j === i ? { ...b, id: v } : b)))} /></td>
              <td><Commit value={a.low} a={{ "aria-label": "Low end" }} onCommit={(v) => setAxes((axes) => axes.map((b, j) => (j === i ? { ...b, low: v } : b)))} /></td>
              <td><Commit value={a.high} a={{ "aria-label": "High end" }} onCommit={(v) => setAxes((axes) => axes.map((b, j) => (j === i ? { ...b, high: v } : b)))} /></td>
              <td>{!p.samples.length && p.axes.length > 1 && <button className="ib" aria-label={`Remove ${a.id}`} onClick={() => setAxes((axes) => axes.filter((_, j) => j !== i))}><Icon name="x" /></button>}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {!p.samples.length && p.axes.length < 4 && <button className="btn" onClick={() => setAxes((axes) => [...axes, { id: `axis${axes.length + 1}`, low: "low", high: "high" }])}><Icon name="plus" />Add an axis</button>}
      {p.samples.length > 0 && <p className="hint">Axes can be added or removed while the matrix is empty; renaming is fine any time.</p>}
      </div>
    </div>
  );
}

const statusLabel: Record<string, string> = {
  anchor: "Anchor: the author's line",
  described: "Anchor: described, waiting for a line",
  marked: "Anchor wanted here",
  filled: "AI line",
  unsure: "AI line the judge doubts",
  suggested: "Suggested anchor point",
  empty: "Empty",
};

function Matrix({ p, sub, subs, name, topics, view: v, onView, cell, onCell, onSub, busy, onFill }: {
  p: Profile;
  sub: Subject;
  subs: Subject[];
  name: (id: string) => string;
  topics: string[];
  view: View;
  onView: (v: View) => void;
  cell: number[];
  onCell: (at: number[]) => void;
  onSub: (s: Subject) => void;
  busy: string;
  onFill: (points: number[][]) => void;
}) {
  const n = p.axes.length;
  const c = counts(p, sub);
  const pts = viewPoints(v);
  const empty = pts.filter((pt) => !sampleAt(p, sub, pt)?.line && !sampleAt(p, sub, pt)?.anchor);
  const doubts = unsure(p, sub);
  const ss = samplesOf(p, sub);
  const same = (a: number[], b: number[]) => a.every((x, i) => x === b[i]);
  const [adding, setAdding] = useState(false);
  return (
    <div className="matrix">
      <div className="subs" role="tablist" aria-label="Topic">
        {subs.map((s) => {
          const k = counts(p, s);
          return (
            <button key={subjectKey(s)} role="tab" aria-selected={subjectKey(s) === subjectKey(sub)} className={`chip${subjectKey(s) === subjectKey(sub) ? " on" : ""}`} onClick={() => onSub(s)}>
              {subjectLabel(s, name)}
              <span className="cnt">{k.anchors}{k.unsure ? <b className="warnc"> · {k.unsure}?</b> : null}</span>
            </button>
          );
        })}
        {adding ? (
          <select autoFocus aria-label="Add a topic" defaultValue="" onBlur={() => setAdding(false)} onChange={(e) => { setAdding(false); if (e.target.value) onSub({ on: "", topic: e.target.value }); }}>
            <option value="">Pick a topic…</option>
            {topics.filter((t) => !subs.some((s) => s.topic === t)).map((t) => <option key={t} value={t}>{name(t)}</option>)}
          </select>
        ) : (
          <button className="chip" onClick={() => setAdding(true)}><Icon name="plus" />Topic</button>
        )}
      </div>
      <div className="mhead">
        <span><b>{c.anchors}</b> anchors · <b>{c.filled}</b> AI lines{c.unsure ? <> · <b className="warnc">{c.unsure} unsure</b></> : null} · {c.points} points</span>
        <span className="sp" />
        {doubts.length > 0 && <button className="btn" onClick={() => onCell(doubts[0].at)}><Icon name="warn" />Review unsure ({doubts.length})</button>}
        <button className="btn" disabled={!!busy || !empty.length || !c.anchors} title={c.anchors ? "Write lines for this view's empty points, from the anchors near each" : "Write an anchor first"} onClick={() => onFill(empty)}>
          <Icon name="sparkle" />{busy || `Fill this view (${empty.length})`}
        </button>
      </div>
      <div className="mbody">
        <div className="mgridwrap">
          <div className="axpick">
            <label>Across <select value={v.x} onChange={(e) => { const x = Number(e.target.value); onView({ ...v, x, y: v.y === x ? v.x : v.y }); }}>{p.axes.map((a, i) => <option key={i} value={i}>{a.low} → {a.high}</option>)}</select></label>
            {n > 1 && <label>Down <select value={v.y} onChange={(e) => { const y = Number(e.target.value); onView({ ...v, y, x: v.x === y ? v.y : v.x }); }}>{p.axes.map((a, i) => <option key={i} value={i}>{a.high} → {a.low}</option>)}</select></label>}
            {p.axes.map((a, i) => i === v.x || i === v.y ? null : (
              <div key={i} className="hold" role="group" aria-label={`Hold ${a.id} at`}>
                <span>{a.id}</span>
                {steps.map((st) => <button key={st} aria-pressed={v.hold[i] === st} className={v.hold[i] === st ? "on" : ""} title={stepWord(a, st)} onClick={() => onView({ ...v, hold: v.hold.map((h, j) => (j === i ? st : h)) })}>{st > 0 ? `+${st}` : st}</button>)}
              </div>
            ))}
          </div>
          <div className="mgrid" role="grid" aria-label="Tone matrix view">
            <div className="ylab">{v.y >= 0 ? <><span>{p.axes[v.y].high}</span><span>{p.axes[v.y].low}</span></> : null}</div>
            <div className="cells" style={{ gridTemplateRows: v.y >= 0 ? "repeat(5,1fr)" : "1fr" }}>
              {pts.map((pt, k) => {
                const s = sampleAt(p, sub, pt);
                const st = status(s, pt);
                const near = st === "empty" || st === "suggested" ? nearest(ss, pt) : undefined;
                const shade = near ? Math.min(1, near.distance / 3) : 0;
                return (
                  <button key={k} role="gridcell" aria-selected={same(pt, cell)} className={`mcell ${st}${same(pt, cell) ? " sel" : ""}`}
                    style={near ? { ["--gap" as string]: String(shade) } : undefined}
                    title={`${pointWords(p.axes, pt)}: ${statusLabel[st]}${near ? `; nearest line ${near.distance.toFixed(1)} steps away` : ""}${s?.line ? `\n${s.line.value}` : ""}`}
                    onClick={() => onCell(pt)}>
                    {s?.line ? <span className="txt">{s.line.value}</span> : s?.instruction ? <span className="txt ins">{s.instruction.value}</span> : st === "suggested" || st === "marked" ? <span className="mk">◇</span> : null}
                    {st === "unsure" && <span className="fitb">{Math.round((s?.fit ?? 0) * 100)}%</span>}
                  </button>
                );
              })}
            </div>
            <div />
            <div className="xlab"><span>{p.axes[v.x].low}</span><span>neutral</span><span>{p.axes[v.x].high}</span></div>
          </div>
          <div className="legend">
            <span><i className="lg anchor" />anchor</span><span><i className="lg described" />described</span><span><i className="lg filled" />AI line</span><span><i className="lg unsure" />unsure</span><span><i className="lg suggested" />◇ suggested anchor</span><span><i className="lg gap" />darker: further from any line</span>
          </div>
        </div>
        {n > 2 && (
          <div className="overview" aria-label="Every pair of axes">
            <div className="sec">All views</div>
            <p className="hint">Each map is two axes, summed over the others. Brighter cells have more lines. Click one to look along it.</p>
            {pairs(n).map(([a, b]) => {
              const g = coverage(p, sub, a, b);
              const on = (v.x === a && v.y === b) || (v.x === b && v.y === a);
              return (
                <button key={`${a}${b}`} className={`mini${on ? " on" : ""}`} onClick={() => onView({ ...v, x: a, y: b })} aria-label={`${p.axes[a].id} by ${p.axes[b].id}`}>
                  <div className="mg">{g.flat().map((x, i) => <i key={i} style={{ opacity: x ? 0.25 + 0.75 * Math.min(1, x * 5) : 0.06 }} />)}</div>
                  <span>{p.axes[a].id} × {p.axes[b].id}</span>
                </button>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}

function Bars({ axes, scores, target }: { axes: Axis[]; scores: AxisScore[]; target?: number[] }) {
  return (
    <div className="bars">
      {scores.map((s, i) => (
        <div key={s.axis} className="bar">
          <span className="an">{axes[i]?.low}</span>
          <div className="bt">
            {s.probabilities.map((pr, j) => <i key={j} className={target && target[i] === j - 2 ? "tg" : ""} style={{ height: `${Math.max(4, pr * 100)}%` }} title={`${stepWord(axes[i], j - 2)}: ${Math.round(pr * 100)}%`} />)}
            <b style={{ left: `${((s.at + 2) / 4) * 100}%` }} title={`mean ${s.at}`} />
          </div>
          <span className="an">{axes[i]?.high}</span>
        </div>
      ))}
    </div>
  );
}

function CellPanel({ row, p, sub, at, name, change, onError, onCell, onFill, busy }: {
  row: Entity;
  p: Profile;
  sub: Subject;
  at: number[];
  name: (id: string) => string;
  change: (m: (e: Entity) => Entity, exact?: boolean) => void;
  onError: (t: string) => void;
  onCell: (at: number[]) => void;
  onFill: (points: number[][]) => void;
  busy: string;
}) {
  const s = sampleAt(p, sub, at);
  const st = status(s, at);
  const [mode, setMode] = useState<"write" | "describe">(s?.instruction && !s.line ? "describe" : "write");
  const [verdict, setVerdict] = useState<{ of: string; axes: AxisScore[] }>();
  const [working, setWorking] = useState("");
  const key = at.join(",") + subjectKey(sub);
  // A judgment belongs to one line at one point; a late answer for another
  // point, or for the line before an edit, isn't shown.
  const judgedOf = `${key}|${s?.line?.value ?? ""}`;
  const judged = verdict?.of === judgedOf ? verdict.axes : undefined;
  useEffect(() => {
    setMode(s?.instruction && !s.line ? "describe" : "write");
    // Only when the point changes.
  }, [key]);
  const edit = (m: (j: Json) => Json, exact = false) => change((e) => editSample(e, sub, at, m), exact);
  const queue = unsure(p, sub);
  const next = () => {
    const rest = queue.filter((q) => q.at.join() !== at.join());
    if (rest.length) onCell(rest[0].at);
  };
  const variants = async () => {
    setWorking("Writing variants…");
    try {
      const out = await api.writeVariants({ entity: row.id, on: sub.on, topic: sub.topic, at, line: mode === "write" ? s?.line?.value ?? "" : "", instruction: mode === "describe" ? s?.instruction?.value ?? "" : "", count: Math.max(1, s?.variants || 3), avoid: s?.drafts.map((d) => d.value) ?? [] });
      edit((j) => ({ ...j, drafts: [...((j.drafts as Json[]) ?? []), ...out.drafts] }), true);
    } catch (e) {
      onError((e as Error).message);
    } finally {
      setWorking("");
    }
  };
  const judge = async () => {
    const t = s?.line?.value;
    if (!t) return;
    setWorking("Judging tone…");
    try {
      const of = judgedOf;
      const axes = (await api.judge(row.id, t)).axes;
      setVerdict({ of, axes });
    } catch (e) {
      onError((e as Error).message);
    } finally {
      setWorking("");
    }
  };
  const ai = s?.line?.provenance?.origin === "ORIGIN_AI";
  return (
    <div className="cellp">
      <div className="ahead"><Icon name="speech" /><h2 className="h">{subjectLabel(sub, name)}</h2><span className="dim">· {pointWords(p.axes, at)}</span></div>
      <div className="cbody">
        <div className="steps">
          {p.axes.map((a, i) => (
            <div key={a.id} className="stp">
              <span>{a.id}</span>
              <div role="group" aria-label={a.id}>
                {steps.map((x) => <button key={x} aria-pressed={at[i] === x} className={at[i] === x ? "on" : ""} title={stepWord(a, x)} onClick={() => onCell(at.map((y, j) => (j === i ? x : y)))}>{x > 0 ? `+${x}` : x}</button>)}
              </div>
              <em>{stepWord(a, at[i])}</em>
            </div>
          ))}
        </div>
        <div className={`stat ${st}`}>{statusLabel[st]}{s && !s.anchor && s.line ? ` · fit ${Math.round(s.fit * 100)}%` : ""}{s?.line?.provenance?.reviewed ? " · confirmed" : ""}</div>

        {st === "unsure" || (ai && !s?.anchor && !s?.line?.provenance?.reviewed) ? (
          <div className="review">
            <p className="q">Does this match what you meant here?</p>
            <blockquote>{s?.line?.value}</blockquote>
            <div className="row">
              <button className="btn" onClick={() => { edit((j) => ({ ...j, line: { ...(j.line as Json), provenance: { ...((j.line as Json).provenance as Json), reviewed: true } } }), true); next(); }}><Icon name="check" />Yes, keep it</button>
              <button className="btn" onClick={() => { edit((j) => ({ ...j, line: undefined, fit: undefined, anchor: true })); setMode("write"); }}><Icon name="x" />No, I'll write an anchor</button>
            </div>
            <p className="hint">No clears the line and makes this point an anchor for your own words.</p>
          </div>
        ) : null}

        <div className="seg" role="tablist">
          <button role="tab" aria-selected={mode === "write"} className={mode === "write" ? "on" : ""} onClick={() => setMode("write")}>Write the line</button>
          <button role="tab" aria-selected={mode === "describe"} className={mode === "describe" ? "on" : ""} onClick={() => setMode("describe")}>Describe it</button>
        </div>
        {mode === "write" ? (
          <Commit key={`${key}|line`} long grow value={s?.line?.value ?? ""} a={{ "aria-label": "Line", placeholder: "What they say at this point, in their words." }} onCommit={(v) => edit((j) => ({ ...j, line: { value: v }, anchor: true, fit: undefined }))} />
        ) : (
          <Commit key={`${key}|do`} long grow value={s?.instruction?.value ?? ""} a={{ "aria-label": "Description", placeholder: "What the line should do: annoyed, he refuses the key but pretends to look for it." }} onCommit={(v) => edit((j) => ({ ...j, instruction: { value: v }, anchor: true }))} />
        )}
        <div className="row">
          <label className="vn">AI variants <input type="number" min={0} max={10} value={s?.variants ?? 0} onChange={(e) => edit((j) => ({ ...j, variants: Math.max(0, Math.min(10, Number(e.target.value) || 0)) }))} /></label>
          <button className="btn" disabled={!!working || !(s?.variants ?? 0) || !(mode === "write" ? s?.line : s?.instruction)} onClick={variants}><Icon name="sparkle" />{working === "Writing variants…" ? working : "Write variants"}</button>
        </div>
        {s && !s.anchor && !s.line && <button className="btn" onClick={() => edit((j) => ({ ...j, anchor: true }))}>Mark as an anchor</button>}
        {!s?.line && !s?.anchor && <button className="btn" disabled={!!busy} onClick={() => onFill([at])}><Icon name="sparkle" />{busy || "Fill from nearby anchors"}</button>}
        {s?.anchor && !s.line && !s.instruction && <button className="btn" onClick={() => edit((j) => ({ ...j, anchor: false }))}>Unmark</button>}

        {s?.drafts.length ? (
          <>
            <div className="sec">Variants</div>
            {s.drafts.map((d, i) => (
              <div key={i} className="draft">
                <span>{d.value}</span>
                <button className="ib" title="Use as the line" aria-label="Use as the line" onClick={() => edit((j) => ({ ...j, line: { ...d, provenance: { ...d.provenance, reviewed: true } }, drafts: ((j.drafts as Json[]) ?? []).filter((_, k) => k !== i), anchor: true }), true)}><Icon name="check" /></button>
                <button className="ib" title="Drop" aria-label="Drop" onClick={() => edit((j) => ({ ...j, drafts: ((j.drafts as Json[]) ?? []).filter((_, k) => k !== i) }), true)}><Icon name="x" /></button>
              </div>
            ))}
          </>
        ) : null}

        {s?.line && (
          <>
            <div className="sec">Where the judge hears it<button className="link" style={{ marginLeft: "auto" }} disabled={!!working} onClick={judge}>{working === "Judging tone…" ? working : "Judge tone"}</button></div>
            {judged ? <><Bars axes={p.axes} scores={judged} target={at} /><p className="hint">Lands at {pointWords(p.axes, fromScores(judged).cell)}{fromScores(judged).cell.join() === at.join() ? ", where it is." : "; it's placed elsewhere."}</p></> : <p className="hint">Ask the judge where this line sits on each axis. The highlighted bar is this point's step.</p>}
          </>
        )}
        <p className="hint foot">Anchors are yours; points between are written by AI from the anchors near them and stay fixed text in the world. The judge runs only here in the editor.</p>
      </div>
    </div>
  );
}

/** The right pane beside Matching: one player's line, as the local
 * matcher and the judge read it. A test sentence clicked on the left lands
 * here too. */
function TryLine({ row, p, name, onError, onGo, probe }: {
  row: Entity;
  p: Profile;
  name: (id: string) => string;
  onError: (t: string) => void;
  onGo: (s: Subject, at: number[]) => void;
  probe: { line: string; n: number };
}) {
  const [phrase, setPhrase] = useState(probe.line);
  const [tried, setTried] = useState<{ line: string; m: TopicMatch; tone?: AxisScore[] }>();
  const [working, setWorking] = useState("");
  // Each try gets a number; an answer to an older try is dropped.
  const latest = useRef(0);
  const tryIt = async (line = phrase) => {
    if (!line.trim()) return;
    const n = ++latest.current;
    setTried(undefined);
    setWorking("Matching…");
    try {
      const m = await api.match(row.id, line);
      if (n !== latest.current) return;
      setTried({ line, m });
      try {
        const tone = (await api.judge(row.id, line, true)).axes;
        if (n === latest.current) setTried({ line, m, tone });
      } catch {
        // Tone needs a hosted judge; the match alone still helps.
      }
    } catch (e) {
      if (n === latest.current) onError((e as Error).message);
    } finally {
      if (n === latest.current) setWorking("");
    }
  };
  const lands = tried?.tone ? fromScores(tried.tone) : undefined;
  const landSub: Subject | undefined = tried?.m.matched ? { on: "", topic: tried.m.topic } : { on: "LINE_ON_ANYTHING", topic: "" };
  const hit = lands && landSub ? nearest(samplesOf(p, landSub), lands.exact) : undefined;
  useEffect(() => {
    if (!probe.n) return;
    setPhrase(probe.line);
    tryIt(probe.line);
  }, [probe.n]); // A new probe from the left runs at once.
  return (
    <div className="cellp">
      <div className="ahead"><Icon name="search" /><h2 className="h">Try a player's line</h2></div>
      <div className="cbody">
          <div className="row">
            <input className="grow" value={phrase} placeholder="where's the brass key, mate?" aria-label="A player's line" onChange={(e) => { setPhrase(e.target.value); latest.current++; setTried(undefined); setWorking(""); }} onKeyDown={(e) => e.key === "Enter" && tryIt()} />
            <button className="btn" disabled={!!working} onClick={() => tryIt()}>Match</button>
          </div>
          {tried && (
            <div className="tried">
              <div className={tried.m.matched ? "ok" : "no"}>
                {tried.m.matched ? <>About <b>{name(tried.m.topic)}</b></> : <>No topic: the fallback answers</>} · score {tried.m.score.toFixed(2)} {tried.m.matched ? "≥" : "<"} {tried.m.threshold.toFixed(2)}
              </div>
              <div className="dim">closest ask: “{tried.m.closest}”{tried.m.others.length ? ` · then ${tried.m.others.map((o) => `${name(o.topic)} ${o.score.toFixed(2)}`).join(", ")}` : ""}</div>
              {tried.tone && lands ? (
                <>
                  <Bars axes={p.axes} scores={tried.tone} />
                  <p className="hint">Their tone lands at {pointWords(p.axes, lands.cell)}. {hit ? <>Nearest line: <button className="link" onClick={() => onGo(landSub!, hit.sample.at)}>{pointWords(p.axes, hit.sample.at)}</button>, {hit.distance.toFixed(1)} steps away: “{hit.sample.line?.value}”</> : "No line there yet."}</p>
                  <p className="hint">Tone here comes from the hosted judge. A tone reader the server can ship is the next step.</p>
                </>
              ) : <p className="hint">With an AI key in Settings, the judge also reads their tone and finds the nearest line.</p>}
            </div>
          )}
        <p className="hint foot">Type a line, or click a test sentence on the left. Topic comes from the local matcher the server ships with; tone from the hosted judge, here in the editor only.</p>
      </div>
    </div>
  );
}

/** Test sentences edited but not yet saved, by character. They live
 * outside the Matching pane so a tab switch doesn't drop them. */
const unsavedCases = new Map<string, { cases: TopicCase[]; file: string }>();
window.addEventListener("beforeunload", (e) => {
  if (unsavedCases.size) e.preventDefault();
});

function Matching({ row, p, name, topics, subs, change, onError, probe, onProbe }: {
  row: Entity;
  p: Profile;
  name: (id: string) => string;
  topics: string[];
  subs: Subject[];
  change: (m: (e: Entity) => Entity) => void;
  onError: (t: string) => void;
  /** The line the right pane is matching, and how to send it one. */
  probe: string;
  onProbe: (line: string) => void;
}) {
  const kept = unsavedCases.get(row.id);
  const [cases, setCasesState] = useState<TopicCase[]>(kept?.cases ?? []);
  const [file, setFile] = useState(kept?.file ?? "");
  const [dirty, setDirty] = useState(!!kept);
  const [cal, setCal] = useState<Calibration>();
  const [working, setWorking] = useState("");
  useEffect(() => {
    if (unsavedCases.has(row.id)) return; // Unsaved edits win over the disk.
    api.topicCases(row.id).then((r) => { setCasesState(r.cases); setFile(r.file); setDirty(false); }).catch((e) => onError(e.message));
  }, [row.id, onError]);
  // Edits are kept outside the pane, so they outlive a tab switch and the
  // page warns before it closes with them unsaved.
  const setCases = (next: TopicCase[]) => {
    setCasesState(next);
    unsavedCases.set(row.id, { cases: next, file });
    setDirty(true);
  };
  const saveCases = async () => {
    const sent = cases;
    try {
      const r = await api.saveTopicCases(row.id, sent);
      // Edits made while saving stay unsaved.
      if (unsavedCases.get(row.id)?.cases !== sent) return;
      unsavedCases.delete(row.id);
      setCasesState(r.cases);
      setDirty(false);
    } catch (e) {
      onError((e as Error).message);
    }
  };
  const asked = p.asks.map((a) => a.topic);
  const topicSubs = subs.filter((s) => !s.on).map((s) => s.topic);
  const all = [...new Set([...asked, ...topicSubs])];
  const run = async () => {
    setWorking("Calibrating…");
    try {
      setCal(await api.calibrate(row.id, cases));
    } catch (e) {
      onError((e as Error).message);
    } finally {
      setWorking("");
    }
  };
  return (
    <div className="matching">
      <p className="hint">Players' words are matched to a topic by the small embedding model the game server ships with, so a server you hand out answers on its own. A line closer than the threshold to one of a topic's asks is about that topic; anything less matches nothing and gets the fallback.</p>
      <div className="twocol">
        <div>
          <div className="sec">Asks: what players say about each topic</div>
          {all.map((t) => {
            const says = p.asks.find((a) => a.topic === t)?.says ?? [];
            return (
              <div key={t} className="asks">
                <b>{name(t)}</b>
                <Commit long grow value={says.map((x) => x.value).join("\n")} a={{ "aria-label": `Asks about ${name(t)}`, placeholder: "One line per ask" }} onCommit={(v) => change((e) => editAsks(e, t, v.split("\n").map((x) => x.trim()).filter(Boolean).map((value) => says.find((x) => x.value === value) ?? { value })))} />
              </div>
            );
          })}
        </div>
        <div>
          <div className="sec">Test sentences <span className="dim" style={{ marginLeft: 6, textTransform: "none", letterSpacing: 0 }}>{file}</span></div>
          <p className="hint">Kept apart from the asks, so they test the matcher rather than repeat it. Add lines that must match a topic, and lines that must match nothing: gibberish, and lines that only mention a topic's words.</p>
          <div className="row">
            <button className="btn" onClick={() => setCases([...cases, { says: "", topic: "" }])}><Icon name="plus" />Sentence</button>
            <button className="btn" disabled={!dirty} onClick={saveCases}><Icon name="save" />Save sentences</button>
            <button className="btn" disabled={!!working || !cases.length} onClick={run}><Icon name="gauge" />{working === "Calibrating…" ? working : "Calibrate"}</button>
          </div>
          {cal && <Spread cal={cal} threshold={p.threshold} onUse={(t) => change((e) => editProfile(e, (j) => ({ ...j, topic_threshold: t, threshold_model: cal.model })))} />}
          {p.thresholdModel && <p className="hint">Threshold {p.threshold.toFixed(2)}, calibrated on {p.thresholdModel}.</p>}
          <table className="cases">
            <thead><tr><th>A player says</th><th>Must match</th><th>Got</th><th>Score</th><th /></tr></thead>
            <tbody>
              {cases.map((c, i) => {
                const r = cal?.results[i]?.says === c.says ? cal.results[i] : undefined;
                const pass = r && (c.topic ? r.got === c.topic && r.score >= p.threshold : !(r.score >= p.threshold));
                return (
                  <tr key={i} className={`${r ? (pass ? "pass" : "fail") : ""}${c.says && c.says === probe ? " on" : ""}`} onClick={(e) => { if (c.says && !(e.target as HTMLElement).closest("input,select,button,textarea")) onProbe(c.says); }}>
                    <td><Commit value={c.says} a={{ "aria-label": "Test sentence" }} onCommit={(v) => setCases(cases.map((x, j) => (j === i ? { ...x, says: v } : x)))} /></td>
                    <td><select value={c.topic} aria-label="Must match" onChange={(e) => setCases(cases.map((x, j) => (j === i ? { ...x, topic: e.target.value } : x)))}><option value="">nothing</option>{[...new Set([...all, ...topics.filter((t) => t === c.topic)])].map((t) => <option key={t} value={t}>{name(t)}</option>)}</select></td>
                    <td className="dim">{r ? (r.got ? name(r.got) : "—") : ""}</td>
                    <td className="num">{r ? r.score.toFixed(2) : ""}</td>
                    <td><button className="ib" aria-label="Remove" onClick={() => setCases(cases.filter((_, j) => j !== i))}><Icon name="x" /></button></td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}

/** The two groups' scores on one 0–1 line, the current threshold and the
 * suggested one. */
function Spread({ cal, threshold, onUse }: { cal: Calibration; threshold: number; onUse: (t: number) => void }) {
  const x = (v: number) => `${Math.max(0, Math.min(1, v)) * 100}%`;
  const range = (a: number[]) => (a.length ? `${Math.min(...a).toFixed(2)}–${Math.max(...a).toFixed(2)}` : "none");
  return (
    <div className="spread">
      <div className="track">
        {cal.match.map((v, i) => <i key={`m${i}`} className="m" style={{ left: x(v) }} title={`must match: ${v.toFixed(2)}`} />)}
        {cal.reject.map((v, i) => <i key={`r${i}`} className="r" style={{ left: x(v) }} title={`must not: ${v.toFixed(2)}`} />)}
        <b className="cur" style={{ left: x(threshold) }} title={`threshold now ${threshold}`} />
        <b className="sug" style={{ left: x(cal.suggested) }} title={`suggested ${cal.suggested}`} />
        <span className="t0">0</span><span className="t1">1</span>
      </div>
      <p><i className="dot m" /> must match a topic, and did: {range(cal.match)} ({cal.match.length}){cal.wrong ? <>; <b className="warnc">{cal.wrong} picked another topic</b>, which no threshold fixes</> : null}</p>
      <p><i className="dot r" /> must match nothing: {range(cal.reject)} ({cal.reject.length})</p>
      <p>Suggested threshold <b>{cal.suggested.toFixed(2)}</b>, with {cal.mistakes} mistake{cal.mistakes === 1 ? "" : "s"} on these sentences. <button className="btn" onClick={() => onUse(cal.suggested)}>Use {cal.suggested.toFixed(2)}</button></p>
    </div>
  );
}
