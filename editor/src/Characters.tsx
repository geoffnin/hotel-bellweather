// The Characters workspace: who a character is (their profile), and a tone
// matrix of what they say about each topic, shown as 5×5 views. The author
// writes anchors; an AI writes variants and fills the points between, and
// a judge says how well each AI line fits its point, so doubtful ones come
// back to the author. A Matching tab tunes the local topic matcher the
// game server ships with.
import { type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { api, type Calibration, type CaseResult, type Entity, type Json, type State, type TopicCase, type TopicMatch, type AxisScore } from "./api";
import { Commit } from "./fields";
import { Icon } from "./icons";
import { label } from "./model";
import {
  counts, coverage, defaultAxes, defaultMargin, defaultView, editAsks, editOffTopic, editProfile, outcomeWords, scoreboard, editSample, fromScores, nearest, pairs, pointWords, sheetBlocks,
  putFilled, readProfile, sampleAt, samplesOf, status, stepWord, steps, subjectKey, subjectLabel, subjects, unsure, viewPoints,
  axisSuggestions, defaultInfluences, defaultMoods, moodSuggestions, pick,
  type Axis, type Influence, type Mood, type Profile, type Subject, type Text, type View,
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
            <button className="btn" onClick={() => onChange(row.id, (e) => ({ ...e, profile: { sheet: { value: sheet }, axes: defaultAxes, moods: defaultMoods, influences: defaultInfluences } }))}><Icon name="plus" />Start a profile</button>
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
  // The mood being tried: a step per dial; dials not set sit at rest.
  const [mood, setMood] = useState<Record<string, number>>({});
  // A sentence the "Say to" pane asked to keep as a test.
  const [queued, setQueued] = useState<Queued>();
  const change = (mutate: (e: Entity) => Entity, exact = false) => onChange(row.id, mutate, exact);

  // Axes can change under a view; keep it in range.
  const n = p.axes.length;
  const v: View = view.hold.length === n && view.x < n && view.y < n ? view : defaultView(n);
  const at = cell.length === n ? cell : Array(n).fill(0);
  // Shows a point: selects it and holds the other axes where it is.
  const goTo = (pt: number[]) => {
    setCell(pt);
    setView({ ...v, hold: v.hold.map((h, i) => (i === v.x || i === v.y ? h : pt[i])) });
  };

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
          <Matrix p={p} sub={sub} subs={subs} name={name} topics={topics} view={v} onView={setView} cell={at} onCell={setCell} onSub={(s) => { if (s.topic && !added.includes(s.topic)) setAdded([...added, s.topic]); setSubKey(subjectKey(s)); }} busy={busy} onFill={fill} picked={pick(p, mood).cell} strip={<MoodStrip p={p} mood={mood} onMood={setMood} onGo={goTo} />} />
        )}
        {tab === "matching" && <Matching row={row} p={p} name={name} topics={topics} subs={subs} change={change} onError={onError} probe={probe.line} onProbe={(line) => setProbe((q) => ({ line, n: q.n + 1 }))} queued={queued} />}
      </section>
      <section className="area" aria-label={tab === "matrix" ? "Point" : tab === "profile" ? "Tone axes" : `Say to ${name(row.id)}`}>
        {tab === "matrix" && <CellPanel row={row} p={p} sub={sub} at={at} name={name} change={change} onError={onError} onCell={setCell} onFill={fill} busy={busy} />}
        {tab === "profile" && <AxesPanel p={p} change={change} />}
        {tab === "matching" && <TryLine row={row} p={p} name={name} onError={onError} probe={probe} mood={mood} onMood={setMood} onGo={(s, c) => { setSubKey(subjectKey(s)); goTo(c); onTab("matrix"); }} onAdd={(c) => setQueued((q) => ({ c, n: (q?.n ?? 0) + 1 }))} />}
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

/** The right pane beside the profile: the line axes the matrix varies on,
 * the mood dials, and how the dials set the line axes. */
