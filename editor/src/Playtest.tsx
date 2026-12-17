import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, type PlayEntry, type PlayItem, type PlayStatus, type State } from "./api";
import { BotsView } from "./Bots";
import { Icon } from "./icons";
import { label } from "./model";
import { logRow, merge, transcript } from "./playmodel";

type Filter = "all" | "event" | "pane";

/** The Playtest workspace: play the world yourself, or let LLM bots play it. */
export function PlaytestView({ state, onSelect, onError, onSettings }: { state: State; onSelect: (id: string) => void; onError: (text: string) => void; onSettings: () => void }) {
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
  return mode === "play" ? <PlayView state={state} tabs={tabs} onSelect={onSelect} onError={onError} /> : <BotsView state={state} tabs={tabs} onError={onError} onSettings={onSettings} />;
}

/** Play the world being edited, unsaved edits included, with every message
 * the game sends in a log alongside. */
function PlayView({ state, tabs, onSelect, onError }: { state: State; tabs: React.ReactNode; onSelect: (id: string) => void; onError: (text: string) => void }) {
  const [status, setStatus] = useState<PlayStatus>();
  const [entries, setEntries] = useState<PlayEntry[]>([]);
  const [name, setName] = useState("Tester");
  const [input, setInput] = useState("");
  const [busy, setBusy] = useState(false);
  const [filter, setFilter] = useState<Filter>("all");
  const [open, setOpen] = useState<number>();
  // The commands typed this game, for the up and down arrows.
  const typed = useRef<string[]>([]);
  const back = useRef(0);
  const gen = useRef(-1);
  const last = useRef(-1);
  const inputRef = useRef<HTMLInputElement>(null);

  const take = useCallback((s: PlayStatus, fresh = false) => {
    if (fresh || s.generation !== gen.current) {
      gen.current = s.generation;
      last.current = -1;
      setEntries([]);
      setOpen(undefined);
    }
    setStatus(s);
    if (s.entries.length) {
      last.current = s.entries.at(-1)!.seq;
      setEntries((log) => merge(log, s.entries));
    }
  }, []);

  const poll = useCallback(async () => {
    const after = last.current;
    const s = await api.playtest(after);
    // A different game started: read its log from the start.
    if (s.generation !== gen.current && after >= 0) take(await api.playtest(-1), true);
    else take(s);
  }, [take]);

  useEffect(() => {
    poll().catch((e) => onError(e.message));
  }, [poll, onError]);
  // The game's clock moves it on between commands, so poll while it runs.
  const running = !!status?.running;
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => poll().catch(() => {}), 700);
    return () => clearInterval(t);
  }, [running, poll]);

  const start = async () => {
    setBusy(true);
    try {
      typed.current = [];
      take(await api.playStart(name), true);
      inputRef.current?.focus();
    } catch (e) {
      onError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const stop = async () => {
    try {
      take(await api.playStop());
    } catch (e) {
      onError((e as Error).message);
    }
  };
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
  const rows = useMemo(() => entries.map(logRow).filter((r) => filter === "all" || r.group === filter || (filter === "event" && r.group !== "pane")), [entries, filter]);
  const known = useMemo(() => new Map(state.entities.map((e) => [e.id, e])), [state.entities]);
  const stale = running && status?.revision !== undefined && status.revision !== state.revision;
  const game = status?.game;

  const transcriptEnd = useRef<HTMLDivElement>(null);
  const logEnd = useRef<HTMLDivElement>(null);
  useEffect(() => {
    transcriptEnd.current?.scrollIntoView({ block: "end" });
  }, [lines.length]);
  useEffect(() => {
    logEnd.current?.scrollIntoView({ block: "end" });
  }, [rows.length]);

  const link = (x: PlayItem | { id: string; name?: string }, icon: string) =>
    known.has(x.id) ? (
      <button key={x.id} className="chip" title={`Show ${x.id} in the inspector`} onClick={() => onSelect(x.id)}>
        <Icon name={icon} />
        {x.name || x.id}
      </button>
    ) : (
      <span key={x.id} className="chip">{x.name || x.id}</span>
    );

  return (
    <div className="area playws">
      <div className="ahead">
        <Icon name="play" />
        <span className="t">Playtest</span>
        {tabs}
        {running ? (
          <span className="state">
            Playing {status?.world} as {game?.self.name} · {game?.phase}
          </span>
        ) : (
          <span className="state muted">No game running</span>
        )}
        {stale && (
          <span className="stale" title="The game plays the world as it was when it started">
            <Icon name="warn" />
            Edited since this game started
          </span>
        )}
        <span className="r">
          <input className="name" value={name} onChange={(e) => setName(e.target.value)} title="Player name" aria-label="Player name" maxLength={32} onKeyDown={(e) => e.key === "Enter" && void start()} />
          <button className={`btn sm ${!running || stale ? "pri" : ""}`} disabled={busy || !!state.problem} onClick={start} title={state.problem ? "The world doesn't load, so it can't be played" : "Start a new game of the world as it is now, unsaved edits included"}>
            <Icon name={running ? "reload" : "play"} />
            {running ? "Restart" : "Start"}
          </button>
          <button className="btn sm" disabled={!running} onClick={stop} title="End the game">
            <Icon name="stop" />
            Stop
          </button>
        </span>
      </div>
      {!status ? (
        <div className="empty">Loading…</div>
      ) : !running && !entries.length ? (
        <div className="placeholder">
          <div className="card">
            <Icon name="play" />
            <h1>Play the world you're editing</h1>
            <p>Start runs a game of the world as it is in the editor, unsaved edits included, with you as its only player. Everything the game sends you is logged on the right. Room, things and inventory link back to their entities.</p>
            <p className="muted">
              After an edit, Restart to play it. To let LLM players try it, switch to Bots.
            </p>
            <button className="btn pri" disabled={busy || !!state.problem} onClick={start}>
              <Icon name="play" />
              Start as {name.trim() || "Tester"}
            </button>
          </div>
        </div>
      ) : (
        <div className="playbody">
          <section className="game">
            <div className="lines">
              {lines.map((l) => (
                <p key={l.seq} className={l.kind}>
                  {l.kind === "typed" ? "> " : ""}
                  {l.text}
                </p>
              ))}
              <div ref={transcriptEnd} />
            </div>
            {game && (
              <div className="here">
                {game.room.id && (
                  <>
                    <span className="k">Here</span>
                    {link({ id: game.room.id, name: label(known.get(game.room.id)) }, "room")}
                  </>
                )}
                {!!game.items?.length && <span className="k">Things</span>}
                {game.items?.map((i) => link(i, "item"))}
                <span className="k">Carrying</span>
                {game.inventory?.length ? game.inventory.map((i) => link(i, "item")) : <span className="muted">nothing</span>}
              </div>
            )}
            <div className="prompt">
              <span className="caret">&gt;</span>
              <input ref={inputRef} value={input} disabled={!running} placeholder={running ? "Type a command, such as look or help" : "Start a game to play"} onChange={(e) => setInput(e.target.value)} onKeyDown={key} aria-label="Command" />
            </div>
          </section>
          <section className="log">
            <div className="tabs left">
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
              <div ref={logEnd} />
            </div>
          </section>
        </div>
      )}
    </div>
  );
}
