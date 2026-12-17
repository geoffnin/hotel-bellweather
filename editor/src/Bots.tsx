import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, type BotFeedLine, type BotStatus, type State } from "./api";
import { botKey, clock, defaultRun, lineKind, mergeFeed, money, totals } from "./botsmodel";
import { Icon } from "./icons";
import { settingsChanged } from "./Settings";

/** The Playtest workspace's Bots tab: LLM players (tests/playtest) play the
 * world being edited, unsaved edits included, and the tab shows each bot's
 * plans, commands and notes as they happen, then the run's report. */
export function BotsView({ state, tabs, onError, onSettings }: { state: State; tabs: React.ReactNode; onError: (text: string) => void; onSettings: () => void }) {
  const [status, setStatus] = useState<BotStatus>();
  const [feed, setFeed] = useState<BotFeedLine[]>([]);
  const [file, setFile] = useState("");
  const [groups, setGroups] = useState("");
  const [budget, setBudget] = useState("");
  const [speed, setSpeed] = useState("");
  const [busy, setBusy] = useState(false);
  const [only, setOnly] = useState<string>();
  const [view, setView] = useState<"feed" | "report">("feed");
  const runId = useRef(-1);
  const last = useRef(-1);

  const take = useCallback((s: BotStatus) => {
    const id = s.run?.id ?? -1;
    // Run ids only grow, so a late answer about an older run is stale.
    if (id < runId.current) return;
    if (id !== runId.current) {
      runId.current = id;
      last.current = -1;
      setFeed([]);
      setOnly(undefined);
      setView("feed");
    }
    setStatus(s);
    const more = s.run?.feed ?? [];
    if (more.length) {
      last.current = more.at(-1)!.seq;
      setFeed((held) => mergeFeed(held, more));
    }
  }, []);

  const poll = useCallback(async () => {
    const s = await api.bots(last.current);
    // A different run: read its feed from the start.
    if ((s.run?.id ?? -1) !== runId.current && last.current >= 0) {
      last.current = -1;
      take(await api.bots(-1));
    } else take(s);
  }, [take]);

  useEffect(() => {
    poll().catch((e) => onError(e.message));
  }, [poll, onError]);
  // Keys may have changed in Settings.
  useEffect(() => {
    const again = () => void poll().catch(() => {});
    window.addEventListener(settingsChanged, again);
    return () => window.removeEventListener(settingsChanged, again);
  }, [poll]);
  const running = !!status?.run?.running;
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => poll().catch(() => {}), 1000);
    return () => clearInterval(t);
  }, [running, poll]);

  const runs = useMemo(() => status?.setup.runs ?? [], [status?.setup.runs]);
  useEffect(() => {
    if (!file && runs.length) setFile(defaultRun(runs));
  }, [file, runs]);
  const chosen = runs.find((r) => r.file === file);

  // Ticks the elapsed time while the run goes.
  const [, tick] = useState(0);
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => tick((n) => n + 1), 1000);
    return () => clearInterval(t);
  }, [running]);

  const start = async () => {
    setBusy(true);
    try {
      const n = (s: string) => (s.trim() === "" ? 0 : Number(s));
      take(await api.botsStart({ file, groups: n(groups), budget: n(budget), speed: n(speed) }));
    } catch (e) {
      onError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const stop = async () => {
    setBusy(true);
    try {
      take(await api.botsStop());
    } catch (e) {
      onError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const run = status?.run;
  const setup = status?.setup;
  const withKey = setup?.providers.filter((p) => p.hasKey) ?? [];
  const ready = !!chosen?.ready;
  const stale = run && run.revision !== state.revision;
  const shown = useMemo(() => (only ? feed.filter((l) => botKey(l) === only) : feed), [feed, only]);
  const sum = totals(run?.bots ?? []);
  const feedEnd = useRef<HTMLDivElement>(null);
  // Follow the newest line, also once the feed is at its cap (its length
  // stops changing then) and on coming back from the report.
  const newest = shown.at(-1)?.seq;
  useEffect(() => {
    feedEnd.current?.scrollIntoView({ block: "end" });
  }, [newest, view]);

  const number = (value: string, set: (v: string) => void, placeholder: number | undefined, label: string, step: string) => (
    <label className="field" title={`${label}; blank uses the run file's ${placeholder ?? ""}`}>
      <span>{label}</span>
      <input type="number" min="0" step={step} value={value} placeholder={placeholder === undefined ? "" : String(placeholder)} onChange={(e) => set(e.target.value)} disabled={running} />
    </label>
  );

  return (
    <div className="area playws botsws">
      <div className="ahead">
        <Icon name="npc" />
        <span className="t">Playtest</span>
        {tabs}
        {run ? (
          <span className="state">
            {run.running ? "Running" : "Finished"} {run.file.replace(/^runs\//, "").replace(/\.textproto$/, "")} · {run.bots.length} bots · {money(run.spent)} of {money(run.budget)} · {clock((run.running ? Date.now() : Date.parse(run.started) + (feed.at(-1)?.at ?? 0)) - Date.parse(run.started))}
          </span>
        ) : (
          <span className="state muted">No bot run yet</span>
        )}
        {stale && (
          <span className="stale" title="The bots play the world as it was when the run started">
            <Icon name="warn" />
            Edited since this run started
          </span>
        )}
        <span className="r">
          {running ? (
            <button className="btn sm" disabled={busy} onClick={stop} title="Stop every bot; the run still writes its report">
              <Icon name="stop" />
              Stop
            </button>
          ) : (
            <button className="btn sm pri" disabled={busy || !setup?.folder || !file || !!state.problem || !ready} onClick={start} title={state.problem ? "The world doesn't load, so it can't be played" : "Start bots playing the world as it is now, unsaved edits included"}>
              <Icon name="play" />
              Run bots
            </button>
          )}
        </span>
      </div>
      {!status ? (
        <div className="empty">Loading…</div>
      ) : !setup?.folder ? (
        <div className="placeholder">
          <div className="card">
            <Icon name="npc" />
            <h1>No playtest folder</h1>
            <p>{setup?.problem}</p>
          </div>
        </div>
      ) : (
        <div className="botsbody">
          <aside className="setup">
            <h3>Run</h3>
            <label className="field wide">
              <span>Run file</span>
              <select value={file} onChange={(e) => setFile(e.target.value)} disabled={running}>
                {runs.map((r) => (
                  <option key={r.file} value={r.file} disabled={!!r.problem}>
                    {r.name}
                    {r.problem ? " (doesn't load)" : ""}
                  </option>
                ))}
              </select>
            </label>
            {chosen?.problem && <p className="problem">{chosen.problem}</p>}
            <div className="row3">
              {number(groups, setGroups, chosen?.groups, "Groups", "1")}
              {number(budget, setBudget, chosen?.budget, "Budget $", "0.5")}
              {number(speed, setSpeed, chosen?.speed, "Speed ×", "1")}
            </div>
            {chosen && !!chosen.personas.length && (
              <p className="muted small">Personas: {chosen.personas.join(", ")}. Groups of 1 to 4 are drawn from them at random.</p>
            )}
            <h3>Providers</h3>
            <ul className="providers">
              {setup.providers.map((p) => (
                <li key={p.name} className={p.hasKey ? "ok" : ""} title={p.hasKey ? `${p.keyEnv} is set` : `${p.keyEnv} isn't set`}>
                  <Icon name={p.hasKey ? "check" : "x"} />
                  <span>{p.name}</span>
                </li>
              ))}
            </ul>
            <p className="muted small">
              Models without a key are skipped.{" "}
              <button className="linkbtn" onClick={onSettings}>
                Set keys in Settings
              </button>
            </p>
            {!!run?.skipped?.length && <p className="muted small">Skipped this run: {run.skipped.join("; ")}</p>}
            {run?.dir && (
              <>
                <h3>Results</h3>
                <p className="mono small path">{run.dir}</p>
              </>
            )}
          </aside>
          {!run ? (
            <div className="placeholder">
              <div className="card">
                <Icon name="npc" />
                <h1>Let bots play the world you're editing</h1>
                <p>Run bots starts LLM players on the world as it is in the editor, unsaved edits included. Each group gets its own game. You'll see each bot's plans, commands and notes here as they play, then the run's report.</p>
                <p className="muted">{ready ? (withKey.length ? `Keys set: ${withKey.map((p) => p.name).join(", ")}.` : "This run needs no keys: its bots follow scripts.") : "None of this run's models has a key yet. Add one in Settings (the gear at the top right): Connect OpenRouter, or paste a free Gemini key."}</p>
              </div>
            </div>
          ) : (
            <section className="runview">
              {run.error && (
                <div className="runerror">
                  <Icon name="warn" />
                  {run.error}
                </div>
              )}
              <table className="bots">
                <thead>
                  <tr>
                    <th>Group</th>
                    <th>Bot</th>
                    <th>Model</th>
                    <th className="n">Turns</th>
                    <th className="n">Cmds</th>
                    <th className="n">Refused</th>
                    <th className="n">Notes</th>
                    <th className="n">Cost</th>
                    <th>Now</th>
                  </tr>
                </thead>
                <tbody>
                  {run.bots.map((b) => (
                    <tr key={botKey(b)} className={only === botKey(b) ? "on" : ""} onClick={() => setOnly(only === botKey(b) ? undefined : botKey(b))} title="Show only this bot's lines">
                      <td>{b.group}</td>
                      <td>
                        {b.name} <span className="muted">{b.persona}</span>
                      </td>
                      <td className="mono muted">{b.model}</td>
                      <td className="n">{b.turns}</td>
                      <td className="n">{b.commands}</td>
                      <td className="n">{b.refused}</td>
                      <td className="n">{b.notes}</td>
                      <td className="n">{money(b.cost)}</td>
                      <td className={`now ${b.stopped ? "stopped" : ""}`}>{b.stopped ? `Stopped: ${b.stopped}` : b.last}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <div className="tabs left">
                <button className={view === "feed" ? "on" : ""} aria-pressed={view === "feed"} onClick={() => setView("feed")}>
                  Live {only ? `· ${only.split("/")[1]}` : ""}
                </button>
                <button className={view === "report" ? "on" : ""} aria-pressed={view === "report"} disabled={!run.report} onClick={() => setView("report")} title={run.report ? "report.md" : "The report is written when the run ends"}>
                  Report
                </button>
                <span className="r muted">
                  {sum.turns} turns · {sum.commands} commands · {sum.notes} notes{run.running ? ` · ${sum.playing} playing` : ""}
                </span>
              </div>
              {view === "report" && run.report ? (
                <pre className="report">{run.report}</pre>
              ) : (
                <div className="rows mono feed">
                  {shown.map((l) => (
                    <div key={l.seq} className={`row ${lineKind(l.line)}`}>
                      <span className="time">{clock(l.at)}</span>
                      <span className="label">
                        {l.group}·{l.bot}
                      </span>
                      <span className="text">{l.line}</span>
                    </div>
                  ))}
                  {!shown.length && <div className="muted pad">{run.running ? "Waiting for the first turn…" : "Nothing happened."}</div>}
                  <div ref={feedEnd} />
                </div>
              )}
            </section>
          )}
        </div>
      )}
    </div>
  );
}
