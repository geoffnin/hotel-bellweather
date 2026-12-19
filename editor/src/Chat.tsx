// The Dialogue workspace's chat: talk to an NPC as a player standing next to
// them would, from a setup the author picks (rapport, flags, things carried,
// topics already heard), without playing up to that point. The game answers:
// every message replays the whole chat on a fresh game of the working copy,
// so an edit to a line, or a change to the setup, shows at once.
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, type AssistProposal, type AssistResult, type Json, type ProbeResult, type State, type TalkResult } from "./api";
import { compose, dialogueFlags, gap, dialogueTopics, MODES, toggle, type Chat, type Mode } from "./chatmodel";
import { Icon } from "./icons";
import { label } from "./model";
import { BANDS } from "./linesmodel";

export function ChatPanes({ d, state, speakers, chat, onChat, head, onLine, file, onAccept }: {
  d: Json;
  state: State;
  /** The NPCs who speak this file. */
  speakers: string[];
  chat: Chat;
  onChat: (c: Chat) => void;
  head: ReactNode;
  /** Shows a line of the file (topic dialogue) by index. */
  onLine?: (index: number) => void;
  file: string;
  /** Accepts an AI proposal, as one undoable step. */
  onAccept: (p: AssistProposal, revision: number) => void;
}) {
  const rows = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state]);
  const name = (id: string) => label(rows.get(id), rows) || id;
  const npc = chat.setup.npc && speakers.includes(chat.setup.npc) ? chat.setup.npc : speakers[0] ?? "";
  // The name a player would type: "a clerk" is typed "clerk".
  const npcName = name(npc).toLowerCase().replace(/^(a|an|the) /, "");
  const [mode, setMode] = useState<Mode>("ask");
  const [input, setInput] = useState("");
  const [result, setResult] = useState<TalkResult>();
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const end = useRef<HTMLDivElement>(null);
  // AI help: the message being worked on, and the probe's findings.
  const [fix, setFix] = useState<{ turn: number; typed: string }>();
  const [probe, setProbe] = useState<{ busy: boolean; result?: ProbeResult; error?: string }>();
  // The right-hand panel: the setup, or AI help beside the chat.
  const [side, setSide] = useState<"setup" | "ai">("setup");
  const topicChat = ((d.lines as unknown[] | undefined)?.length ?? 0) > 0;

  const flags = useMemo(() => [...new Set([...state.flags, ...dialogueFlags(d), ...chat.setup.flags])].sort(), [state.flags, d, chat.setup.flags]);
  const topics = useMemo(() => [...new Set([...dialogueTopics(d), ...chat.setup.topics])].sort(), [d, chat.setup.topics]);
  // Things chosen earlier stay listed, so one that is no longer portable
  // (or was reverted away) can be unticked.
  const portable = useMemo(() => [...new Set([...state.entities.filter((r) => r.components.includes("portable")).map((r) => r.id), ...chat.setup.carrying])], [state, chat.setup.carrying]);

  // Replay after every change to the chat, its setup or the world.
  const req = JSON.stringify({ ...chat.setup, npc, typed: chat.typed });
  useEffect(() => {
    if (!npc) {
      setResult(undefined);
      return;
    }
    let live = true;
    setBusy(true);
    api.talk(JSON.parse(req)).then(
      (r) => {
        if (!live) return;
        setResult(r);
        setProblem("");
        setBusy(false);
      },
      (e: Error) => {
        if (!live) return;
        // Don't leave the last setup's answers standing as this one's.
        setResult(undefined);
        setProblem(e.message);
        setBusy(false);
      },
    );
    return () => {
      live = false;
    };
  }, [req, state.revision, npc]);
  useEffect(() => {
    if (!fix) end.current?.scrollIntoView({ block: "end" });
  }, [result, fix]);
  const fixing = fix && chat.typed[fix.turn] === fix.typed ? fix.turn : -1;
  const setupReq = { ...chat.setup, npc };
  // A probe answers for one setup: closing it, or changing the setup,
  // drops whatever it was waiting for.
  const probeRun = useRef(0);
  const probeKey = JSON.stringify({ ...setupReq, file });
  useEffect(() => {
    probeRun.current++;
    setProbe(undefined);
  }, [probeKey]);
  // A world edit drops a probe still running, whose replies came from the
  // old world; finished results stay, so accepting a fix keeps the list.
  const probeBusy = probe?.busy ?? false;
  useEffect(() => {
    if (!probeBusy) return;
    probeRun.current++;
    setProbe(undefined);
  }, [state.revision]);
  const closeProbe = () => {
    probeRun.current++;
    setProbe(undefined);
  };
  const runProbe = () => {
    setSide("ai");
    setProbe({ busy: true });
    const run = ++probeRun.current;
    api.probe({ ...setupReq, file }).then(
      (r) => run === probeRun.current && setProbe({ busy: false, result: r }),
      (e: Error) => run === probeRun.current && setProbe({ busy: false, error: e.message }),
    );
  };

  const setup = (s: Partial<Chat["setup"]>) => onChat({ ...chat, setup: { ...chat.setup, npc, ...s } });
  const command = compose(mode, npcName, input);
  const send = () => {
    if (!command) return;
    onChat({ setup: { ...chat.setup, npc }, typed: [...chat.typed, command] });
    setInput("");
  };
  const band = BANDS.find((b) => chat.setup.rapport >= b.min && chat.setup.rapport <= b.max);
  const after = result?.state;

  return (
    <>
      <div className="area">
        {head}
        <div className="abody chat">
          <div className="lines">
            {chat.typed.length === 0 && (
              <p className="sys">
                You stand beside {name(npc) || "the NPC"} with the setup on the right. Pick how to speak, type what a player would, and the game answers. The chat replays from the start after every edit, so change a line or the setup and the answers change with it.
              </p>
            )}
            {(result?.turns ?? []).map((t, i) => (
              <div key={i} className={`turn ${fixing === i ? "fixing" : ""}`}>
                <p className="typed">
                  &gt; {t.typed}
                  {topicChat && gap(t) && <span className="badge">no topic matched</span>}
                  {topicChat && (
                    <button className={`flag ${gap(t) ? "hot" : ""}`} onClick={() => {
                        if (fixing === i) return setFix(undefined);
                        setFix({ turn: i, typed: t.typed });
                        setSide("ai");
                      }} title="Ask AI help for a better reply">
                      <Icon name="sparkle" />
                      Needs work
                    </button>
                  )}
                </p>
                {t.error && <p className="error">{t.error.message}</p>}
                {t.said.map((e, j) => (
                  <p key={j} className={e.kind === "dialogue" ? "npc" : e.stream === "world" ? "world" : e.kind === "topics" ? "tnote" : "other"}>
                    {e.runs?.length ? e.runs.map((r, k) => (r.style === "topic" ? <span key={k} className="topic">{r.text}</span> : <span key={k}>{r.text}</span>)) : e.text}
                    {e.kind === "dialogue" && typeof e.data?.line === "number" && onLine && (
                      <button className="why" onClick={() => onLine(e.data!.line as number)} title="Show this line">
                        line {(e.data.line as number) + 1}
                        {e.data.topic ? ` · ${name(String(e.data.topic))}` : ""}
                      </button>
                    )}
                  </p>
                ))}
                {t.heard && !topicChat && (
                  <p className="why">
                    {t.heard.outcome === "answer" ? `matched ${t.heard.question}` : t.heard.outcome === "clarify" ? `unsure: ${t.heard.choices?.join(" or ")}` : "not understood"}
                    {!!t.heard.candidates?.length && ` · ${t.heard.candidates.slice(0, 3).map((c) => `${c.question} ${c.score.toFixed(2)}`).join(", ")}`}
                  </p>
                )}
              </div>
            ))}
            {problem && <p className="error">{problem}</p>}
            <div ref={end} />
          </div>
          <div className="modes" role="radiogroup" aria-label="How to speak">
            {MODES.filter((m) => topicChat || !["charm", "press", "show"].includes(m)).map((m) => (
              <button key={m} role="radio" aria-checked={mode === m} className={mode === m ? "on" : ""} onClick={() => setMode(m)}>{m}</button>
            ))}
            <span className="muted mono preview">{command ? `> ${command}` : mode === "show" ? "name a thing to show" : "type a command"}</span>
            {busy && <span className="muted">…</span>}
            {topicChat && (
              <button className="btn sm probebtn" disabled={probe?.busy} onClick={runProbe} title="AI help writes what players might say to this NPC, and the game answers each">
                <Icon name="sparkle" />
                Probe for gaps
              </button>
            )}
          </div>
          <div className="prompt">
            <span className="caret">&gt;</span>
            <input
              value={input}
              disabled={!npc}
              readOnly={mode === "talk"}
              autoFocus
              placeholder={mode === "talk" ? "Press Enter to greet" : mode === "show" ? "a thing you carry" : mode === "command" ? "any command, such as look" : "about the key"}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && send()}
              aria-label="Say"
            />
            <button className="btn sm pri" disabled={!command} onClick={send}>Say</button>
          </div>
        </div>
      </div>

      <div className="area insp">
        <div className="ahead">
          <div className="tabs" role="tablist">
            <button role="tab" aria-selected={side === "setup"} className={side === "setup" ? "on" : ""} onClick={() => setSide("setup")}>Setup</button>
            {topicChat && (
              <button role="tab" aria-selected={side === "ai"} className={side === "ai" ? "on" : ""} onClick={() => setSide("ai")}>
                <Icon name="sparkle" />
                AI help
              </button>
            )}
          </div>
          <span className="r">
            <button className="iconbtn" title="Take back the last message" disabled={!chat.typed.length} onClick={() => onChat({ ...chat, typed: chat.typed.slice(0, -1) })}><Icon name="undo" /></button>
            <button className="iconbtn" title="Clear the chat" disabled={!chat.typed.length} onClick={() => onChat({ ...chat, typed: [] })}><Icon name="trash" /></button>
          </span>
        </div>
        {side === "ai" && topicChat ? (
          <div className="abody chatsetup aiside">
            {fixing < 0 && !probe && (
              <p className="muted">Press Needs work beside a message in the chat to have AI help propose a better reply, or Probe for gaps to see what players might say that nothing answers.</p>
            )}
            {fixing >= 0 && result?.turns[fixing] && (
              <Assist
                key={JSON.stringify({ ...setupReq, file, typed: chat.typed.slice(0, fixing + 1) })}
                turn={result.turns[fixing]}
                req={{ ...setupReq, typed: chat.typed, file, turn: fixing }}
                onAccept={(p, r) => { onAccept(p, r); setFix(undefined); }}
                onClose={() => setFix(undefined)}
              />
            )}
            {probe && (
              <div className="probe">
                <div className="lh">
                  What players might say
                  <button className="iconbtn" title="Close" onClick={closeProbe}><Icon name="x" /></button>
                </div>
                {probe.busy && <p className="sys">Asking the AI what players would try, then playing each…</p>}
                {probe.error && <p className="error">{probe.error}</p>}
                {probe.result && (
                  <>
                    <p className="sys">
                      {probe.result.lines.filter((l) => l.gap).length} of {probe.result.lines.length} fall through · {probe.result.model}
                    </p>
                    {[...probe.result.lines].sort((a, b) => Number(!!b.gap) - Number(!!a.gap)).map((l, i) => (
                      <div key={i} className={`pline ${l.gap ? "gap" : ""}`}>
                        <div>
                          <span className="typed">&gt; {l.typed}</span>
                          <span className="muted"> · {l.why}</span>
                        </div>
                        <div className="npc">{l.reply}</div>
                        {l.gap && <span className="badge">{l.gap}</span>}
                        <button className="btn sm" onClick={() => onChat({ setup: setupReq, typed: [...chat.typed, l.typed] })}>Add to chat</button>
                      </div>
                    ))}
                  </>
                )}
              </div>
            )}
          </div>
        ) : (
        <div className="abody chatsetup">
          <p className="muted">What is true before the first message. Changing it replays the chat.</p>
          {speakers.length > 1 && (
            <label className="fld">
              <span>Talking to</span>
              <select value={npc} onChange={(e) => setup({ npc: e.target.value })}>
                {speakers.map((s) => <option key={s} value={s}>{name(s)}</option>)}
              </select>
            </label>
          )}
          {topicChat && (
            <label className="fld">
              <span>Rapport</span>
              <input type="number" value={chat.setup.rapport} onChange={(e) => setup({ rapport: Number(e.target.value) || 0 })} />
              <span className="muted">{band?.name ?? ""}</span>
            </label>
          )}
          <Checks title="Flags set" all={flags} on={chat.setup.flags} show={(f) => f} onChange={(f) => setup({ flags: f })} empty="No flags in this world." />
          <Checks title="Carrying" all={portable} on={chat.setup.carrying} show={name} onChange={(c) => setup({ carrying: c })} empty="Nothing in this world can be carried." />
          {topicChat && <Checks title="Topics already heard of" all={topics} on={chat.setup.topics} show={name} onChange={(t) => setup({ topics: t })} empty="No topics yet." />}
          {after && (
            <div className="after">
              <div className="lh">After the chat</div>
              {topicChat && <div>Rapport {after.rapport}</div>}
              <div>Flags: {after.flags.length ? after.flags.join(", ") : "none"}</div>
              <div>Carrying: {after.carrying.length ? after.carrying.map(name).join(", ") : "nothing"}</div>
              {topicChat && <div>Topics: {after.topics.length ? after.topics.map(name).join(", ") : "none"}</div>}
            </div>
          )}
        </div>
        )}
      </div>
    </>
  );
}

