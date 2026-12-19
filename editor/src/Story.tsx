// The Story workspace: the story told as beats, in order. Left, the
// outline; middle, the beats as cards; right, the chosen beat (or a fact or
// moment chosen from another workspace). A beat is the author's intent:
// story, what in the world it happens through, and how a playtest can tell
// it has happened. Players never see beats; the engine doesn't read them.
import { useMemo } from "react";
import type { Entity, Fact, Moment, NewEntityRequest, Schema, State, TryFrom } from "./api";
import { Icon } from "./icons";
import { label } from "./model";
import { factName, factWarning, momentKind, tryFact, tryMoment } from "./factsmodel";
import { beatWarnings, newBeatId, observedFacts, observedText, playFrom, playWords, readBeats, tracked, type Beat } from "./beatsmodel";
import { BeatEditor, linkName } from "./BeatEditor";

export interface StorySel {
  beat?: string;
  fact?: string;
  moment?: string;
}

const kindIcon: Record<string, string> = { flag: "flag", state: "fact", item: "item" };
const momentIcon: Record<string, string> = { action: "hand", exit: "exit", text: "copy", name: "npc", line: "speech", question: "speech", handler: "graph", activity: "graph", clock: "clock", button: "button", take: "item", engine: "rule" };

export function StoryView({ state, schema, sel, onSel, onShow, onDialogue, onTry, onMap, onChange, onCreate, onMove, onFollow }: {
  state: State;
  schema: Schema;
  sel: StorySel;
  onSel: (s: StorySel) => void;
  /** Goes to an entity, or another object, from a link. */
  onShow: (ref: string) => void;
  /** Opens a dialogue file in the Dialogue workspace. */
  onDialogue: (file: string) => void;
  /** Starts a game from a setup in the Playtest workspace. A setup as a
   * function is worked out once queued edits are in. */
  onTry: (from: TryFrom | ((s: State) => TryFrom | undefined)) => void;
  /** Rings on the map the rooms of a beat (by id) or a fact. */
  onMap: (lens: string) => void;
  onChange: (id: string, mutate: (e: Entity) => Entity) => void;
  onCreate: (req: NewEntityRequest) => void;
  /** Moves a beat to the place another beat holds. */
  onMove: (id: string, to: string) => void;
  /** Follows the thread from an object in Logic. */
  onFollow: (ref: string) => void;
}) {
  const index = state.facts;
  const rows = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state.entities]);
  const facts = useMemo(() => new Map(index.facts.map((f) => [f.id, f])), [index]);
  const moments = useMemo(() => new Map(index.moments.map((m) => [m.id, m])), [index]);
  const { story, all } = useMemo(() => readBeats(state.entities), [state.entities]);

  const beat = sel.beat ? all.get(sel.beat) : undefined;
  const fact = sel.fact ? facts.get(sel.fact) : undefined;
  const moment = sel.moment ? moments.get(sel.moment) : undefined;
  // Beats the chosen fact marks, lit on the sheet.
  const litBeats = new Set(fact ? story.filter((b) => observedFacts(b).includes(fact.id)).map((b) => b.id) : []);
  const title = (id: string) => all.get(id)?.title || id;
  const pick = (id: string) => onSel({ beat: id });
  const addBeat = () => {
    const id = newBeatId(all, rows);
    onCreate({ template: "beat", id, name: "New beat", in: "" });
    onSel({ beat: id });
  };
  // A link goes to what it names: a moment or a fact here in Story, the
  // rest where it is edited.
  const goRef = (ref: string) => {
    if (moments.has(ref)) onSel({ beat: sel.beat, moment: ref });
    else if (/^(flag|state|item):/.test(ref)) onSel({ beat: sel.beat, fact: ref });
    else onShow(ref.split("#")[0]);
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

  const card = (b: Beat) => {
    const on = sel.beat === b.id;
    const seen = observedText(b, rows);
    const warns = beatWarnings(b.id, state.warnings);
    return (
      <section key={b.id} className={`beat ${on ? "sel" : ""}`}>
        <div className="rails" aria-hidden>
          <span className={`ln ${b.number === 1 ? "s" : ""} ${b.number === story.length ? "e" : ""}`} />
          <span className={`dot ${tracked(b) ? "" : "untracked"}`} />
        </div>
        <div className={`card ${on ? "sel" : ""} ${litBeats.has(b.id) ? "lit" : ""}`} aria-label={`Beat ${b.number}: ${b.title}`} onClick={(e) => { if (!(e.target as HTMLElement).closest("button")) pick(b.id); }}>
          <h3>
            <span className="k">BEAT {b.number}</span>
            <button className="bt" onClick={() => pick(b.id)} aria-pressed={on}>{b.title}</button>
            {warns.length > 0 && <span className="chip warnchip" title={warns.join("\n")}><Icon name="warn" />{warns.length === 1 ? "1 problem" : `${warns.length} problems`}</span>}
          </h3>
          {b.story ? <p className="prose">{b.story}</p> : <p className="prose muted">No story yet.</p>}
          {b.links.length > 0 && (
            <div className="when links">
              <span className="lbl">Happens through</span>
              <span className="chips">
                {b.links.map((ref) => (
                  <button key={ref} className="chip golink" onClick={() => goRef(ref)} title={`Go to ${linkName(ref, rows, moments)}`}>
                    <span className="t">{linkName(ref, rows, moments)}</span>
                  </button>
                ))}
              </span>
            </div>
          )}
          <div className="when">
            {seen ? <span><span className="lbl">Observed when</span><b>{seen}</b></span> : <span className="muted">Not tracked in playtests</span>}
          </div>
        </div>
      </section>
    );
  };

  const beatInspector = (b: Beat) => {
    const f = observedFacts(b).find((x) => x !== "flag:started") ?? "";
    const { from, missing } = playFrom(b.id, all, index);
    const setters = f ? facts.get(f)?.sets ?? [] : [];
    const i = story.indexOf(b);
    return (
      <BeatEditor
        key={b.id}
        beat={b}
        state={state}
        schema={schema}
        onChange={onChange}
        onGo={goRef}
        kicker={`BEAT ${b.number}`}
        warnings={beatWarnings(b.id, state.warnings)}
        actions={
          <>
            {playButton(from, playWords(b).text, "the beats before it observed", (st) => playFrom(b.id, readBeats(st.entities).all, st.facts).from)}
            <button className="btn" onClick={() => onMap(b.id)} title="Ring the rooms where this beat happens"><Icon name="map" />Map</button>
            <button className="btn" onClick={() => onFollow(b.id)} title="What this beat depends on, a few steps back, in Logic"><Icon name="link" />Thread</button>
            <button className="iconbtn" disabled={i <= 0} onClick={() => onMove(b.id, story[i - 1].id)} title="Earlier in the story" aria-label="Earlier in the story"><Icon name="chev" className="up" /></button>
            <button className="iconbtn" disabled={i >= story.length - 1} onClick={() => onMove(b.id, story[i + 1].id)} title="Later in the story" aria-label="Later in the story"><Icon name="down" /></button>
          </>
        }
        observedHow={
          f ? (
            setters.length ? (
              <>
                <p className="bnote">In the world, this is set by:</p>
                <div className="mlist flush">{setters.map(momentRow)}</div>
              </>
            ) : (
              <p className="bnote warnline"><Icon name="warn" />Nothing in the world sets it yet, so a playtest will never see this beat.</p>
            )
          ) : null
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
        <div className="ahead"><Icon name="timeline" /><span className="t">Outline</span><span className="r">{story.length}</span></div>
        <div className="abody" style={{ overflow: "auto" }}>
          <nav className="ol" aria-label="Beats">
            {story.map((b) => (
              <button key={b.id} className={`it ${sel.beat === b.id ? "sel" : ""} ${litBeats.has(b.id) ? "lit" : ""}`} aria-pressed={sel.beat === b.id} onClick={() => pick(b.id)}>
                <span className="n">{b.number}</span>
                <span className="tt">{b.title}</span>
                <span className="t">{beatWarnings(b.id, state.warnings).length ? <Icon name="warn" /> : tracked(b) ? "" : "idea"}</span>
              </button>
            ))}
            {!story.length && <div className="muted pad">No beats yet.</div>}
            <button className="ref addb" onClick={addBeat}><Icon name="plus" />Add a beat</button>
          </nav>
        </div>
      </div>

      <div className="area storyws">
        <div className="ahead">
          <Icon name="timeline" />
          <span className="t">Story</span>
          <span className="hint muted" title="Beats are the author's intent. Players never see them, and the engine doesn't read them.">The story as beats, and what in the world each happens through</span>
        </div>
        <div className="abody sheet" style={{ overflow: "auto" }} onClick={(e) => e.target === e.currentTarget && onSel({})}>
          {story.length === 0 ? (
            <div className="empty">
              No beats yet. A beat is one step of the story, told as story, linked to what in the world makes it happen.
              <p><button className="btn pri" onClick={addBeat}><Icon name="plus" />Add the first beat</button></p>
            </div>
          ) : (
            story.map(card)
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
                <div className="id mono">{moment.id.includes("#") ? moment.id : moment.file ? `${moment.file} · ${moment.path}` : moment.path ? `${moment.entity} · ${moment.path}` : momentKind(moment)}</div>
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
              <button className="btn" onClick={() => onFollow(fact.id)} title="What this fact depends on and what it affects, in Logic"><Icon name="link" />Follow the thread</button>
            </div>
          </div>
        ) : beat ? (
          beatInspector(beat)
        ) : (
          <div className="empty">Choose a beat to edit its story, what it happens through, and how a playtest can tell it has happened. Play from a beat starts a game with the beats before it observed.</div>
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
