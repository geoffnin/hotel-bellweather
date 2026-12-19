// The Story workspace: the story told as beats. Left, the outline; middle,
// a pace strip over a sheet of beat cards on a time rail; right, the chosen
// beat (or a fact chosen from another workspace) with how the world does
// it and Play from here. Beats are world data (the beat component) that
// players never see.
import { useMemo } from "react";
import type { Entity, Fact, Moment, NewEntityRequest, Schema, State, TryFrom } from "./api";
import { Icon } from "./icons";
import { edit, label } from "./model";
import { factName, factWarning, momentKind, tryFact, tryMoment } from "./factsmodel";
import { clock, isNext, playWords, tracked, newBeatId, steps, onClock, paceEnd, paceTicks, playFrom, reachedFact, reachedText, readBeats, worldFacts, type Beat } from "./beatsmodel";
import { BeatEditor } from "./BeatEditor";

export interface StorySel {
  beat?: string;
  fact?: string;
  moment?: string;
}

const kindIcon: Record<string, string> = { flag: "flag", state: "fact", item: "item" };
const momentIcon: Record<string, string> = { action: "hand", exit: "exit", text: "copy", name: "npc", line: "speech", question: "speech", handler: "graph", activity: "graph", clock: "clock", button: "button", take: "item", engine: "rule" };

