import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, type PlayEdit, type PlayEntry, type PlayHistory, type PlayItem, type PlayStatus, type State, type TryFrom } from "./api";
import { factName } from "./factsmodel";
import { BotsView } from "./Bots";
import { Icon } from "./icons";
import { label } from "./model";
import { beatPace, clock as minutes, markReached, onClock, playFrom, playWords, readBeats, tracked, type Beat } from "./beatsmodel";
import { clock, lately, logRow, merge, placements, relative, toggle, transcript } from "./playmodel";

type Tab = "story" | "state" | "changes" | "breakpoints" | "messages";

/** The last Try from here request started, across mounts of the workspace. */
let handledTry = 0;
type Filter = "all" | "event" | "pane";

/** The Playtest workspace: play the world yourself, or let LLM bots play it. */
export function PlaytestView({ state, onSelect, onError, onSettings, from, onFrom, tryNonce }: {
  state: State;
  onSelect: (id: string) => void;
  onError: (text: string) => void;
  onSettings: () => void;
  /** Where Try from here starts the game; undefined starts it as players do. */
  from?: TryFrom;
  onFrom: (from: TryFrom | undefined) => void;
  /** Changes when Try from here is asked for elsewhere: start at once. */
  tryNonce: number;
}) {
  const [mode, setMode] = useState<"play" | "bots">("play");
  const tabs = (
    <div className="tabs modes">
      <button className={mode === "play" ? "on" : ""} aria-pressed={mode === "play"} onClick={() => setMode("play")} title="Play the world yourself">
        <Icon name="player" />
        You
      </button>
      <button className={mode === "bots" ? "on" : ""} aria-pressed={mode === "bots"} onClick={() => setMode("bots")} title="Let LLM bots play the world">
        <Icon name="npc" />
        Bots
      </button>
    </div>
  );
  return mode === "play" ? <PlayView state={state} tabs={tabs} onSelect={onSelect} onError={onError} from={from} onFrom={onFrom} tryNonce={tryNonce} /> : <BotsView state={state} tabs={tabs} onError={onError} onSettings={onSettings} />;
}

/** Play the world being edited, unsaved edits included, with a debugger
 * beside it: pause, step, the game's live state, what each change did, and
 * breakpoints that pause on a change. */
// When each story beat was first seen reached, for the game of one
// generation. Kept outside PlayView, which unmounts with its workspace.
let keptReached = { gen: -1, at: new Map<string, number>() };

