// The Dialogue workspace: one NPC dialogue file at a time. The middle shows
// every question with its reply, the words in each line that hint at other
// questions, and the questions nothing hints at; the right edits the
// selection with the same schema forms as the Inspector. Edits go to the
// dialogue file's working copy and are saved with the world.
import { useEffect, useMemo, useState } from "react";
import { api, type AssistProposal, type Json, type Schema, type State } from "./api";
import { MessageFields, type Ctx } from "./fields";
import { FactStrip } from "./FactStrip";
import { Icon } from "./icons";
import { APPEND, edit, get, label, Removal } from "./model";
import { LinesPanes } from "./Lines";
import { ChatPanes } from "./Chat";
import type { Chat } from "./chatmodel";
import { count, hintedBy, lines, questions, speakers, spans, type Question } from "./dialoguemodel";

const DIALOGUE = "bellweather.world.v2.Dialogue";
const QUESTION = "bellweather.world.v2.Question";
const SETTINGS = `${DIALOGUE}#settings`;
const CLARIFY = `${DIALOGUE}#clarifications`;

/** What the right-hand form edits: the file's own lines and settings, its
 * clarifications, or one question by index. */
type Pick = "settings" | "clarifications" | number;

/** A schema with two pseudo messages that split Dialogue into the settings
 * form and the clarifications form; questions get their own. */
function withParts(schema: Schema): Schema {
  const fields = schema.messages[DIALOGUE]?.fields ?? [];
  return {
    ...schema,
    messages: {
      ...schema.messages,
      [SETTINGS]: { fields: fields.filter((f) => f.name !== "questions" && f.name !== "clarifications") },
      [CLARIFY]: { fields: fields.filter((f) => f.name === "clarifications") },
    },
  };
}

const base = (file: string) => file.split("/").pop() ?? file;

