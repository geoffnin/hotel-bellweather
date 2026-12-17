import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, type BotFeedLine, type BotStatus, type State } from "./api";
import { botKey, clock, defaultRun, lineKind, mergeFeed, money, totals } from "./botsmodel";
import { Icon } from "./icons";

/** The Playtest workspace's Bots tab: LLM players (tests/playtest) play the
 * world being edited, unsaved edits included, and the tab shows each bot's
 * plans, commands and notes as they happen, then the run's report. */
export function BotsView({ state, tabs, onError }: { state: State; tabs: React.ReactNode; onError: (text: string) => void }) {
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
  const running = !!status?.run?.running;
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => poll().catch(() => {}), 1000);
    return () => clearInterval(t);
  }, [running, poll]);

  // While the user approves a Connect in the browser, watch for the key.
  const connecting = !!status?.setup.providers.some((p) => p.connecting);
  useEffect(() => {
    if (!connecting) return;
    const t = setInterval(() => poll().catch(() => {}), 2000);
    return () => clearInterval(t);
  }, [connecting, poll]);
  const [approveURL, setApproveURL] = useState("");
  const connect = async (provider: string) => {
    try {
      const res = await api.botsConnect(provider);
      if (!res.opened) window.open(res.url, "_blank", "noopener");
      setApproveURL(res.url);
      await poll();
    } catch (e) {
      onError((e as Error).message);
    }
  };
  const disconnect = async (provider: string) => {
    try {
      take(await api.botsDisconnect(provider));
    } catch (e) {
      onError((e as Error).message);
    }
  };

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
  useEffect(() => {
    feedEnd.current?.scrollIntoView({ block: "end" });
  }, [shown.length]);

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
                <li key={p.name} className={p.hasKey ? "ok" : ""}>
                  <Icon name={p.hasKey ? "check" : "x"} />
                  <span>{p.name}</span>
                  {p.connect ? (
                    p.connecting ? (
                      <span className="muted small">Waiting for approval…</span>
                    ) : p.hasKey ? (
                      <button className="btn sm" disabled={running} onClick={() => disconnect(p.name)} title={`Remove ${p.keyEnv} from .env`}>
                        Disconnect
                      </button>
                    ) : (
                      <button className="btn sm" onClick={() => connect(p.name)} title={`Sign in to ${p.name} in your browser; the key it hands back goes into .env as ${p.keyEnv}`}>
                        Connect
                      </button>
                    )
                  ) : (
                    <span className="mono muted">{p.keyEnv}</span>
                  )}
                </li>
              ))}
            </ul>
            {connecting && approveURL && (
              <p className="muted small">
                Approve in the browser tab that opened. No tab?{" "}
                <a href={approveURL} target="_blank" rel="noopener noreferrer">
                  Open the approval page
                </a>
                .
              </p>
            )}
            <p className="muted small">
              Keys come from the environment or <span className="mono">.env</span> beside the playtest folder, and never leave the editor. Connect signs in with your browser and saves the key there for you. Models without a key are skipped.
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
                <p className="muted">{ready ? (withKey.length ? `Keys set: ${withKey.map((p) => p.name).join(", ")}.` : "This run needs no keys: its bots follow scripts.") : "None of this run's models has a key yet. Press Connect beside openrouter, or put a key such as GEMINI_API_KEY (free from Google AI Studio) in .env."}</p>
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
                <button className={view === "feed" ? "on" : ""} onClick={() => setView("feed")}>
                  Live {only ? `· ${only.split("/")[1]}` : ""}
                </button>
                <button className={view === "report" ? "on" : ""} disabled={!run.report} onClick={() => setView("report")} title={run.report ? "report.md" : "The report is written when the run ends"}>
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