function PlayView({ state, tabs, onSelect, onError, from, onFrom, tryNonce }: { state: State; tabs: React.ReactNode; onSelect: (id: string) => void; onError: (text: string) => void; from?: TryFrom; onFrom: (from: TryFrom | undefined) => void; tryNonce: number }) {
  const [status, setStatus] = useState<PlayStatus>();
  const [entries, setEntries] = useState<PlayEntry[]>([]);
  const [history, setHistory] = useState<PlayHistory[]>([]);
  // Breakpoints live here too, so a restart keeps them.
  const [breaks, setBreaks] = useState<string[]>([]);
  const [name, setName] = useState("Tester");
  const [input, setInput] = useState("");
  const [busy, setBusy] = useState(false);
  const [tab, setTab] = useState<Tab>("story");
  // When each story beat was first seen reached in this game.
  const beats = useMemo(() => readBeats(state.entities), [state.entities]);
  const beatsRef = useRef(beats);
  beatsRef.current = beats;
  const reached = useRef(keptReached.at);
  const [, bump] = useState(0);
  const typed = useRef<string[]>([]);
  const back = useRef(0);
  const gen = useRef(-1);
  const last = useRef(-1);
  const lastHistory = useRef(-1);
  const inputRef = useRef<HTMLInputElement>(null);

  const take = useCallback((s: PlayStatus, fresh = false) => {
    if (fresh || s.generation !== gen.current) {
      gen.current = s.generation;
      last.current = -1;
      lastHistory.current = -1;
      setEntries([]);
      setHistory([]);
    }
    // Reached times outlive this view, so leaving the workspace and coming
    // back doesn't move them; a new game starts them again.
    if (s.generation !== keptReached.gen) keptReached = { gen: s.generation, at: new Map() };
    reached.current = keptReached.at;
    if (s.state && markReached(reached.current, beatsRef.current.all.values(), s.state)) bump((n) => n + 1);
    setStatus(s);
    if (s.running) setBreaks(s.breakpoints);
    if (s.entries.length) {
      last.current = s.entries.at(-1)!.seq;
      setEntries((log) => merge(log, s.entries));
    }
    if (s.history.length) {
      lastHistory.current = Math.max(lastHistory.current, s.history.at(-1)!.seq);
      setHistory((h) => merge(h, s.history));
    }
  }, []);

  const poll = useCallback(async () => {
    const after = last.current;
    const s = await api.playtest(after, lastHistory.current);
    if (s.generation !== gen.current && after >= 0) take(await api.playtest(-1, -1), true);
    else take(s);
  }, [take]);

  useEffect(() => {
    poll().catch((e) => onError(e.message));
  }, [poll, onError]);
  const running = !!status?.running;
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => poll().catch(() => {}), 700);
    return () => clearInterval(t);
  }, [running, poll]);

  /** Runs a debugger call, then polls for what it changed. */
  const act = async (f: () => Promise<unknown>) => {
    try {
      await f();
    } catch (e) {
      onError((e as Error).message);
    }
    await poll().catch(() => {});
  };
  // at overrides the setup for this start; null is the plain start.
  const start = async (how: { paused?: boolean; lobby?: boolean } = {}, override?: TryFrom | null) => {
    const at = override === undefined ? from : (override ?? undefined);
    setBusy(true);
    try {
      typed.current = [];
      take(await api.playStart(name, breaks, at && !how.lobby && !how.paused ? { ...how, from: at } : how), true);
      inputRef.current?.focus();
    } catch (e) {
      onError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  // Try from here, asked for in another workspace, starts a game at once.
  // The workspace mounts with the request already made, so the request
  // last handled is kept outside it.
  useEffect(() => {
    if (tryNonce === handledTry) return;
    handledTry = tryNonce;
    void start();
    // start reads the newest setup; only a new request should run it.
  }, [tryNonce]); // eslint-disable-line react-hooks/exhaustive-deps
  /** Opens the Godot client in this game. A client can only join before
   * anyone types start, so a game under way starts again in the lobby. */
  const openClient = async () => {
    setBusy(true);
    try {
      // The editor's own player only opens the lobby; it leaves once the
      // client's player, who gets the name, has joined.
      if (!status?.running || status.state?.started || status.watching) {
        typed.current = [];
        take(await api.playStart("Editor", breaks, { lobby: true }), true);
      }
      await api.playClient(name.trim() || "Tester");
    } catch (e) {
      onError((e as Error).message);
    } finally {
      setBusy(false);
      await poll().catch(() => {});
    }
  };
  const stop = () => act(async () => take(await api.playStop()));
  const pause = (p: boolean) => act(() => api.playPause(p));
  const step = () => act(() => api.playStep());
  const edit = (e: PlayEdit) => act(() => api.playEdit(e));
  const setBreakpoints = (next: string[]) => {
    setBreaks(next);
    if (running) void act(() => api.playBreakpoints(next));
  };
  const flip = (subject: string) => setBreakpoints(toggle(breaks, subject));

  const send = async () => {
    const text = input.trim();
    if (!text) return;
    setInput("");
    typed.current.push(text);
    back.current = typed.current.length;
    try {
      await api.playCommand(text);
    } catch {
      // A refusal is in the log, where the transcript shows it.
    }
    await poll().catch(() => {});
  };
  const key = (e: React.KeyboardEvent) => {
    if (e.key === "Enter") {
      e.preventDefault();
      void send();
    } else if (e.key === "ArrowUp" || e.key === "ArrowDown") {
      const n = Math.min(typed.current.length, Math.max(0, back.current + (e.key === "ArrowUp" ? -1 : 1)));
      back.current = n;
      setInput(typed.current[n] ?? "");
      e.preventDefault();
    }
  };

  const lines = useMemo(() => transcript(entries), [entries]);
  // The game client shows world and command lines apart, and so does this.
  const worldLines = useMemo(() => lines.filter((l) => l.kind === "world"), [lines]);
  const commandLines = useMemo(() => lines.filter((l) => l.kind !== "world"), [lines]);
  const spectate = !!status?.running && status.spectate;
  const known = useMemo(() => new Map(state.entities.map((e) => [e.id, e])), [state.entities]);
  const stale = running && status?.revision !== undefined && status.revision !== state.revision;
  const game = status?.game;
  const paused = !!status?.paused;
  const hitEntry = status && status.hit >= 0 ? history.find((h) => h.seq === status.hit) : undefined;

  const transcriptEnd = useRef<HTMLDivElement>(null);
  const worldEnd = useRef<HTMLDivElement>(null);
  useEffect(() => {
    transcriptEnd.current?.scrollIntoView({ block: "end" });
  }, [commandLines.length]);
  useEffect(() => {
    worldEnd.current?.scrollIntoView({ block: "end" });
  }, [worldLines.length]);

  /** A name that opens its entity in the Inspector, when it is one. */
  const ref: RefTo = (id, text) => {
    const row = known.get(id);
    const shown = text ?? (row ? label(row) || id : id);
    return row ? (
      <button className="ref" title={`Show ${id} in the inspector`} onClick={() => onSelect(id)}>
        {shown}
      </button>
    ) : (
      <span className="ref plain">{shown}</span>
    );
  };
  const chip = (x: PlayItem | { id: string; name?: string }, icon: string) =>
    known.has(x.id) ? (
      <button key={x.id} className="chip" title={`Show ${x.id} in the inspector`} onClick={() => onSelect(x.id)}>
        <Icon name={icon} />
        {x.name || x.id}
      </button>
    ) : (
      <span key={x.id} className="chip">{x.name || x.id}</span>
    );

  const hitbar = hitEntry && paused && (
    <div className="hitbar">
      <span className="bp on" />
      <span>
        Breakpoint on {hitEntry.hit?.map((h, i) => <span key={h}>{i > 0 && ", "}{ref(h)}</span>)} after {hitEntry.label}
      </span>
      <button className="btn sm" onClick={() => setTab("changes")}>Show</button>
    </div>
  );

  return (
    <div className="area playws">
      <div className="ahead">
        <Icon name="play" />
        <span className="t">Playtest</span>
        {tabs}
        {running ? (
          <span className={`state ${paused ? "paused" : ""}`}>
            {paused ? "Paused" : "Playing"} {status?.world} · {clock(status?.state?.elapsedMs ?? 0)} played
          </span>
        ) : (
          <span className="state muted">No game running</span>
        )}
        {stale && (
          <span className="stale" title="The game plays the world as it was when it started">
            <Icon name="warn" />
            Edited since start
          </span>
        )}
        <span className="r">
          <input className="name" value={name} onChange={(e) => setName(e.target.value)} title="Player name" aria-label="Player name" maxLength={32} onKeyDown={(e) => e.key === "Enter" && void start()} />
          <button className={`btn sm ${!running || stale ? "pri" : ""}`} disabled={busy || !!state.problem} onClick={() => start()} title={state.problem ? "The world doesn't load, so it can't be played" : "Start a new game of the world as it is now, unsaved edits included"}>
            <Icon name={running ? "reload" : "play"} />
            {running ? "Restart" : "Play"}
          </button>
          <button className="btn sm" disabled={busy || !!state.problem} onClick={openClient} title={status?.client ? `Play in the game client (${status.client}) while the editor watches; a game under way starts again in the lobby so it can join${from ? ". The client starts in the lobby, so the Try from setup isn't used" : ""}` : "Set BELLWEATHER_CLIENT to the command that opens the game client, such as godot --path client"}>
            <Icon name="expand" />
            Game client
          </button>
          <button className={`btn sm ${paused ? "pri" : ""}`} disabled={!running} onClick={() => pause(!paused)} title={paused ? "Let the clock run again" : "Stop the clock and hold commands"}>
            <Icon name={paused ? "play" : "pause"} />
            {paused ? "Resume" : "Pause"}
          </button>
          <button className="btn sm" disabled={!running} onClick={step} title="Pause, then move the clock to the next thing it has to do">
            <Icon name="step" />
            Step
          </button>
          <button className="btn sm" disabled={!running} onClick={stop} title="End the game">
            <Icon name="stop" />
          </button>
        </span>
      </div>
      <TrySetup state={state} from={from} onFrom={onFrom} />
      {!status ? (
        <div className="empty">Loading…</div>
      ) : !running && !entries.length ? (
        <div className="placeholder">
          <div className="card">
            <Icon name="play" />
            <h1>Play the world you're editing</h1>
            <p>A game of the world as it is in the editor, unsaved edits included, with you as its only player and the debugger beside it.</p>
            {beats.story.length + beats.side.length > 0 && (
              <div className="beatstart">
                <div className="sec">Start from a beat</div>
                {[...beats.story, ...beats.side].map((b) => {
                  const p = playFrom(b.id, beats.all, state.facts);
                  // A beat that needs nothing is the plain start.
                  const at = p.from.room || p.from.facts.length || p.from.carry.length ? p.from : undefined;
                  return (
                    <div key={b.id} className="bsrow">
                      <span className="n">{b.number || "◇"}</span>
                      <span className="t">{b.title}{b.target ? <span className="muted"> · by {minutes(b.target)}</span> : null}</span>
                      <button className="btn sm" disabled={busy || !!state.problem} onClick={() => { onFrom(at); void start({}, at ?? null); }} title={`${!at ? "Nothing it needs can be set up ahead, so this is the plain start." : playWords(b, beats.all).title}${p.missing.length ? ` The setup can't arrange ${p.missing.join("; ")}.` : ""}`}>
                        <Icon name="play" />{tracked(b) ? "Play from here" : playWords(b, beats.all).text}
                      </button>
                    </div>
                  );
                })}
              </div>
            )}
            <details className="fold">
              <summary><span className="k">More ways to play</span></summary>
              <p className="muted">Pause stops the clock, Step moves it to the next thing it has to do, and breakpoints pause the game when something you watch changes. After an edit, Restart to play it. To let LLM players try it, switch to Bots.</p>
              <p className="muted">
                Play in game client opens the real Godot client (the command in BELLWEATHER_CLIENT, such as <span className="mono">godot --path client</span>) and joins it to a new game in the lobby. You play there, and the editor only watches: the debugger takes the whole panel.
              </p>
            </details>
            <div className="row">
              <button className="btn pri" disabled={busy || !!state.problem} onClick={() => start()}>
                <Icon name="play" />
                Play as {name.trim() || "Tester"}
              </button>
              <button className="btn" disabled={busy || !!state.problem} onClick={openClient} title={from ? "Open the Godot client in a new game; the debugger watches it. The client starts in the lobby, so the Try from setup isn't used." : "Open the Godot client in a new game; the debugger watches it"}>
                <Icon name="expand" />
                Play in game client
              </button>
              <button className="btn" disabled={busy || !!state.problem || !!from} onClick={() => start({ paused: true })} title={from ? "A paused start stays in the lobby, so it can't use the Try from setup. Choose Start as players do first." : "Start in the lobby with the clock stopped"}>
                <Icon name="pause" />
                Start paused
              </button>
            </div>
          </div>
        </div>
      ) : (
        <div className={`playbody ${spectate ? "watch" : ""}`}>
          {!spectate && (
          <section className="game">
            {hitbar}
            <div className="stream world">
              <div className="ptitle">World</div>
              <div className="lines">
                {worldLines.map((l) => (
                  <p key={l.seq} className={l.kind}>
                    {l.text}
                  </p>
                ))}
                <div ref={worldEnd} />
              </div>
            </div>
            <div className="stream">
              <div className="ptitle">Commands</div>
              <div className="lines">
                {commandLines.map((l) => (
                  <p key={l.seq} className={l.kind}>
                    {l.kind === "typed" ? "> " : ""}
                    {l.text}
                  </p>
                ))}
                <div ref={transcriptEnd} />
              </div>
            </div>
            {game && (
              <div className="here">
                {game.room.id && (
                  <>
                    <span className="k">Here</span>
                    {chip({ id: game.room.id, name: label(known.get(game.room.id)) }, "room")}
                  </>
                )}
                {!!game.items?.length && <span className="k">Things</span>}
                {game.items?.map((i) => chip(i, "item"))}
                <span className="k">Carrying</span>
                {game.inventory?.length ? game.inventory.map((i) => chip(i, "item")) : <span className="muted">nothing</span>}
              </div>
            )}
            <div className="prompt">
              <span className="caret">&gt;</span>
              <input ref={inputRef} value={input} disabled={!running} placeholder={!running ? "Play to start a game" : paused ? "Paused: commands are held until you resume" : "Type a command, such as look or help"} onChange={(e) => setInput(e.target.value)} onKeyDown={key} aria-label="Command" />
            </div>
          </section>
          )}
          <section className="debug">
            {spectate && (
              <div className="watchbar">
                <Icon name="expand" />
                {status.watching ? (
                  <span>
                    Played in the game client: {status.state?.players.map((p) => p.name).join(", ") || "nobody"}. The editor only watches; Messages shows what the game sends them.
                  </span>
                ) : (
                  <span>
                    Waiting for the game client to join game <span className="mono">{status.code}</span> at <span className="mono">{status.server}</span>…
                  </span>
                )}
              </div>
            )}
            {spectate && hitbar}
            <div className="tabs left">
              {(
                [
                  ["story", `Story${beats.all.size ? ` · ${reached.current.size}/${beats.all.size}` : ""}`],
                  ["state", "State"],
                  ["changes", `Changes${history.length ? ` · ${history.length}` : ""}`],
                  ["breakpoints", `Breakpoints${breaks.length ? ` · ${breaks.length}` : ""}`],
                  ["messages", "Messages"],
                ] as [Tab, string][]
              ).map(([t, text]) => (
                <button key={t} className={tab === t ? "on" : ""} aria-pressed={tab === t} onClick={() => setTab(t)}>
                  {text}
                </button>
              ))}
            </div>
            <div className="dbody">
              {tab === "story" ? (
                <StoryPane beats={[...beats.story, ...beats.side]} reached={reached.current} nowMs={status.state?.elapsedMs ?? 0} />
              ) : tab === "state" ? (
                <StatePane status={status} history={history} breaks={breaks} known={known} state={state} refTo={ref} onBreak={flip} onEdit={edit} />
              ) : tab === "changes" ? (
                <ChangesPane history={history} hit={status.hit} breaks={breaks} refTo={ref} onBreak={flip} />
              ) : tab === "breakpoints" ? (
                <BreakpointsPane breaks={breaks} state={state} refTo={ref} onChange={setBreakpoints} />
              ) : (
                <MessagesPane entries={entries} />
              )}
            </div>
          </section>
        </div>
      )}
    </div>
  );
}

type RefTo = (id: string, text?: string) => React.ReactNode;

const paceWord = { "on-time": "on time", late: "late", waiting: "not yet", overdue: "overdue" };

/** The story beats this game has reached, when, and against their targets. */
function StoryPane({ beats, reached, nowMs }: { beats: Beat[]; reached: Map<string, number>; nowMs: number }) {
  if (!beats.length) return <div className="empty">This world has no story beats yet. Add them in the Story workspace to see here when each one is reached.</div>;
  return (
    <div className="pane">
      {/* No "of N": endings exclude each other, and a good run skips beats. */}
      <h3>Beats reached · {reached.size}</h3>
      <table className="beatrun">
        <thead>
          <tr><th>Beat</th><th>Target</th><th>Reached</th><th /></tr>
        </thead>
        <tbody>
          {beats.map((b) => {
            const at = reached.get(b.id);
            const pace = beatPace(b, at, nowMs);
            return (
              <tr key={b.id} className={pace}>
                <td><span className="muted">{b.number || "◇"}</span> {b.title}</td>
                <td className="num">{b.number ? (onClock(b) ? minutes(b.target) : b.reached.lobby ? "lobby" : "") : "any time"}{b.late ? <span className="muted"> · late {minutes(b.late)}</span> : null}</td>
                <td className="num">{at !== undefined ? minutes(at / 60000) : ""}</td>
                <td>{tracked(b) ? <span className={`pace ${pace}`}>{paceWord[pace]}</span> : <span className="muted" title="Nothing in the world marks this beat, so the editor can't see it happen. Give it a Reached when in the Story workspace.">not tracked</span>}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
      <p className="muted">A beat counts from the first moment what reaches it holds, so a game started from a beat shows the beats before it reached at 0:00.</p>
    </div>
  );
}

/** A breakpoint dot: filled when the subject is watched. */
function Dot({ on, subject, onBreak }: { on: boolean; subject: string; onBreak: (s: string) => void }) {
  return <button className={`bp ${on ? "on" : ""}`} title={on ? `Stop pausing when ${subject} changes` : `Pause when ${subject} changes`} aria-pressed={on} onClick={() => onBreak(subject)} />;
}

function StatePane({ status, history, breaks, known, state, refTo, onBreak, onEdit }: { status: PlayStatus; history: PlayHistory[]; breaks: string[]; known: Map<string, State["entities"][number]>; state: State; refTo: RefTo; onBreak: (s: string) => void; onEdit: (e: PlayEdit) => void }) {
  const snap = status.state;
  const [filter, setFilter] = useState("");
  const [flag, setFlag] = useState("");
  const [moving, setMoving] = useState("");
  const recent = useMemo(() => lately(history), [history]);
  const rooms = useMemo(() => state.entities.filter((e) => e.components.includes("room")).map((e) => e.id), [state.entities]);
  if (!snap) return <div className="empty">No state yet.</div>;
  const now = status.clock ?? snap.now;
  const placed = placements(snap.locations, snap.players).filter((p) => !filter || `${p.id} ${p.name ?? ""} ${p.in}`.toLowerCase().includes(filter.toLowerCase()));
  return (
    <div className="pane">
      <h3>Clock</h3>
      <p className="kv">
        <span>{snap.started ? `${clock(snap.elapsedMs)} played` : "In the lobby"}</span>
        {snap.ending && <span className={snap.won ? "good" : "bad"}>{snap.won ? "Won" : "Lost"}: {snap.ending}</span>}
        <span className="muted">{snap.next ? `next thing due ${relative(snap.next, now)}` : "nothing due"}</span>
      </p>
      {status.code && (
        <p className="kv muted">
          <span>
            Game <span className="mono">{status.code}</span> at <span className="mono">{status.server}</span>
          </span>
          <span>{snap.players.length} player{snap.players.length === 1 ? "" : "s"}: {snap.players.map((p) => p.name + (p.connected ? "" : " (away)")).join(", ")}</span>
        </p>
      )}

      <h3>Flags</h3>
      <div className="flags">
        {snap.flags.map((f) => (
          <span key={f} className={`chip ${recent.has("flag:" + f) ? "new" : ""}`}>
            <Dot on={breaks.includes("flag:" + f)} subject={"flag:" + f} onBreak={onBreak} />
            {f}
            <button className="x" title={`Clear ${f} in this game`} onClick={() => onEdit({ flag: f, on: false })}>
              <Icon name="x" />
            </button>
          </span>
        ))}
        <form
          className="add"
          onSubmit={(e) => {
            e.preventDefault();
            if (flag.trim()) onEdit({ flag: flag.trim(), on: true });
            setFlag("");
          }}
        >
          <input value={flag} onChange={(e) => setFlag(e.target.value)} placeholder="Set a flag…" list="play-flags" aria-label="Set a flag" />
          <datalist id="play-flags">{state.flags.map((f) => <option key={f} value={f} />)}</datalist>
        </form>
      </div>

      <h3>Behaviours running</h3>
      {snap.runs.length ? (
        snap.runs.map((r) => (
          <div key={r.owner} className={`run ${recent.has(r.owner) ? "new" : ""}`}>
            <div>
              <Dot on={breaks.includes(r.owner)} subject={r.owner} onBreak={onBreak} />
              {refTo(r.owner)}
            </div>
            {r.fibers.map((f) => (
              <div key={f.id} className="fiber mono">
                {f.steps.join(" › ")}
                {f.waiting && <span className="muted"> · waiting for {f.waiting}</span>}
              </div>
            ))}
            {snap.queued[r.owner]?.length ? <div className="fiber muted">queued: {snap.queued[r.owner].join(", ")}</div> : null}
          </div>
        ))
      ) : (
        <p className="muted">None</p>
      )}

      <h3>Timers</h3>
      {snap.timers.length ? (
        <table className="grid">
          <tbody>
            {snap.timers.map((t, i) => (
              <tr key={i}>
                <td className="mono muted">{relative(t.at, now)}</td>
                <td>{refTo(t.entity)}</td>
                <td>{t.what}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        <p className="muted">None</p>
      )}

      <h3>States that hold</h3>
      <div className="flags">
        {snap.states.length ? (
          snap.states.map((st) => {
            const dot = st.lastIndexOf(".");
            const [owner, key] = [st.slice(0, dot), st.slice(dot + 1)];
            return (
              <span key={st} className={`chip ${recent.has(owner) ? "new" : ""}`}>
                {refTo(owner)}.{key}
                <button className="x" title={`Clear ${st} in this game`} onClick={() => onEdit({ entity: owner, clear: key })}>
                  <Icon name="x" />
                </button>
              </span>
            );
          })
        ) : (
          <span className="muted">None</span>
        )}
      </div>

      {Object.keys(snap.rapport).length > 0 && (
        <>
          <h3>Rapport</h3>
          <p className="kv">
            {Object.entries(snap.rapport).map(([npc, n]) => (
              <span key={npc}>
                {refTo(npc)} {n > 0 ? `+${n}` : n}
              </span>
            ))}
          </p>
        </>
      )}

      <h3>
        Where things are
        <input className="filter" value={filter} onChange={(e) => setFilter(e.target.value)} placeholder="Filter" aria-label="Filter where things are" />
      </h3>
      <table className="grid where">
        <tbody>
          {placed.map((p) => (
            <tr key={p.id} className={recent.has(p.id) ? "new" : ""}>
              <td className="g">
                <Dot on={breaks.includes(p.id)} subject={p.id} onBreak={onBreak} />
              </td>
              <td>{p.name ? <span className="player">{p.name}</span> : refTo(p.id)}</td>
              <td className="muted">in</td>
              <td>{refTo(p.in)}</td>
              <td className="act">
                {known.has(p.id) &&
                  (moving === p.id ? (
                    <select
                      autoFocus
                      value=""
                      onBlur={() => setMoving("")}
                      onChange={(e) => {
                        if (e.target.value) onEdit({ entity: p.id, moveTo: e.target.value });
                        setMoving("");
                      }}
                      aria-label={`Move ${p.id} to`}
                    >
                      <option value="">Move to…</option>
                      {rooms.map((r) => (
                        <option key={r} value={r}>
                          {label(known.get(r)) || r}
                        </option>
                      ))}
                    </select>
                  ) : (
                    <button className="iconbtn" title={`Move ${p.id} in this game`} onClick={() => setMoving(p.id)}>
                      <Icon name="hand" />
                    </button>
                  ))}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function ChangesPane({ history, hit, breaks, refTo, onBreak }: { history: PlayHistory[]; hit: number; breaks: string[]; refTo: RefTo; onBreak: (s: string) => void }) {
  const end = useRef<HTMLDivElement>(null);
  useEffect(() => {
    end.current?.scrollIntoView({ block: "end" });
  }, [history.length]);
  if (!history.length) return <div className="empty">Nothing has changed yet.</div>;
  return (
    <div className="pane changes">
      {history.map((h) => (
        <div key={h.seq} className={`change ${h.seq === hit ? "hit" : ""} ${h.label.startsWith(">") ? "typed" : ""}`}>
          <div className="head">
            <span className="time mono">{clock(h.elapsedMs)}</span>
            <span className="label">{h.label}</span>
            {!!h.hit?.length && <span className="tag">breakpoint</span>}
          </div>
          {h.changes.length ? (
            <ul>
              {h.changes.map((c, i) => (
                <li key={i}>
                  {c.subject ? <Dot on={breaks.includes(c.subject)} subject={c.subject} onBreak={onBreak} /> : <span className="bp none" />}
                  <span>{c.text}</span>
                  {c.subject && !c.subject.startsWith("flag:") && !c.subject.startsWith("player:") && refTo(c.subject, "↗")}
                </li>
              ))}
            </ul>
          ) : (
            <p className="muted">No change to the game's state.</p>
          )}
        </div>
      ))}
      <div ref={end} />
    </div>
  );
}

function BreakpointsPane({ breaks, state, refTo, onChange }: { breaks: string[]; state: State; refTo: RefTo; onChange: (b: string[]) => void }) {
  const [text, setText] = useState("");
  const add = (e: React.FormEvent) => {
    e.preventDefault();
    const t = text.trim();
    if (t && !breaks.includes(t)) onChange([...breaks, t]);
    setText("");
  };
  return (
    <div className="pane">
      <p className="muted">The game pauses right after the command, tick or behaviour step that changes what a breakpoint watches: an entity (where it is, its states, its behaviour), a flag (flag:name) or a player. Click a dot anywhere in the debugger to add or remove one.</p>
      <form className="add wide" onSubmit={add}>
        <input value={text} onChange={(e) => setText(e.target.value)} placeholder="Entity id, or flag:name" list="play-subjects" aria-label="New breakpoint" />
        <datalist id="play-subjects">
          {state.entities.map((e) => <option key={e.id} value={e.id} />)}
          {state.flags.map((f) => <option key={f} value={"flag:" + f} />)}
        </datalist>
        <button className="btn sm" type="submit">
          <Icon name="plus" />
          Add
        </button>
      </form>
      {breaks.length ? (
        <table className="grid">
          <tbody>
            {breaks.map((b) => (
              <tr key={b}>
                <td className="g">
                  <span className="bp on" />
                </td>
                <td>{b.startsWith("flag:") ? <span className="mono">{b}</span> : refTo(b)}</td>
                <td className="act">
                  <button className="iconbtn" title="Remove" onClick={() => onChange(breaks.filter((x) => x !== b))}>
                    <Icon name="x" />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        <p className="muted">No breakpoints.</p>
      )}
    </div>
  );
}

function MessagesPane({ entries }: { entries: PlayEntry[] }) {
  const [filter, setFilter] = useState<Filter>("all");
  const [open, setOpen] = useState<number>();
  const rows = useMemo(() => entries.map(logRow).filter((r) => filter === "all" || r.group === filter || (filter === "event" && r.group !== "pane")), [entries, filter]);
  const end = useRef<HTMLDivElement>(null);
  useEffect(() => {
    end.current?.scrollIntoView({ block: "end" });
  }, [rows.length]);
  return (
    <div className="log">
      <div className="tabs left sub">
        {(["all", "event", "pane"] as Filter[]).map((f) => (
          <button key={f} className={filter === f ? "on" : ""} aria-pressed={filter === f} onClick={() => setFilter(f)}>
            {f === "all" ? "Everything" : f === "event" ? "Text" : "Panes"}
          </button>
        ))}
        <span className="r muted">{entries.length} messages</span>
      </div>
      <div className="rows mono">
        {rows.map((r) => (
          <div key={r.seq} className={`row ${r.group} ${open === r.seq ? "open" : ""}`} onClick={() => setOpen(open === r.seq ? undefined : r.seq)}>
            <span className="time">{r.time}</span>
            <span className="label">{r.label}</span>
            <span className="text">{r.text}</span>
            {open === r.seq && <pre>{JSON.stringify(entries.find((e) => e.seq === r.seq)?.message ?? entries.find((e) => e.seq === r.seq), null, 2)}</pre>}
          </div>
        ))}
        <div ref={end} />
      </div>
    </div>
  );
}

/** Where the next game starts: as players start it, or Try from here, in a
 * room with facts set and things carried. */
function TrySetup({ state, from, onFrom }: { state: State; from?: TryFrom; onFrom: (f: TryFrom | undefined) => void }) {
  const rows = useMemo(() => new Map(state.entities.map((e) => [e.id, e])), [state.entities]);
  const rooms = useMemo(() => state.entities.filter((e) => e.components.includes("room")), [state.entities]);
  const portable = useMemo(() => state.entities.filter((e) => e.components.includes("portable")), [state.entities]);
  const facts = state.facts.facts.filter((f) => f.kind !== "item" && !f.engine);
  if (!from) {
    return (
      <div className="trybar off">
        <span className="muted">Starts as players start it.</span>
        <button className="btn sm" onClick={() => onFrom({ room: "", facts: [], carry: [] })} title="Start in any room, with facts already set and things carried">
          <Icon name="pin" />
          Start somewhere else…
        </button>
      </div>
    );
  }
  const set = (patch: Partial<TryFrom>) => onFrom({ ...from, ...patch });
  const fname = (id: string) => {
    const f = state.facts.facts.find((x) => x.id === id);
    return f ? factName(f, rows) : id;
  };
  return (
    <div className="trybar" role="group" aria-label="Try from here">
      <span className="k"><Icon name="pin" />Try from</span>
      <select value={from.room} onChange={(e) => set({ room: e.target.value })} aria-label="Start in">
        <option value="">where the game starts</option>
        {rooms.map((r) => <option key={r.id} value={r.id}>{label(r) || r.id}</option>)}
      </select>
      <span className="k">with</span>
      {from.facts.map((f) => (
        <span key={f} className="chip on">
          {fname(f)}
          <button className="x" onClick={() => set({ facts: from.facts.filter((x) => x !== f) })} aria-label={`Don't set ${fname(f)}`} title="Don't set this"><Icon name="x" /></button>
        </span>
      ))}
      <select value="" onChange={(e) => e.target.value && set({ facts: [...from.facts, e.target.value] })} aria-label="Set a fact">
        <option value="">+ fact</option>
        {facts.filter((f) => !from.facts.includes(f.id)).map((f) => <option key={f.id} value={f.id}>{factName(f, rows)}</option>)}
      </select>
      <span className="k">carrying</span>
      {from.carry.map((c) => (
        <span key={c} className="chip on">
          {label(rows.get(c)) || c}
          <button className="x" onClick={() => set({ carry: from.carry.filter((x) => x !== c) })} aria-label={`Don't carry ${label(rows.get(c)) || c}`} title="Don't carry this"><Icon name="x" /></button>
        </span>
      ))}
      <select value="" onChange={(e) => e.target.value && set({ carry: [...from.carry, e.target.value] })} aria-label="Carry a thing">
        <option value="">+ thing</option>
        {portable.filter((p) => !from.carry.includes(p.id)).map((p) => <option key={p.id} value={p.id}>{label(p) || p.id}</option>)}
      </select>
      <button className="btn sm r" onClick={() => onFrom(undefined)} title="Start as players start it, in the lobby">Start as players do</button>
    </div>
  );
}