/** AI help for one reply: a note, then proposals to accept. */
function Assist({ turn, req, onAccept, onClose }: {
  turn: TalkResult["turns"][number];
  req: Parameters<typeof api.assist>[0] extends infer R ? Omit<R, "note"> : never;
  onAccept: (p: AssistProposal, revision: number) => void;
  onClose: () => void;
}) {
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [res, setRes] = useState<AssistResult>();
  const [error, setError] = useState("");
  const ask = () => {
    setBusy(true);
    setError("");
    api.assist({ ...req, note }).then(
      (r) => {
        setRes(r);
        setBusy(false);
      },
      (e: Error) => {
        setError(e.message);
        setBusy(false);
      },
    );
  };
  return (
    <div className="assist">
      <div className="lh">
        Make this reply better
        <button className="iconbtn" title="Close" onClick={onClose}><Icon name="x" /></button>
      </div>
      <div className="quote">
        <div className="typed">&gt; {turn.typed}</div>
        {turn.said.filter((e) => e.kind === "dialogue" || e.stream === "world").map((e, j) => <div key={j} className="npc">{e.text}</div>)}
        {turn.error && <div className="error">{turn.error.message}</div>}
      </div>
      <textarea value={note} onChange={(e) => setNote(e.target.value)} placeholder="What should happen instead? (optional) For example: he says they're full, apart from a room nobody books." rows={2} />
      <div className="row">
        <button className="btn sm pri" disabled={busy} onClick={ask}>
          <Icon name="sparkle" />
          {busy ? "Asking…" : res ? "Ask again" : "Ask AI"}
        </button>
        <span className="muted">Sends this NPC's dialogue, the world's names, the writing rules and the chat so far.</span>
      </div>
      {error && <p className="error">{error}</p>}
      {res && (
        <>
          <p className="sys">{res.diagnosis} <span className="mono">· {res.model}</span></p>
          {res.proposals.map((p, i) => (
            <div key={i} className={`proposal ${p.problem ? "bad" : ""}`}>
              <div className="ptitle">{p.title}</div>
              {p.why && <div className="muted">{p.why}</div>}
              <ul>
                {p.changes.map((c, j) => <li key={j}>{c}</li>)}
              </ul>
              {p.reply && <div className="preview">With this: <span className="npc">{p.reply}</span></div>}
              {p.problem && <p className="error">Can't use it: {p.problem}</p>}
              <button className="btn sm pri" disabled={!!p.problem} onClick={() => onAccept(p, res.revision)}>
                <Icon name="check" />
                Accept
              </button>
            </div>
          ))}
        </>
      )}
    </div>
  );
}

function Checks({ title, all, on, show, onChange, empty }: { title: string; all: string[]; on: string[]; show: (id: string) => string; onChange: (v: string[]) => void; empty: string }) {
  return (
    <div className="checks">
      <div className="lh">{title}</div>
      {all.length === 0 && <div className="muted">{empty}</div>}
      {all.map((x) => (
        <label key={x}>
          <input type="checkbox" checked={on.includes(x)} onChange={(e) => onChange(toggle(on, x, e.target.checked))} /> {show(x)}
        </label>
      ))}
    </div>
  );
}