export function DialogueView({ state, schema, file, onFile, onNew, onChange, onAccept, onShow, onFact }: {
  state: State;
  schema: Schema;
  file: string;
  onFile: (file: string) => void;
  /** Makes a dialogue file and, if given, has a character speak it. */
  onNew: (file: string, speaker: string) => void;
  onChange: (file: string, mutate: (d: Json) => Json) => void;
  /** Accepts an AI proposal for a file, as one undoable step. */
  onAccept: (file: string, p: AssistProposal, revision: number) => void;
  /** Shows an entity in the Data workspace. */
  onShow: (id: string) => void;
  /** Shows a story fact in the Story workspace. */
  onFact: (id: string) => void;
}) {
  const [doc, setDoc] = useState<{ file: string; dialogue: Json } | { file: string; error: string }>();
  const [pick, setPick] = useState<Pick>("settings");
  const [view, setView] = useState<"questions" | "chat" | "text">("questions");
  // Each file's chat, kept while the workspace is open.
  const [chats, setChats] = useState<Record<string, Chat>>({});
  // A line to show in the Lines view, picked from the chat.
  const [focus, setFocus] = useState<{ file: string; line: number }>();
  const [text, setText] = useState("");
  const [making, setMaking] = useState(false);

  // Read the file again after every change: an edit, an undo or a revert.
  useEffect(() => {
    if (!file) return;
    let live = true;
    api.dialogue(file).then(
      (r) => live && setDoc({ file, dialogue: r.dialogue }),
      (e: Error) => live && setDoc({ file, error: e.message }),
    );
    if (view === "text") api.dialogueText(file).then((t) => live && setText(t), () => live && setText(""));
    return () => {
      live = false;
    };
  }, [file, state.revision, view]);
  useEffect(() => setPick("settings"), [file]);

  const d = doc && doc.file === file && "dialogue" in doc ? doc.dialogue : undefined;
  const qs = useMemo(() => (d ? questions(d) : []), [d]);
  const hinted = useMemo(() => (d ? hintedBy(d) : new Map<string, string[]>()), [d]);
  const parts = useMemo(() => withParts(schema), [schema]);
  const rows = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state]);

  // Edits address paths in the file; the shared edit() follows list entries
  // past removals still queued, keyed by this file.
  const key = `dialogue:${file}`;
  const ctx: Ctx = {
    schema: parts,
    state,
    set: (path, value) => {
      const m = edit(path, value);
      onChange(file, (x) => {
        const { id: _, ...out } = m({ ...x, id: key }) as Json;
        return out;
      });
    },
  };
  const qlist = (d?.questions as Json[] | undefined) ?? [];
  const chosen = typeof pick === "number" ? qlist[pick] : undefined;

  const addQuestion = () => {
    const ids = new Set(qs.map((q) => q.id));
    let n = qs.length + 1;
    while (ids.has(`question-${n}`)) n++;
    ctx.set(["questions", APPEND], { id: `question-${n}`, phrasings: [], reply: { value: "" } });
    setPick(qlist.length);
  };

  const head = (
        <div className="ahead">
          <span className="t mono">{file}</span>
          <div className="tabs" role="tablist" style={{ marginLeft: 12 }}>
            <button role="tab" aria-selected={view === "questions"} className={view === "questions" ? "on" : ""} onClick={() => setView("questions")}><Icon name="speech" />{(d?.lines as unknown[] | undefined)?.length ? "Lines" : "Questions"}</button>
            <button role="tab" aria-selected={view === "chat"} className={view === "chat" ? "on" : ""} onClick={() => setView("chat")}><Icon name="play" />Chat</button>
            <button role="tab" aria-selected={view === "text"} className={view === "text" ? "on" : ""} onClick={() => setView("text")}><Icon name="copy" />Textproto</button>
          </div>
          <span className="r">
            {speakers(state.entities, file).map((r) => (
              <button key={r.id} className="ref" onClick={() => onShow(r.id)} title="Show in Data"><Icon name="npc" />{label(r, rows)}</button>
            ))}
          </span>
        </div>
  );
  const textView = (
    <div style={{ padding: 12 }}>
      <div className="muted" style={{ marginBottom: 8 }}>How Save will write {base(file)}, unsaved edits included. Read-only.</div>
      <pre className="text">{text}</pre>
    </div>
  );
  const files = (
      <div className="area">
        <div className="ahead">
          <span className="t">Dialogue files</span>
          <span className="r">
            <button className="btn sm" aria-expanded={making} onClick={() => setMaking((m) => !m)} title="Make a dialogue file for a character to speak"><Icon name="plus" />New</button>
          </span>
        </div>
        <div className="abody tree" style={{ overflow: "auto" }}>
          {making && (
            <NewDialogue
              state={state}
              onCancel={() => setMaking(false)}
              onMake={(f, who) => {
                setMaking(false);
                onNew(f, who);
              }}
            />
          )}
          {state.dialogues.length === 0 && <div className="empty">No dialogue files in this world.</div>}
          {state.dialogues.map((f) => {
            const who = speakers(state.entities, f);
            return (
              <button key={f} className={`row dfile ${f === file ? "sel" : ""}`} onClick={() => onFile(f)} title={f}>
                <Icon name="speech" />
                <span className="n">
                  {base(f)}
                  <span className="muted"> · {who.length ? who.map((r) => label(r, rows)).join(", ") : "no one speaks it"}</span>
                </span>
              </button>
            );
          })}
          {file && <FactStrip state={state} file={file} onFact={onFact} narrow />}
        </div>
      </div>
  );
  const who = speakers(state.entities, file).map((r) => r.id);
  if (d && view === "chat") {
    const chat = chats[file] ?? { setup: { npc: "", rapport: 0, flags: [], carrying: [], topics: [] }, typed: [] };
    return (
      <>
        {files}
        <ChatPanes
          d={d}
          state={state}
          speakers={who}
          chat={chat}
          onChat={(c) => setChats({ ...chats, [file]: c })}
          file={file}
          onAccept={(p, revision) => onAccept(file, p, revision)}
          head={head}
          onLine={(d.lines as unknown[] | undefined)?.length ? (line) => { setFocus({ file, line }); setView("questions"); } : undefined}
        />
      </>
    );
  }
  if (d && ((d.lines as unknown[] | undefined)?.length ?? 0) > 0) {
    return (
      <>
        {files}
        <LinesPanes file={file} d={d} state={state} ctx={ctx} onShow={onShow} selves={who} focus={focus?.file === file ? focus : undefined} head={head} text={view === "text" ? textView : undefined} />
      </>
    );
  }

  return (
    <>
      {files}
      <div className="area">
        {head}
        <div className="abody" style={{ overflow: "auto" }}>
          {!file ? (
            <div className="empty">Pick a dialogue file.</div>
          ) : doc && "error" in doc && doc.file === file ? (
            <div className="empty">Can't read {file}: {doc.error}</div>
          ) : !d ? (
            <div className="empty">Reading {file}…</div>
          ) : view === "text" ? (
            <div style={{ padding: 12 }}>
              <div className="muted" style={{ marginBottom: 8 }}>How Save will write {base(file)}, unsaved edits included. Read-only.</div>
              <pre className="text">{text}</pre>
            </div>
          ) : (
            <div className="talk">
              <button className={`lines ${pick === "settings" ? "sel" : ""}`} onClick={() => setPick("settings")}>
                <div className="lh">Greeting, fallback and matching</div>
                {lines(d).filter((l) => l.from === "greeting" || l.from === "fallback").map((l) => (
                  <div key={l.from} className="line"><span className="who">{l.from}</span><Said text={l.text} qs={qs} own={l.from} /></div>
                ))}
                {count(d, "off_topic") > 0 && <div className="muted">{count(d, "off_topic")} off-topic lines</div>}
              </button>
              <table className="sheet qs">
                <thead>
                  <tr><th>Question</th><th>Reply</th><th title="Patterns, then example sentences matched by meaning, then near misses">Phrasings · examples · near misses</th><th title="Lines whose words point players at this question">Hinted by</th></tr>
                </thead>
                <tbody>
                  {qs.map((q) => (
                    <QuestionRow key={q.index} q={q} raw={qlist[q.index]} qs={qs} hints={hinted.get(q.id) ?? []} sel={pick === q.index} onPick={() => setPick(q.index)} />
                  ))}
                </tbody>
              </table>
              <div className="qfoot">
                <button className="btn sm" onClick={addQuestion}><Icon name="plus" />Add question</button>
                <button className={`btn sm ${pick === "clarifications" ? "on" : ""}`} aria-pressed={pick === "clarifications"} onClick={() => setPick("clarifications")}>Clarifications · {count(d, "clarifications")}</button>
                <span className="muted">Highlighted words in a line hint at another question. Rapport isn't in the game yet, so there is nothing to set for it here.</span>
              </div>
            </div>
          )}
        </div>
      </div>

      <div className="area insp">
        <div className="ahead">
          <span className="t">{typeof pick === "number" ? (qs[pick]?.label ?? "Question") : pick === "clarifications" ? "Clarifications" : "Greeting and settings"}</span>
          {typeof pick === "number" && chosen && (
            <span className="r">
              <button className="iconbtn" title="Delete question" onClick={() => { ctx.set(["questions", pick], new Removal()); setPick("settings"); }}><Icon name="trash" /></button>
            </span>
          )}
        </div>
        <div className="abody">
          {!d ? null : typeof pick === "number" ? (
            chosen ? (
              <div className="comp" style={{ borderTop: 0 }}>
                <MessageFields message={QUESTION} value={chosen} path={["questions", pick]} ctx={ctx} />
              </div>
            ) : (
              <div className="empty">Pick a question.</div>
            )
          ) : (
            <div className="comp" style={{ borderTop: 0 }}>
              <MessageFields message={pick === "clarifications" ? CLARIFY : SETTINGS} value={d} path={[]} ctx={ctx} />
            </div>
          )}
        </div>
      </div>
    </>
  );
}