export function StoryView({ state, schema, sel, onSel, onShow, onDialogue, onTry, onMap, onChange, onCreate }: {
  state: State;
  schema: Schema;
  sel: StorySel;
  onSel: (s: StorySel) => void;
  /** Shows an entity in the Data workspace. */
  onShow: (id: string) => void;
  /** Opens a dialogue file in the Dialogue workspace. */
  onDialogue: (file: string) => void;
  /** Starts a game from a setup in the Playtest workspace. */
  /** A setup as a function is worked out once queued edits are in. */
  onTry: (from: TryFrom | ((s: State) => TryFrom | undefined)) => void;
  /** Shows where a fact matters on the Map. */
  /** Rings on the map the rooms of a beat (by id) or a fact. */
  onMap: (lens: string) => void;
  onChange: (id: string, mutate: (e: Entity) => Entity) => void;
  onCreate: (req: NewEntityRequest) => void;
}) {
  const index = state.facts;
  const rows = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state.entities]);
  const facts = useMemo(() => new Map(index.facts.map((f) => [f.id, f])), [index]);
  const moments = useMemo(() => new Map(index.moments.map((m) => [m.id, m])), [index]);
  const { story, side, all } = useMemo(() => readBeats(state.entities), [state.entities]);
  const end = paceEnd(story);
  const timed = story.filter(onClock);
  // Pace rows: a beat due at the same time as another drops a row so
  // neither covers the other.
  const rowsAt = new Map<string, number>();
  const taken = new Set<string>();
  for (const b of timed) {
    let r = 0;
    while (taken.has(`${r}:${b.target}`)) r++;
    taken.add(`${r}:${b.target}`);
    rowsAt.set(b.id, r);
  }
  const paceDepth = Math.max(0, ...rowsAt.values());
  // Every ending: those with a time get an end mark on the strip; those
  // without one sit with the other untimed beats at its right.
  const endings = story.filter((b) => b.ending);
  const timedEnds = endings.filter((b) => b.target > 0);
  const untimed = story.filter((b) => !onClock(b) && !b.reached.lobby);
  // The clock takes the strip up to where the untimed beats begin.
  const span = untimed.length ? 84 : 100;
  const at = (t: number) => `${(t * span) / end}%`;
  const lobby = story.find((b) => b.reached.lobby);
  const stepList = steps(story);
  const orders = stepList.map((st) => st[0].order);

  const beat = sel.beat ? all.get(sel.beat) : undefined;
  const fact = sel.fact ? facts.get(sel.fact) : undefined;
  const moment = sel.moment ? moments.get(sel.moment) : undefined;
  // Beats the chosen fact reaches, lit on the sheet.
  const litBeats = new Set(fact ? [...all.values()].filter((b) => worldFacts(b).includes(fact.id)).map((b) => b.id) : []);

  const title = (id: string) => all.get(id)?.title || id;
  const name = (b: Beat) => (b.number ? `Beat ${b.number}` : "On the side");
  const timeText = (b: Beat) => (b.reached.lobby ? "lobby" : b.number ? (onClock(b) ? clock(b.target) : "") : "any");
  const pick = (id: string) => onSel({ beat: id });
  const addBeat = (sideBeat: boolean) => {
    const id = newBeatId(all, rows);
    onCreate({ template: "beat", id, name: "New beat", in: "" });
    if (!sideBeat) onChange(id, edit(["beat", "order"], Math.max(0, ...story.map((b) => b.order)) + 1));
    onSel({ beat: id });
  };

  const open = (m: Moment) => (m.file ? onDialogue(m.file) : m.entity ? onShow(m.entity) : undefined);
  const momentRow = (id: string) => {
    const m = moments.get(id);
    if (!m) return null;
    const where = m.room && m.room !== m.entity ? label(rows.get(m.room)) || m.room : "";
    return (
      <div key={id} className={`mrow ${sel.moment === id ? "sel" : ""}`}>
        <button className="mbody" onClick={() => onSel({ beat: sel.beat, moment: id })} title="What this needs and sets">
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
      <button key={how + id} className={`chip fact ${how} ${sel.fact === id ? "on" : ""}`} onClick={() => onSel({ beat: sel.beat, fact: id })} title={how === "not" ? "Needs this unset" : "What sets it and what needs it"}>
        <Icon name={kindIcon[f?.kind ?? "flag"]} />
        {how === "not" && "not "}
        {f ? factName(f, rows) : id}
      </button>
    );
  };
  const section = (heading: string, ids: string[], empty: string) => (
    <>
      <div className="sec">{heading} · {ids.length}</div>
      <div className="mlist">{ids.length ? ids.map(momentRow) : <div className="muted pad">{empty}</div>}</div>
    </>
  );
  const playButton = (from: TryFrom, text: string, what: string, fresh: (s: State) => TryFrom) => (
    <button className="btn pri" disabled={!!state.problem} onClick={() => onTry(fresh)} title={state.problem ? "The world doesn't load, so it can't be played" : `Start a game ${from.room ? `in ${label(rows.get(from.room)) || from.room} ` : ""}with ${what}`}>
      <Icon name="play" />
      {text}
    </button>
  );
  const setupLine = (from: TryFrom) => (
    <p className="muted pad">
      Starts {from.room ? <>in <b>{label(rows.get(from.room)) || from.room}</b></> : "where the game starts"}
      {from.facts.length ? <> with {from.facts.map((f, i) => <span key={f}>{i ? ", " : ""}{facts.get(f) ? factName(facts.get(f)!, rows) : f}</span>)} set</> : " with nothing set"}
      {from.carry.length ? <>, carrying {from.carry.map((c) => label(rows.get(c)) || c).join(", ")}</> : null}. You can change this in Playtest.
    </p>
  );

  // How an outcome goes on: to a variant of the next step, or a jump.
  const outcomeTo = (from: Beat, next: string) => {
    const to = all.get(next);
    if (!to) return null;
    const jump = !isNext(from, to, orders);
    return (
      <button className={`lnk to ${jump ? "jump" : ""}`} onClick={() => pick(to.id)} title={jump ? `Jumps to ${name(to).toLowerCase()}, ${to.title}` : `Leads on to ${name(to).toLowerCase()}, ${to.title}`}>
        {jump ? <>jumps to {name(to)}</> : <>→ {name(to)}</>}
      </button>
    );
  };

  const cardBody = (b: Beat) => {
    const ifs = b.turns.filter((t) => t.kind !== "carry");
    const carries = b.turns.filter((t) => t.kind === "carry");
    const reached = reachedText(b, rows);
    const on = sel.beat === b.id;
    return (
      <div key={b.id} className={`card ${b.variant ? "variant" : ""} ${b.reached.lobby ? "lobbyc" : ""} ${on ? "sel" : ""} ${litBeats.has(b.id) ? "lit" : ""}`} aria-label={`${name(b)}: ${b.title}`} onClick={(e) => { if (!(e.target as HTMLElement).closest("button")) pick(b.id); }}>
        <h3>
          <span className="k">{name(b).toUpperCase()}</span>
          <button className="bt" onClick={() => pick(b.id)} aria-pressed={on}>{b.title}</button>
          {b.reached.lobby && <span className="chip calmchip">No pressure</span>}
          {b.ending && <span className="chip endchip">Ending</span>}
        </h3>
        {b.via.length > 0 && (
          <div className="via">
            {b.via.map((v, j) => (
              <span key={j} className={v.jump ? "jump" : ""}>
                {v.jump ? "Jumped to" : "Comes"} if <b>{(v.outcome || "an outcome").toLowerCase()}</b> at <button className="lnk" onClick={() => pick(v.beat)}>{all.get(v.beat) ? name(all.get(v.beat)!).toLowerCase() : v.beat}</button>
              </span>
            ))}
          </div>
        )}
        {b.because.map((c) => (
          <div key={c.from + c.when} className="carry">
            <span className="ck">Because of {all.get(c.from)?.number ? `beat ${all.get(c.from)!.number}` : title(c.from)}</span>
            <b>{c.when}:</b> {c.then}
          </div>
        ))}
        {b.story && <p className="prose">{b.story}</p>}
        {b.strands.length > 0 && (
          <div className="strands" style={{ gridTemplateColumns: `repeat(${Math.min(3, b.strands.length)}, 1fr)` }}>
            {b.strands.map((s, j) => (
              <div key={j} className="strand">
                <div className="sh">{s.title}</div>
                <p className="prose">{s.story}</p>
              </div>
            ))}
          </div>
        )}
        {b.then && <p className="prose then"><span className="lbl">Then</span> {b.then}</p>}
        {b.pressure && <p className="pressure"><Icon name="gauge" /><span>{b.pressure}</span></p>}
        <div className="when">
          {b.needs.length > 0 && <span><span className="lbl">After</span><b>{b.needs.map(title).join(", ")}</b></span>}
          {reached && <span><span className="lbl">Reached when</span><b>{reached}</b></span>}
        </div>
        {ifs.length > 0 && (
          <div className="ifs">
            {ifs.map((t, j) => (
              <div key={j} className={`if ${t.kind}`}><b>{t.when}:</b> {t.then}</div>
            ))}
          </div>
        )}
        {carries.map((t, j) => (
          <div key={j} className="carry">
            <span className="ck">Carries forward</span>
            <b>{t.when}:</b> {t.then} <span className="to">→ {name(all.get(t.to) ?? b)}, {title(t.to)}</span>
          </div>
        ))}
        {b.outcomes.length > 0 && (
          <div className="outs">
            <span className="ok">Outcomes</span>
            {b.outcomes.map((o, j) => (
              <div key={j} className="out">
                <span className="rank">{j + 1}</span>
                <div>
                  <b>{o.name || `Outcome ${j + 1}`}</b>{o.when && <span className="muted"> · {o.when}</span>}
                  {o.then && <div>{o.then}</div>}
                </div>
                {outcomeTo(b, o.next)}
              </div>
            ))}
          </div>
        )}
      </div>
    );
  };

  // One row of the sheet: a step of the story, its time, a dot on the rail
  // and its card, or its variants grouped under one heading.
  const stepRow = (st: Beat[], first: boolean, last: boolean) => {
    const b = st[0];
    const many = st.length > 1;
    const on = st.some((x) => x.id === sel.beat);
    const times = [...new Set(st.filter(onClock).map((x) => x.target))];
    return (
      <section key={b.id} className={`beat ${b.number ? "" : "side"} ${b.reached.lobby ? "lobbyb" : ""} ${on ? "sel" : ""}`}>
        <div className="time">
          {b.reached.lobby ? <span className="muted">before the start</span> : !b.number ? "any time" : times.length ? <>by {times.map(clock).join(" / ")}</> : <span className="muted">no target</span>}
          {!many && b.late > 0 && <span className="late">late {clock(b.late)}</span>}
        </div>
        <div className="rails" aria-hidden>
          <span className={`ln ${first ? "s" : ""} ${last ? "e" : ""}`} />
          <span className={`dot ${b.reached.lobby ? "lobby" : ""} ${b.number ? "" : "side"} ${many ? "multi" : ""}`} />
        </div>
        {many ? (
          <div className="variants">
            <div className="vh"><span className="k">BEAT {b.number.replace(/[A-Z]$/, "")}</span> {st.length} variants, depending on how the beat before went</div>
            {st.map(cardBody)}
          </div>
        ) : (
          cardBody(b)
        )}
      </section>
    );
  };

  const beatInspector = (b: Beat) => {
    const f = reachedFact(b);
    const { from, missing } = playFrom(b.id, all, index);
    const setters = f ? facts.get(f)?.sets ?? [] : [];
    const kicker = [name(b).toUpperCase(), b.variant ? `VARIANT ${b.variant}` : "", b.target ? `BY ${clock(b.target)}` : ""].filter(Boolean).join(" · ");
    return (
      <BeatEditor
        key={b.id}
        beat={b}
        all={all}
        story={story}
        state={state}
        schema={schema}
        onChange={onChange}
        onPick={pick}
        onNewBeat={(order, needs, name) => {
          const id = newBeatId(all, rows);
          onCreate({ template: "beat", id, name, in: "" });
          onChange(id, (e) => ({ ...e, beat: { ...((e.beat as object) ?? {}), order, needs: needs ? [needs] : [] } }));
          return id;
        }}
        kicker={kicker}
        actions={
          <>
            {playButton(from, playWords(b, all).text, tracked(b) ? "every beat it needs reached" : "the beats before it reached, since nothing marks this one", (st) => playFrom(b.id, readBeats(st.entities).all, st.facts).from)}
            {(f || worldFacts(b).length > 0 || b.reached.enters) && <button className="btn" onClick={() => onMap(b.id)} title="Ring the rooms where this beat happens or something waits for it"><Icon name="map" />Map</button>}
          </>
        }
        workings={
          f ? (
            <>
              <p>The world reaches this beat by setting:</p>
              <div className="chips" style={{ margin: "8px 0" }}>{worldFacts(b).map((x) => factChip(x))}</div>
              {setters.length ? <><p>These set it:</p><div className="mlist flush">{setters.map(momentRow)}</div></> : <p className="muted">Nothing in the world sets it yet, so players can't reach this beat.</p>}
            </>
          ) : b.reached.enters ? (
            <p>Built on the room alone: walking into <button className="ref" onClick={() => onShow(b.reached.enters)}>{label(rows.get(b.reached.enters)) || b.reached.enters}</button> is enough, and nothing needs setting.</p>
          ) : b.reached.conditions.length ? (
            <p>Built on states the world already changes. No flag stands for the beat; it counts once {reachedText(b, rows)}.</p>
          ) : b.reached.start ? (
            <p>Needs nothing from the world: the beat begins with the game.</p>
          ) : b.reached.lobby ? (
            <p>Needs nothing from the world: the beat begins as players join the lobby.</p>
          ) : (
            <p className="muted">Nothing in the world reaches it yet.</p>
          )
        }
        footer={
          <div className="pad">
            <p className="muted">{setupLineText(from, rows, facts)}</p>
            {missing.length > 0 && <p className="warnline"><Icon name="warn" />The setup can't arrange {missing.join("; ")}. Set it up by hand once the game starts.</p>}
          </div>
        }
      />
    );
  };

  return (
    <>
      <div className="area outline">
        <div className="ahead"><Icon name="timeline" /><span className="t">Outline</span><span className="r">{all.size}</span></div>
        <div className="abody" style={{ overflow: "auto" }}>
          <nav className="ol" aria-label="Beats">
            <div className="grp">The story</div>
            {story.map((b) => (
              <button key={b.id} className={`it ${b.variant ? "variant" : ""} ${sel.beat === b.id ? "sel" : ""} ${litBeats.has(b.id) ? "lit" : ""}`} aria-pressed={sel.beat === b.id} onClick={() => pick(b.id)}>
                <span className="n">{b.number}</span>
                <span className="tt">{b.title}</span>
                <span className="t">{timeText(b)}</span>
              </button>
            ))}
            {!story.length && <div className="muted pad">No beats yet.</div>}
            <button className="ref addb" onClick={() => addBeat(false)}><Icon name="plus" />Add a beat</button>
            <div className="grp">On the side</div>
            {side.map((b) => (
              <button key={b.id} className={`it side ${sel.beat === b.id ? "sel" : ""} ${litBeats.has(b.id) ? "lit" : ""}`} aria-pressed={sel.beat === b.id} onClick={() => pick(b.id)}>
                <span className="n">◇</span>
                <span className="tt">{b.title}</span>
                <span className="t">any</span>
              </button>
            ))}
            <button className="ref addb" onClick={() => addBeat(true)}><Icon name="plus" />Add a side beat</button>
            {endings.length > 0 && (
              <>
                <div className="grp">{endings.length > 1 ? "Endings" : "Ending"}</div>
                {endings.map((b) => (
                  <button key={b.id} className={`it ${sel.beat === b.id ? "sel" : ""}`} aria-pressed={sel.beat === b.id} onClick={() => pick(b.id)}>
                    <span className="n">{b.number}</span>
                    <span className="tt">{b.title}</span>
                    <span className="t">{b.target ? clock(b.target) : ""}</span>
                  </button>
                ))}
              </>
            )}
          </nav>
        </div>
      </div>

      <div className="area storyws">
        <div className="ahead">
          <Icon name="timeline" />
          <span className="t">Story</span>
          <span className="hint muted" title="Beats are the author's plan of the story. Players never see them.">The story as beats, with when each should happen</span>
        </div>
        <div className="abody sheet" style={{ overflow: "auto" }} onClick={(e) => e.target === e.currentTarget && onSel({})}>
          {all.size === 0 ? (
            <div className="empty">
              No beats yet. A beat is one step of the story, told as story, with when it should happen and what reaches it.
              <p><button className="btn pri" onClick={() => addBeat(false)}><Icon name="plus" />Add the first beat</button></p>
            </div>
          ) : (
            <>
              <div className="pace" aria-label="Pace">
                <span className="plbl">Pace</span>
                <div className="axis">
                  {paceTicks(end).map((t) => <span key={t} style={{ left: at(t) }}>{clock(t)}</span>)}
                  {timedEnds.map((b) => <span key={"el" + b.id} className="endlbl" style={{ left: at(b.target) }} title={`${b.title}: a planned ending`}>end</span>)}
                  {untimed.length > 0 && <span className="notime" style={{ left: `${span + 5}%` }}>no time set</span>}
                </div>
                <div className="track" style={{ height: 34 + paceDepth * 28 }}>
                  {Array.from({ length: paceDepth + 1 }, (_, r) => (
                    <span key={"base" + r} className="base" style={{ top: 9 + r * 28, right: untimed.length ? `${100 - span}%` : 0 }} />
                  ))}
                  {paceTicks(end).map((t) => <span key={"tick" + t} className="tick" style={{ left: at(t) }} />)}
                  {timed.filter((b) => b.late > b.target).map((b) => (
                    <span key={"band" + b.id} className="band" style={{ left: at(b.target), width: `${((b.late - b.target) * span) / end}%`, top: 6 + (rowsAt.get(b.id) ?? 0) * 28 }} title={`${b.title}: late after ${clock(b.late)}`} />
                  ))}
                  {timedEnds.map((b) => <span key={"end" + b.id} className="end" style={{ left: at(b.target) }} />)}
                  {lobby && (
                    <button className={`mk lobby ${sel.beat === lobby.id ? "sel" : ""}`} style={{ left: -40, top: 0 }} onClick={() => pick(lobby.id)} title={`${lobby.title}: the lobby, no pressure`}>
                      <i />
                      0
                    </button>
                  )}
                  {timed.map((b) => (
                    <button key={b.id} className={`mk ${b.ending ? "ending" : ""} ${sel.beat === b.id ? "sel" : ""}`} style={{ left: at(b.target), top: (rowsAt.get(b.id) ?? 0) * 28 }} onClick={() => pick(b.id)} title={`${b.title}, by ${clock(b.target)}${b.late ? `, late after ${clock(b.late)}` : ""}${b.ending ? ", an ending" : ""}`}>
                      <i />
                      {b.number}
                    </button>
                  ))}
                  {untimed.map((b, i) => (
                    <button key={b.id} className={`mk untimed ${b.ending ? "ending" : ""} ${sel.beat === b.id ? "sel" : ""}`} style={{ left: `${span + 4 + (i * (96 - span - 4)) / Math.max(1, untimed.length - 1)}%`, top: 0 }} onClick={() => pick(b.id)} title={`${b.title}: no time set${b.ending ? ", an ending" : ""}`}>
                      <i />
                      {b.number}
                    </button>
                  ))}
                </div>
              </div>
              {stepList.map((st, i) => stepRow(st, i === 0, i === stepList.length - 1))}
              {side.length > 0 && <div className="sidehd">On the side: any time</div>}
              {side.map((b, i) => stepRow([b], false, i === side.length - 1))}
            </>
          )}
        </div>
      </div>

      <div className="area insp storyinsp">
        {moment ? (
          <div style={{ overflow: "auto" }}>
            {beat && <p className="pad back"><button className="ref" onClick={() => pick(beat.id)}><Icon name="chev" />Back to {beat.title}</button></p>}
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
            {[["Needs", moment.reads, ""], ["Needs unset", moment.reads_not, "not"], ["Checks, to pick a branch", moment.tests ?? [], ""], ["Sets", moment.sets, ""], ["Clears", moment.clears, ""]].map(([heading, ids, how]) =>
              (ids as string[]).length ? (
                <div key={heading as string}>
                  <div className="sec">{heading as string}</div>
                  <div className="chips pad">{(ids as string[]).map((f) => factChip(f, how as string))}</div>
                </div>
              ) : null,
            )}
            {moment.kind !== "engine" && (
              <>
                <div className="sec">Try it</div>
                {setupLine(tryMoment(moment.id, index))}
                <div className="pad">{playButton(tryMoment(moment.id, index), "Try from here", "everything it needs set", (st) => tryMoment(moment.id, st.facts))}</div>
              </>
            )}
          </div>
        ) : fact ? (
          <div style={{ overflow: "auto" }}>
            {beat && <p className="pad back"><button className="ref" onClick={() => pick(beat.id)}><Icon name="chev" />Back to {beat.title}</button></p>}
            <div className="ent">
              <div className="ic"><Icon name={kindIcon[fact.kind]} className="c-fact" /></div>
              <div>
                <div className="nm">{factName(fact, rows)}</div>
                <div className="id mono">{fact.id}</div>
              </div>
            </div>
            <p className="pad">
              {factAbout(fact, rows, onShow)}
              {litBeats.size > 0 && <> It reaches {[...litBeats].map((id, i) => <span key={id}>{i ? ", " : ""}<button className="ref" onClick={() => pick(id)}>{title(id)}</button></span>)}.</>}
            </p>
            {factWarning(fact) && <p className="pad warnline"><Icon name="warn" />{factWarning(fact)}</p>}
            {section("Set by", fact.sets, "Nothing sets it.")}
            {fact.clears.length > 0 && section("Cleared by", fact.clears, "")}
            {section("Needed by", fact.reads, "Nothing needs it.")}
            {fact.reads_not.length > 0 && section("Needs it unset", fact.reads_not, "")}
            {(fact.tests ?? []).length > 0 && section("Checked in a branch by", fact.tests ?? [], "")}
            <div className="sec">Try it</div>
            {setupLine(tryFact(fact.id, index))}
            <div className="pad row2">
              {playButton(tryFact(fact.id, index), "Try from here", "this fact set", (st) => tryFact(fact.id, st.facts))}
              <button className="btn" onClick={() => onMap(fact.id)} title="Ring the rooms where this fact is set or needed"><Icon name="map" />Show on map</button>
            </div>
          </div>
        ) : beat ? (
          beatInspector(beat)
        ) : (
          <div className="empty">Choose a beat to see what reaches it, its pacing and how the world does it. Play from a beat starts a game with every beat before it reached.</div>
        )}
      </div>
    </>
  );
}

function factAbout(fact: Fact, rows: Map<string, import("./api").EntityRow>, onShow: (id: string) => void) {
  const ent = fact.entity ? <button className="ref" onClick={() => onShow(fact.entity!)}>{label(rows.get(fact.entity)) || fact.entity}</button> : null;
  return (
    <>
      {fact.kind === "flag" ? "A flag: true for the whole party once set." : fact.kind === "state" ? <>A state of {ent}, shared by the party.</> : <>Whether a player carries {ent}.</>}
      {fact.engine && <> The engine: {fact.engine}.</>}
    </>
  );
}

function setupLineText(from: TryFrom, rows: Map<string, import("./api").EntityRow>, facts: Map<string, Fact>): string {
  const room = from.room ? `in ${label(rows.get(from.room)) || from.room}` : "where the game starts";
  const set = from.facts.length ? ` with ${from.facts.map((f) => (facts.get(f) ? factName(facts.get(f)!, rows) : f)).join(", ")} set` : "";
  const carry = from.carry.length ? `, carrying ${from.carry.map((c) => label(rows.get(c)) || c).join(", ")}` : "";
  return `Play from here starts ${room}${set}${carry}.`;
}