function AxesPanel({ p, change }: { p: Profile; change: (m: (e: Entity) => Entity) => void }) {
  // Every edit is applied to the entity it is queued on, so two quick
  // edits don't undo each other.
  const edit = (mutate: (q: Profile) => Partial<Pick<Profile, "axes" | "moods" | "influences">>) =>
    change((e) => editProfile(e, (j) => {
      const q = readProfile(e);
      return q ? { ...j, ...mutate(q) } : j;
    }));
  const setAxes = (mutate: (axes: Axis[]) => Axis[]) => edit((q) => ({ axes: mutate(q.axes) }));
  // A renamed axis or dial keeps its influences; a removed one drops them.
  const renameAxis = (i: number, id: string) => edit((q) => {
    const old = q.axes[i].id;
    return { axes: q.axes.map((b, j) => (j === i ? { ...b, id } : b)), influences: q.influences.map((f) => ({ ...f, axis: f.axis === old ? id : f.axis, player: f.player === old ? id : f.player })) };
  });
  const removeAxis = (i: number) => edit((q) => {
    const old = q.axes[i].id;
    return { axes: q.axes.filter((_, j) => j !== i), influences: q.influences.filter((f) => f.axis !== old && f.player !== old) };
  });
  const renameMood = (i: number, id: string) => edit((q) => {
    const old = q.moods[i].id;
    return { moods: q.moods.map((b, j) => (j === i ? { ...b, id } : b)), influences: q.influences.map((f) => ({ ...f, mood: f.mood === old ? id : f.mood })) };
  });
  const removeMood = (i: number) => edit((q) => {
    const old = q.moods[i].id;
    return { moods: q.moods.filter((_, j) => j !== i), influences: q.influences.filter((f) => f.mood !== old) };
  });
  const setMood = (i: number, m: Partial<Mood>) => edit((q) => ({ moods: q.moods.map((b, j) => (j === i ? { ...b, ...m } : b)) }));
  const setInfluence = (k: number, f: Partial<Influence>) => edit((q) => ({ influences: q.influences.map((g, j) => (j === k ? { ...g, ...f } : g)) }));
  const empty = !p.samples.length;
  const unique = (base: string, taken: string[]) => {
    let id = base;
    for (let n = 2; taken.includes(id); n++) id = `${base}${n}`;
    return id;
  };
  const stepSelect = (value: number, onChange: (v: number) => void, words: Axis, label: string) => (
    <select value={value} aria-label={label} onChange={(e) => onChange(Number(e.target.value))}>
      {steps.map((st) => <option key={st} value={st} title={stepWord(words, st)}>{st > 0 ? `+${st}` : st}</option>)}
    </select>
  );
  const sources = [...p.moods.map((m) => ({ key: `mood:${m.id}`, label: `mood: ${m.id}` })), ...p.axes.map((a) => ({ key: `player:${a.id}`, label: `player's ${a.id}` }))];
  return (
    <div className="cellp">
      <div className="ahead"><Icon name="sliders" /><h2 className="h">Tone and mood</h2></div>
      <div className="cbody">
        <div className="sec">Line tone</div>
        <p className="hint">The axes this character's lines vary on, each in five steps. Leave out what never changes for them: a clerk who never panics needs no panic axis, and no lines for it. One to four; more axes mean many more lines to write.</p>
        <table className="axes">
          <thead><tr><th>Axis</th><th>Low end</th><th>High end</th><th>Rests at</th><th /></tr></thead>
          <tbody>
            {p.axes.map((a, i) => (
              <tr key={i}>
                <td><Commit value={a.id} a={{ "aria-label": "Axis id" }} onCommit={(v) => renameAxis(i, v)} /></td>
                <td><Commit value={a.low} a={{ "aria-label": "Low end" }} onCommit={(v) => setAxes((axes) => axes.map((b, j) => (j === i ? { ...b, low: v } : b)))} /></td>
                <td><Commit value={a.high} a={{ "aria-label": "High end" }} onCommit={(v) => setAxes((axes) => axes.map((b, j) => (j === i ? { ...b, high: v } : b)))} /></td>
                <td>{stepSelect(a.rest, (v) => setAxes((axes) => axes.map((b, j) => (j === i ? { ...b, rest: v } : b))), a, `${a.id} rests at`)}</td>
                <td>{empty && p.axes.length > 1 && <button className="ib" aria-label={`Remove ${a.id}`} onClick={() => removeAxis(i)}><Icon name="x" /></button>}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {empty && p.axes.length < 4 ? (
          <div className="suggest">
            {axisSuggestions.filter((g) => !p.axes.some((a) => a.id === g.id)).map((g) => (
              <button key={g.id} className="chip" title={`${g.low} to ${g.high}`} onClick={() => setAxes((axes) => [...axes, g])}><Icon name="plus" />{g.id}</button>
            ))}
            <button className="chip" onClick={() => setAxes((axes) => [...axes, { id: unique("axis", axes.map((a) => a.id)), low: "low", high: "high", rest: 0 }])}><Icon name="plus" />Your own</button>
          </div>
        ) : !empty ? <p className="hint">Axes can be added or removed while the matrix is empty; renaming is fine any time.</p> : null}

        <div className="sec">Mood dials</div>
        <p className="hint">What the character feels, which moves during play and drifts back to rest. Dials don't have to match the line axes, so have as many as help. A fixed dial never moves.</p>
        <table className="axes moods">
          <thead><tr><th>Dial</th><th>Low end</th><th>High end</th><th>Rests at</th><th title="Never moves">Fixed</th><th /></tr></thead>
          <tbody>
            {p.moods.map((m, i) => (
              <tr key={i}>
                <td><Commit value={m.id} a={{ "aria-label": "Dial id" }} onCommit={(v) => renameMood(i, v)} /></td>
                <td><Commit value={m.low} a={{ "aria-label": "Low end" }} onCommit={(v) => setMood(i, { low: v })} /></td>
                <td><Commit value={m.high} a={{ "aria-label": "High end" }} onCommit={(v) => setMood(i, { high: v })} /></td>
                <td>{stepSelect(m.rest, (v) => setMood(i, { rest: v }), m, `${m.id} rests at`)}</td>
                <td><input type="checkbox" checked={m.fixed} aria-label={`${m.id} is fixed`} onChange={(e) => setMood(i, { fixed: e.target.checked })} /></td>
                <td><button className="ib" aria-label={`Remove ${m.id}`} onClick={() => removeMood(i)}><Icon name="x" /></button></td>
              </tr>
            ))}
          </tbody>
        </table>
        {p.moods.length < 8 && (
          <div className="suggest">
            {moodSuggestions.filter((g) => !p.moods.some((m) => m.id === g.id)).map((g) => (
              <button key={g.id} className="chip" title={`${g.low} to ${g.high}`} onClick={() => edit((q) => ({ moods: [...q.moods, g] }))}><Icon name="plus" />{g.id}</button>
            ))}
            <button className="chip" onClick={() => edit((q) => ({ moods: [...q.moods, { id: unique("mood", q.moods.map((m) => m.id)), low: "low", high: "high", rest: 0, fixed: false }] }))}><Icon name="plus" />Your own</button>
          </div>
        )}

        <div className="sec">How mood sets the tone</div>
        <p className="hint">Each line axis starts at its resting step. Every push adds its strength times its source: at full strength a source two steps up moves the line two steps; at half, one. Pushes from the player read the tone of what they said.</p>
        {p.axes.map((a) => (
          <div key={a.id} className="pushes">
            <div className="pa"><b>{a.id}</b> <span className="dim">rests {stepWord(a, a.rest)}</span></div>
            {p.influences.map((f, k) => f.axis !== a.id ? null : (
              <div key={k} className="push">
                <select aria-label="Pushed by" value={f.mood ? `mood:${f.mood}` : `player:${f.player}`} onChange={(e) => { const [kind, id] = e.target.value.split(":"); setInfluence(k, kind === "mood" ? { mood: id, player: "" } : { mood: "", player: id }); }}>
                  {sources.map((o) => <option key={o.key} value={o.key}>{o.label}</option>)}
                </select>
                <select aria-label="Strength" value={f.weight} onChange={(e) => setInfluence(k, { weight: Number(e.target.value) })}>
                  {[2, 1, -1, -2].map((w) => <option key={w} value={w}>{strength[w]}</option>)}
                </select>
                <button className="ib" aria-label="Remove push" onClick={() => edit((q) => ({ influences: q.influences.filter((_, j) => j !== k) }))}><Icon name="x" /></button>
              </div>
            ))}
            {sources.length > 0 && (
              <button className="link" onClick={() => edit((q) => {
                const used = new Set(q.influences.filter((f) => f.axis === a.id).map((f) => (f.mood ? `mood:${f.mood}` : `player:${f.player}`)));
                const free = sources.find((o) => !used.has(o.key));
                if (!free) return {};
                const [kind, id] = free.key.split(":");
                return { influences: [...q.influences, { axis: a.id, mood: kind === "mood" ? id : "", player: kind === "player" ? id : "", weight: 1 }] };
              })}><Icon name="plus" />Push</button>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}

const strength: Record<number, string> = { 2: "full", 1: "half", [-1]: "half, against", [-2]: "full, against" };

/** The character's mood right now, for trying the matrix: a step per dial.
 * Fixed dials sit at rest. Shows the point the mood picks. */
function MoodStrip({ p, mood, onMood, onGo }: { p: Profile; mood: Record<string, number>; onMood: (m: Record<string, number>) => void; onGo: (at: number[]) => void }) {
  if (!p.moods.length) return <p className="hint moodstrip">Add mood dials on the Profile tab to see which line a mood picks.</p>;
  const at = pick(p, mood).cell;
  return (
    <div className="moodstrip" role="group" aria-label="Mood now">
      <span className="ml">Mood now</span>
      {p.moods.map((m) => (
        <div key={m.id} className="hold" role="group" aria-label={`${m.id}`} title={m.fixed ? `${m.id} is fixed at ${stepWord(m, m.rest)}` : `${m.low} to ${m.high}`}>
          <span>{m.id}{m.fixed ? " (fixed)" : ""}</span>
          {steps.map((st) => {
            const on = (m.fixed ? m.rest : (mood[m.id] ?? m.rest)) === st;
            return <button key={st} disabled={m.fixed} aria-pressed={on} className={on ? "on" : ""} title={stepWord(m, st)} onClick={() => onMood({ ...mood, [m.id]: st })}>{st > 0 ? `+${st}` : st}</button>;
          })}
        </div>
      ))}
      <button className="link" onClick={() => onMood({})}>At rest</button>
      <span className="picks">Picks <button className="link" onClick={() => onGo(at)}>{pointWords(p.axes, at)}</button></span>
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

function Matrix({ p, sub, subs, name, topics, view: v, onView, cell, onCell, onSub, busy, onFill, picked, strip }: {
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
  /** The point the mood now picks, and the strip that sets the mood. */
  picked: number[];
  strip: ReactNode;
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
      {strip}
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
                  <button key={k} role="gridcell" aria-selected={same(pt, cell)} className={`mcell ${st}${same(pt, cell) ? " sel" : ""}${same(pt, picked) ? " picked" : ""}`}
                    style={near ? { ["--gap" as string]: String(shade) } : undefined}
                    title={`${pointWords(p.axes, pt)}: ${statusLabel[st]}${same(pt, picked) ? " · the mood now picks this" : ""}${near ? `; nearest line ${near.distance.toFixed(1)} steps away` : ""}${s?.line ? `\n${s.line.value}` : ""}`}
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
            <span><i className="lg anchor" />anchor</span><span><i className="lg described" />described</span><span><i className="lg filled" />AI line</span><span><i className="lg unsure" />unsure</span><span><i className="lg suggested" />◇ suggested anchor</span><span><i className="lg gap" />darker: further from any line</span><span><i className="lg picked" />the mood now</span>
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

/** A test sentence waiting to join the list, sent from the right pane. */
type Queued = { c: TopicCase; n: number };

/** The right pane beside Matching: say a line to the character and see
 * what the local matcher heard, by how much, and what the character
 * answers. A test sentence clicked on the left lands here too. */
function TryLine({ row, p, name, onError, onGo, probe, mood, onMood, onAdd }: {
  row: Entity;
  p: Profile;
  name: (id: string) => string;
  onError: (t: string) => void;
  onGo: (s: Subject, at: number[]) => void;
  probe: { line: string; n: number };
  mood: Record<string, number>;
  onMood: (m: Record<string, number>) => void;
  onAdd: (c: TopicCase) => void;
}) {
  const [phrase, setPhrase] = useState(probe.line);
  const [tried, setTried] = useState<{ line: string; m: TopicMatch; tone?: AxisScore[] }>();
  const [working, setWorking] = useState("");
  const [should, setShould] = useState("");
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
      setShould(m.outcome === "answer" ? `t:${m.topic}` : m.outcome === "clarify" ? "ask" : "none");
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
  const m = tried?.m;
  const lands = tried?.tone ? fromScores(tried.tone) : undefined;
  const landSub: Subject = m?.matched ? { on: "", topic: m.topic } : { on: "LINE_ON_ANYTHING", topic: "" };
  // The line the character says: the point their mood and the player's
  // tone pick, or the nearest line to it.
  const target = pick(p, mood, tried?.tone?.map((a) => a.at));
  const hit = tried && m?.outcome !== "clarify" ? nearest(samplesOf(p, landSub), target.cell) : undefined;
  useEffect(() => {
    if (!probe.n) return;
    setPhrase(probe.line);
    tryIt(probe.line);
  }, [probe.n]); // A new probe from the left runs at once.
  // Every score the line got, best first: topics, and the counter-example
  // or off-topic line if one beat them.
  const scored = m ? [
    ...(m.topic ? [{ topic: m.topic, score: m.score, example: m.closest }] : []),
    ...m.others,
    ...(m.blocked ? [{ topic: "", score: m.blockedScore ?? 0, example: m.blocked }] : []),
  ].sort((a, b) => b.score - a.score) : [];
  const second = m?.others[0];
  const add = () => {
    if (!tried) return;
    if (should === "ask") onAdd({ says: tried.line, topic: "", between: m?.choices ?? (m && second ? [m.topic, second.topic] : []) });
    else onAdd({ says: tried.line, topic: should.startsWith("t:") ? should.slice(2) : "" });
  };
  const topicsKnown = p.asks.filter((a) => a.says.length).map((a) => a.topic);
  return (
    <div className="cellp">
      <div className="ahead"><Icon name="speech" /><h2 className="h">Say to {name(row.id)}</h2></div>
      <div className="cbody">
        <div className="row">
          <input className="grow" value={phrase} placeholder="where's the brass key, mate?" aria-label={`What you say to ${name(row.id)}`} onChange={(e) => { setPhrase(e.target.value); latest.current++; setTried(undefined); setWorking(""); }} onKeyDown={(e) => e.key === "Enter" && tryIt()} />
          <button className="btn" disabled={!!working} onClick={() => tryIt()}>Say</button>
        </div>
        <p className="hint">Saying and asking are the same here: the words pick a topic, and mood and tone pick the line.</p>
        {tried && m && (
          <div className="tried">
            <div className={`verdict ${m.outcome}`}>
              {m.outcome === "answer" && <>Answers about <b>{name(m.topic)}</b></>}
              {m.outcome === "clarify" && <>Asks which you mean: <b>{(m.choices ?? []).map(name).join(" or ")}</b></>}
              {m.outcome === "none" && (m.blocked ? <>Doesn't take it up: an off-topic line or counter-example is closest</> : <>Doesn't follow: nothing reaches {m.threshold.toFixed(2)}</>)}
            </div>
            <div className="sec">What matched, by how much</div>
            <div className="scores">
              {scored.map((c, i) => (
                <div key={i} className={`sc${c.topic ? "" : " block"}${i === 0 ? " best" : ""}`}>
                  <span className="nm">{c.topic ? name(c.topic) : "not a topic"}</span>
                  <span className="bar" title={`threshold ${m.threshold.toFixed(2)}`}>
                    <i style={{ width: `${Math.max(0, Math.min(1, c.score)) * 100}%` }} />
                    <b style={{ left: `${m.threshold * 100}%` }} />
                  </span>
                  <span className="num">{c.score.toFixed(2)}</span>
                  <span className="ex dim">“{c.example}”</span>
                </div>
              ))}
            </div>
            {m.topic && second && (
              <p className="hint">
                {name(m.topic)} leads {name(second.topic)} by {m.margin.toFixed(2)}; within {m.marginMin.toFixed(2)} the character asks which you mean.
              </p>
            )}
            {tried.tone && lands ? (
              <>
                <div className="sec">Your tone</div>
                <Bars axes={p.axes} scores={tried.tone} />
                <p className="hint">Lands at {pointWords(p.axes, lands.cell)}. Tone comes from the hosted judge, here in the editor only.</p>
              </>
            ) : <p className="hint">With an AI key in Settings, the judge also reads your tone, which pushes the answer too.</p>}
            <div className="answer">
              <div className="sec">What {name(row.id)} says</div>
              {m.outcome === "clarify" ? (
                <p>{name(row.id)} asks whether you mean {(m.choices ?? []).map(name).join(" or ")}.</p>
              ) : (
                <>
                  <p>{m.outcome === "none" ? "The fallback" : `About ${name(m.topic)}`}, with this mood{tried.tone ? " and your tone" : ""}, at <button className="link" onClick={() => onGo(landSub, target.cell)}>{pointWords(p.axes, target.cell)}</button>.</p>
                  {hit ? (
                    <blockquote>
                      {hit.sample.line?.value}
                      {hit.distance > 0.01 && <span className="dim"> · nearest line, <button className="link" onClick={() => onGo(landSub, hit.sample.at)}>{pointWords(p.axes, hit.sample.at)}</button>, {hit.distance.toFixed(1)} steps away</span>}
                    </blockquote>
                  ) : <p className="hint">No line for this yet.</p>}
                </>
              )}
            </div>
            <div className="row addtest">
              <span>Keep as a test: it should</span>
              <select value={should} aria-label="What it should do" onChange={(e) => setShould(e.target.value)}>
                {[...new Set([...topicsKnown, ...(m.topic ? [m.topic] : [])])].map((t) => <option key={t} value={`t:${t}`}>answer {name(t)}</option>)}
                <option value="none">match nothing</option>
                {(m.choices || second) && <option value="ask">ask: {(m.choices ?? [m.topic, second!.topic]).map(name).join(" or ")}</option>}
              </select>
              <button className="btn" onClick={add}><Icon name="plus" />Add</button>
            </div>
          </div>
        )}
        <div className="sec">Mood now</div>
        <MoodStrip p={p} mood={mood} onMood={onMood} onGo={(at) => onGo(landSub, at)} />
        <p className="hint foot">Type a line, or click a test sentence on the left. The topic comes from the local matcher the server ships with.</p>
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

/** What the left list of the Matching tab can show. */
type Group = { kind: "topic"; topic: string } | { kind: "nothing" } | { kind: "confuse" };

const lines = (v: string, old: Text[]): Text[] => v.split("\n").map((x) => x.trim()).filter(Boolean).map((value) => old.find((x) => x.value === value) ?? { value });

function Matching({ row, p, name, topics, subs, change, onError, probe, onProbe, queued }: {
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
  /** A sentence the right pane asked to keep. */
  queued?: Queued;
}) {
  const kept = unsavedCases.get(row.id);
  const [cases, setCasesState] = useState<TopicCase[]>(kept?.cases ?? []);
  const [file, setFile] = useState(kept?.file ?? "");
  const [dirty, setDirty] = useState(!!kept);
  const [cal, setCal] = useState<{ cal: Calibration; idx: number[]; says: string[] }>();
  const [working, setWorking] = useState("");
  // The topics the matcher knows are those with examples or
  // counter-examples, plus any just added here and not yet given one.
  const [addedHere, setAddedHere] = useState<string[]>([]);
  const [adding, setAdding] = useState(false);
  const asked = p.asks.map((a) => a.topic);
  const all = [...new Set([...asked, ...addedHere])];
  // Topics the character has lines or matrix points about come first in
  // the add list, since players can't reach them without examples.
  const topicSubs = subs.filter((s) => !s.on).map((s) => s.topic);
  const offer = [...new Set([...topicSubs, ...topics])].filter((t) => !all.includes(t));
  const [group, setGroup] = useState<Group>(all.length ? { kind: "topic", topic: all.includes("key") ? "key" : all[0] } : { kind: "nothing" });
  // Sentences added in this view stay in it until another is picked, even
  // before they say anything.
  const [fresh, setFresh] = useState<TopicCase[]>([]);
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
  useEffect(() => {
    if (queued) setCases([...(unsavedCases.get(row.id)?.cases ?? cases), queued.c]);
  }, [queued?.n]); // Each keep from the right pane adds once.
  const saveCases = async () => {
    const sent = cases;
    try {
      const r = await api.saveTopicCases(row.id, sent.filter((c) => c.says.trim()));
      // Edits made while saving stay unsaved.
      if (unsavedCases.get(row.id)?.cases !== sent) return;
      unsavedCases.delete(row.id);
      setCasesState(r.cases);
      setDirty(false);
    } catch (e) {
      onError((e as Error).message);
    }
  };

  // The tests run on their own after any change to them or to what the
  // matcher matches against; the matcher is local, so this is cheap.
  const latest = useRef(0);
  const runKey = JSON.stringify([cases, p.asks, p.offTopic, p.threshold, p.margin]);
  useEffect(() => {
    const idx = cases.map((c, i) => (c.says.trim() ? i : -1)).filter((i) => i >= 0);
    if (!idx.length || !p.asks.some((a) => a.says.length)) { setCal(undefined); return; }
    const n = ++latest.current;
    const t = setTimeout(async () => {
      setWorking("Testing…");
      try {
        const out = await api.calibrate(row.id, idx.map((i) => cases[i]));
        if (n === latest.current) setCal({ cal: out, idx, says: idx.map((i) => cases[i].says) });
      } catch (e) {
        if (n === latest.current) onError((e as Error).message);
      } finally {
        if (n === latest.current) setWorking("");
      }
    }, 350);
    return () => clearTimeout(t);
  }, [runKey]);
  // Each case's latest result, if it is still the same sentence.
  const results = new Map<number, CaseResult>();
  cal?.idx.forEach((ci, k) => { if (cases[ci]?.says === cal.says[k]) results.set(ci, cal.cal.results[k]); });
  const board = scoreboard([...results.values()]);

  const inGroup = (c: TopicCase, i: number, g: Group): boolean => {
    if (fresh.includes(c)) return sameGroup(g, group);
    const r = results.get(i);
    if (g.kind === "confuse") return !!c.between?.length;
    if (g.kind === "nothing") return !c.topic && !c.between?.length;
    // A topic shows the sentences that must match it, should be asked
    // about it, and must-not sentences that came closest to it.
    return c.topic === g.topic || !!c.between?.includes(g.topic) || (!c.topic && !c.between?.length && r?.got === g.topic);
  };
  const tally = (g: Group) => {
    const rs = cases.map((c, i) => [c, i] as const).filter(([c, i]) => c.says && inGroup(c, i, g)).map(([, i]) => results.get(i)).filter(Boolean) as CaseResult[];
    return { pass: rs.filter((r) => r.pass).length, total: rs.length };
  };
  const pickGroup = (g: Group) => { setGroup(g); setFresh([]); };
  const addTopic = (t: string) => {
    setAdding(false);
    if (!t) return;
    setAddedHere([...addedHere, t]);
    pickGroup({ kind: "topic", topic: t });
  };
  // Removes a topic from matching: its examples, counter-examples and the
  // tests that name it. Its matrix lines stay.
  const removeTopic = (t: string) => {
    change((e) => editAsks(editAsks(e, t, [], "says"), t, [], "not"));
    setAddedHere(addedHere.filter((x) => x !== t));
    const next = cases
      .filter((c) => c.topic !== t)
      .map((c) => (c.between?.includes(t) ? { ...c, between: c.between.filter((x) => x !== t) } : c))
      .filter((c) => !c.between || c.between.length !== 1);
    if (next.length !== cases.length || next.some((c, i) => c !== cases[i])) setCases(next);
    const rest = all.filter((x) => x !== t);
    pickGroup(rest.length ? { kind: "topic", topic: rest[0] } : { kind: "nothing" });
  };
  const addCase = (c: TopicCase) => { setCases([...cases, c]); setFresh([...fresh, c]); };
  const editCase = (i: number, c: TopicCase) => {
    const old = cases[i];
    setCases(cases.map((x, j) => (j === i ? c : x)));
    if (fresh.includes(old)) setFresh(fresh.map((x) => (x === old ? c : x)));
  };

  const shown = cases.map((c, i) => [c, i] as const).filter(([c, i]) => inGroup(c, i, group));
  const margin = p.margin || defaultMargin;
  const g = group;
  return (
    <div className="matching">
      <Scoreboard board={board} working={working} n={cases.filter((c) => c.says.trim()).length} file={file} dirty={dirty} onSave={saveCases} threshold={p.threshold} margin={margin} cal={cal?.cal} change={change} />
      <div className="mgrid">
        <div className="tlist" role="list" aria-label="Topics">
          <div className="sec">Topics</div>
          {all.map((t) => {
            const a = p.asks.find((x) => x.topic === t);
            const s = tally({ kind: "topic", topic: t });
            return (
              <button key={t} role="listitem" className={`trow${g.kind === "topic" && g.topic === t ? " on" : ""}`} aria-pressed={g.kind === "topic" && g.topic === t} onClick={() => pickGroup({ kind: "topic", topic: t })}>
                <span className="nm">{name(t)}</span>
                <span className="meta">{a?.says.length ?? 0} ex{a?.not.length ? ` · ${a.not.length} counter` : ""}</span>
                <Pass {...s} />
              </button>
            );
          })}
          {adding ? (
            <select autoFocus aria-label="Add a topic" defaultValue="" onBlur={() => setAdding(false)} onChange={(e) => addTopic(e.target.value)}>
              <option value="">Pick a topic…</option>
              {offer.map((t) => <option key={t} value={t}>{name(t)}{topicSubs.includes(t) ? " (has lines)" : ""}</option>)}
            </select>
          ) : (
            <button className="btn addtopic" onClick={() => setAdding(true)} disabled={!offer.length}><Icon name="plus" />Topic</button>
          )}
          <div className="sec">Not a topic</div>
          <button role="listitem" className={`trow${g.kind === "nothing" ? " on" : ""}`} aria-pressed={g.kind === "nothing"} onClick={() => pickGroup({ kind: "nothing" })}>
            <span className="nm">Nothing</span>
            <span className="meta">gibberish, small talk{p.offTopic.length ? ` · ${p.offTopic.length} off-topic` : ""}</span>
            <Pass {...tally({ kind: "nothing" })} />
          </button>
          <button role="listitem" className={`trow${g.kind === "confuse" ? " on" : ""}`} aria-pressed={g.kind === "confuse"} onClick={() => pickGroup({ kind: "confuse" })}>
            <span className="nm">Should ask which</span>
            <span className="meta">lines that fit two topics</span>
            <Pass {...tally({ kind: "confuse" })} />
          </button>
        </div>
        <div className="tdetail">
          {g.kind === "topic" && (() => {
            const a = p.asks.find((x) => x.topic === g.topic);
            return (
              <>
                <div className="row">
                  <h3 className="grow">{name(g.topic)}</h3>
                  <button className="btn" onClick={() => removeTopic(g.topic)} title="Removes its examples, counter-examples and the tests that name it; its matrix lines stay"><Icon name="x" />Remove topic</button>
                </div>
                <div className="sec">Examples: what players say about it</div>
                <Commit long grow value={(a?.says ?? []).map((x) => x.value).join("\n")} a={{ "aria-label": `Examples for ${name(g.topic)}`, placeholder: "One line each: where's the key? / I lost my key" }} onCommit={(v) => change((e) => editAsks(e, g.topic, lines(v, a?.says ?? []), "says"))} />
                <div className="sec">Counter-examples: its words, but not about it</div>
                <Commit long grow value={(a?.not ?? []).map((x) => x.value).join("\n")} a={{ "aria-label": `Counter-examples for ${name(g.topic)}`, placeholder: "my grandfather collected brass keys" }} onCommit={(v) => change((e) => editAsks(e, g.topic, lines(v, a?.not ?? []), "not"))} />
                <p className="hint">A line closest to a counter-example gets the fallback, however high it scores.</p>
              </>
            );
          })()}
          {g.kind === "nothing" && (
            <>
              <h3>Nothing</h3>
              <div className="sec">Off-topic lines: about none of the topics</div>
              <Commit long grow value={p.offTopic.map((x) => x.value).join("\n")} a={{ "aria-label": "Off-topic lines", placeholder: "nice weather today" }} onCommit={(v) => change((e) => editOffTopic(e, lines(v, p.offTopic)))} />
              <p className="hint">Small talk the character shouldn't mistake for a topic. Gibberish needn't go here: it scores low and misses on its own. Lines that only mention a topic's words go under that topic's counter-examples.</p>
            </>
          )}
          {g.kind === "confuse" && (
            <>
              <h3>Should ask which</h3>
              <div className="row">
                <label htmlFor="margin">Ask which you mean when the top two topics are within</label>
                <input id="margin" className="narrow" type="number" min={0} max={0.5} step={0.01} value={margin} onChange={(e) => { const v = Number(e.target.value); if (v >= 0 && v <= 0.5) change((x) => editProfile(x, (j) => ({ ...j, topic_margin: v }))); }} />
              </div>
              <p className="hint">A line that fits two topics about as well, like “the bell by the key rack”, should make the character ask rather than guess.</p>
            </>
          )}
          <div className="sec">Test sentences</div>
          <table className="cases wide">
            <thead><tr><th>A player says</th><th>Should</th><th>Did</th><th>Score</th><th /></tr></thead>
            <tbody>
              {shown.map(([c, i]) => {
                const r = results.get(i);
                return (
                  <tr key={i} className={`${r ? (r.pass ? "pass" : "fail") : ""}${c.says && c.says === probe ? " on" : ""}`} onClick={(e) => { if (c.says && !(e.target as HTMLElement).closest("input,select,button,textarea")) onProbe(c.says); }}>
                    <td><Commit value={c.says} a={{ "aria-label": "Test sentence", placeholder: "What a player says" }} onCommit={(v) => editCase(i, { ...c, says: v })} /></td>
                    <td>
                      {c.between?.length || (g.kind === "confuse" && !c.topic) ? (
                        <span className="between">
                          ask:
                          {(c.between ?? []).map((t) => (
                            <button key={t} className="chip on" title="Remove" aria-label={`Remove ${name(t)}`} onClick={() => editCase(i, { ...c, between: c.between!.filter((x) => x !== t) })}>{name(t)} ×</button>
                          ))}
                          <select value="" aria-label="Add a topic it should ask about" onChange={(e) => e.target.value && editCase(i, { ...c, topic: "", between: [...(c.between ?? []), e.target.value] })}>
                            <option value="">+ topic</option>
                            {all.filter((t) => !c.between?.includes(t)).map((t) => <option key={t} value={t}>{name(t)}</option>)}
                          </select>
                        </span>
                      ) : (
                        <select value={c.topic} aria-label="Should match" onChange={(e) => editCase(i, { ...c, topic: e.target.value })}><option value="">match nothing</option>{[...new Set([...all, ...topics.filter((t) => t === c.topic)])].map((t) => <option key={t} value={t}>answer {name(t)}</option>)}</select>
                      )}
                    </td>
                    <td className={r && !r.pass ? "why" : "dim"}>{r ? outcomeWords(r, name, p.threshold) : ""}</td>
                    <td className="num">{r ? r.score.toFixed(2) : ""}</td>
                    <td><button className="ib" aria-label="Remove" onClick={() => setCases(cases.filter((_, j) => j !== i))}><Icon name="x" /></button></td>
                  </tr>
                );
              })}
              {!shown.length && <tr><td colSpan={5} className="hint">No test sentences here yet.</td></tr>}
            </tbody>
          </table>
          <div className="row">
            {g.kind === "topic" && (
              <>
                <button className="btn" onClick={() => addCase({ says: "", topic: g.topic })}><Icon name="plus" />Should answer {name(g.topic)}</button>
                <button className="btn" onClick={() => addCase({ says: "", topic: "" })}><Icon name="plus" />Mentions it, should match nothing</button>
              </>
            )}
            {g.kind === "nothing" && <button className="btn" onClick={() => addCase({ says: "", topic: "" })}><Icon name="plus" />Should match nothing</button>}
            {g.kind === "confuse" && <button className="btn" onClick={() => addCase({ says: "", topic: "", between: [] })}><Icon name="plus" />Should ask which</button>}
          </div>
          {g.kind === "topic" && <p className="hint">Kept apart from the examples, so they test the matcher rather than repeat it. Lines that must match nothing show here when this topic came closest.</p>}
        </div>
      </div>
    </div>
  );
}

function sameGroup(a: Group, b: Group): boolean {
  return a.kind === b.kind && (a.kind !== "topic" || a.topic === (b as { topic: string }).topic);
}

function Pass({ pass, total }: { pass: number; total: number }) {
  if (!total) return <span className="passn none">no tests</span>;
  return <span className={`passn ${pass === total ? "all" : "some"}`}>{pass}/{total}</span>;
}

/** How the test sentences do against what they expect, by kind, with the
 * threshold and the suggestion for it. */
function Scoreboard({ board, working, n, file, dirty, onSave, threshold, margin, cal, change }: {
  board: ReturnType<typeof scoreboard>;
  working: string;
  n: number;
  file: string;
  dirty: boolean;
  onSave: () => void;
  threshold: number;
  margin: number;
  cal?: Calibration;
  change: (m: (e: Entity) => Entity) => void;
}) {
  const tile = (title: string, t: { pass: number; total: number }, detail?: string) => (
    <div className={`tile ${t.total && t.pass === t.total ? "all" : t.total ? "some" : ""}`}>
      <span className="k">{title}</span>
      <span className="v">{t.total ? `${t.pass}/${t.total}` : "–"}</span>
      {detail && <span className="d">{detail}</span>}
    </div>
  );
  const m = board.match;
  const misses = [m.wrong && `${m.wrong} wrong topic`, m.asked && `${m.asked} asked which`, m.missed && `${m.missed} missed`].filter(Boolean).join(" · ");
  return (
    <div className="board">
      <div className="row">
        <b className="big">{n ? `${board.pass} of ${board.total} test sentences do what they should` : "No test sentences yet"}</b>
        <span className="dim">{working}</span>
        <span className="grow" />
        <span className="dim">{file}</span>
        <button className="btn" disabled={!dirty} onClick={onSave}><Icon name="save" />Save tests</button>
      </div>
      <div className="tiles">
        {tile("Answer their topic", m, misses || undefined)}
        {tile("Match nothing", board.nothing)}
        {tile("Ask which", board.clarify)}
        <div className="tile">
          <span className="k">Threshold</span>
          <input type="number" min={0} max={1} step={0.01} value={threshold} aria-label="Threshold" onChange={(e) => { const v = Number(e.target.value); if (v >= 0 && v <= 1) change((x) => editProfile(x, (j) => ({ ...j, topic_threshold: v }))); }} />
          <span className="d">ask-which margin {margin.toFixed(2)}</span>
        </div>
      </div>
      {cal && (
        <details className="spreadbox">
          <summary>Scores against the threshold{cal.suggested !== threshold ? ` · suggests ${cal.suggested.toFixed(2)}` : ""}</summary>
          <Spread cal={cal} threshold={threshold} onUse={(t) => change((e) => editProfile(e, (j) => ({ ...j, topic_threshold: t, threshold_model: cal.model })))} />
        </details>
      )}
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
      <p><i className="dot m" /> must answer a topic, and it's the best: {range(cal.match)} ({cal.match.length}){cal.wrong ? <>; <b className="warnc">{cal.wrong} closer to another topic</b>, which no threshold fixes</> : null}</p>
      <p><i className="dot r" /> must match nothing: {range(cal.reject)} ({cal.reject.length})</p>
      <p>Suggested threshold <b>{cal.suggested.toFixed(2)}</b>, with {cal.mistakes} mistake{cal.mistakes === 1 ? "" : "s"} on these sentences. <button className="btn" onClick={() => onUse(cal.suggested)}>Use {cal.suggested.toFixed(2)}</button></p>
    </div>
  );
}