function QuestionRow({ q, raw, qs, hints, sel, onPick }: { q: Question; raw: Json; qs: Question[]; hints: string[]; sel: boolean; onPick: () => void }) {
  const variant = String((raw?.variant as Json | undefined)?.when_flag ?? "");
  return (
    <tr className={sel ? "sel" : ""} onClick={onPick} data-q={q.id}>
      <td>
        <b>{q.label}</b>
        {q.label !== q.id && <div className="muted mono">{q.id}</div>}
      </td>
      <td className="reply">
        <Said text={q.reply} qs={qs} own={q.id} />
        {variant && <div className="muted">and a variant once {variant} is set</div>}
      </td>
      <td className="mono">{count(raw, "phrasings")} · {count(raw, "examples")} · {count(raw, "near_misses")}</td>
      <td>
        {hints.length ? hints.map((h) => <span key={h} className="chip">{h}</span>) : <span className="chip warn" title="No greeting, fallback or reply uses this question's words, so players have to guess it">not hinted</span>}
      </td>
    </tr>
  );
}

/** A line with the words that hint at other questions highlighted. */
function Said({ text, qs, own }: { text: string; qs: Question[]; own: string }) {
  if (!text) return <span className="muted">no reply yet</span>;
  return (
    <span className="said">
      {spans(text, qs, own).map((s, i) => (s.hints ? <mark key={i} title={`Hints at ${s.hints.join(", ")}`}>{s.text}</mark> : <span key={i}>{s.text}</span>))}
    </span>
  );
}

/** The form for a new dialogue file: its name and who speaks it. */
function NewDialogue({ state, onMake, onCancel }: { state: State; onMake: (file: string, speaker: string) => void; onCancel: () => void }) {
  const [name, setName] = useState("");
  const people = state.entities.filter((r) => r.components.includes("speech"));
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  const [who, setWho] = useState(people.find((r) => !get(r.entity, "speech", "dialogue"))?.id ?? "");
  const base = name
    .toLowerCase()
    .normalize("NFKD")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  const file = base ? `dialogue/${base}.textproto` : "";
  const taken = !!file && state.dialogues.includes(file);
  const now = who ? (get(rows.get(who)?.entity, "speech", "dialogue") as string | undefined) : undefined;
  const ok = !!file && !taken;
  return (
    <form
      className="newdlg"
      onSubmit={(e) => {
        e.preventDefault();
        if (ok) onMake(file, who);
      }}
      onKeyDown={(e) => e.key === "Escape" && onCancel()}
    >
      <label>
        <span>Name</span>
        <input autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder="The porter" />
      </label>
      <label>
        <span>Spoken by</span>
        <select value={who} onChange={(e) => setWho(e.target.value)}>
          <option value="">No one yet</option>
          {people.map((r) => (
            <option key={r.id} value={r.id}>{label(r, rows)}</option>
          ))}
        </select>
      </label>
      <p className="muted">
        {taken ? `${file} already exists.` : file ? <>Makes <span className="mono">{file}</span> with a greeting and a fallback line. Save writes it.</> : "Name the file."}
        {now && now !== file && <> {label(rows.get(who), rows)} stops speaking {now.split("/").pop()}.</>}
      </p>
      <div className="row2">
        <button className="btn pri" type="submit" disabled={!ok}>Make it</button>
        <button className="btn" type="button" onClick={onCancel}>Cancel</button>
      </div>
    </form>
  );
}
