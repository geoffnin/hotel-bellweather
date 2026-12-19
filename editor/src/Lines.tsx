// Topic dialogue in the Dialogue workspace: the NPC's lines as a grid of
// topics by rapport band, how players come to know each topic, a tester
// that says which line wins in a situation, and the selected line's form
// with the lines it competes with.
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { api, type Hearing, type Json, type State } from "./api";
import { MessageFields, type Ctx } from "./fields";
import { Icon } from "./icons";
import { APPEND, label, Removal } from "./model";
import { beatOfFact, flagWhen, readBeats } from "./beatsmodel";
import { ANYTHING, BANDS, bandLabel, cell, type Cell, conditions, flagsUsed, GREETING, lines, pick, reach, rows as gridRows, sayWords, TONES, type Band, type Row } from "./linesmodel";

const LINE = "bellweather.world.v2.Line";

/** The middle and right panes. head is the middle pane's header; text,
 * when set, replaces the grid (the Textproto tab). */
export function LinesPanes({ file, d, state, ctx, onShow, head, text, selves, focus }: { file: string; d: Json; state: State; ctx: Ctx; onShow: (id: string) => void; head: ReactNode; text?: ReactNode; selves: string[]; focus?: { line: number } }) {
  const ls = useMemo(() => lines(d), [d]);
  const grid = useMemo(() => gridRows(ls), [ls]);
  const heard = useMemo(() => reach(ls), [ls]);
  const byId = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state]);
  const beats = useMemo(() => readBeats(state.entities).all, [state.entities]);
  // A line's tests, flags said in story time ("after beat 2") where a beat
  // is reached by them.
  const tags = (l: (typeof ls)[number]) => [
    ...l.flags.map((f) => ({ text: flagWhen(f, false, beats), beat: !!beatOfFact("flag:" + f, beats), title: f })),
    ...l.notFlags.map((f) => ({ text: flagWhen(f, true, beats), beat: !!beatOfFact("flag:" + f, beats), title: "not " + f })),
    ...conditions(l).filter((x) => !x.startsWith("rapport") && !l.flags.includes(x) && !l.notFlags.some((f) => x === "not " + f)).map((x) => ({ text: x, beat: false, title: x })),
  ];
  // Names as the game shows them mid-sentence: a place titled "Lounge"
  // reads "lounge".
  const name = (id: string) => {
    const r = byId.get(id);
    if (!r) return id;
    const n = label(r, byId);
    const place = r.components.includes("room") || r.components.includes("zone");
    return place && n.split(/\s+/).slice(1).every((w) => w === w.toLowerCase()) ? n.charAt(0).toLowerCase() + n.slice(1) : n;
  };
  const [sel, setSel] = useState(focus?.line ?? -1);
  useEffect(() => {
    if (focus) setSel(focus.line);
  }, [focus]);
  const [adding, setAdding] = useState("");
  // The tester's situation.
  const [tone, setTone] = useState("TONE_ASK");
  const [rapport, setRapport] = useState(0);
  const [flags, setFlags] = useState<Set<string>>(new Set());
  const [topic, setTopic] = useState("");
  // What a player types, heard by the game's own matching.
  const [phrase, setPhrase] = useState("");
  const [knowsAll, setKnowsAll] = useState(false);
  const [hearing, setHearing] = useState<Hearing | { error: string }>();
  // The party can always bring up this NPC's own topics and whatever its
  // lines mention; the rest it has to learn elsewhere.
  const known = useMemo(() => [...new Set([...grid.map((r) => r.topic).filter(Boolean), ...[...heard.entries()].filter(([, from]) => from !== "").map(([id]) => id)])], [grid, heard]);
  useEffect(() => {
    if (!phrase.trim()) {
      setHearing(undefined);
      return;
    }
    let live = true;
    const t = setTimeout(() => {
      api.hear(file, phrase, known, knowsAll).then(
        (h) => {
          if (!live) return;
          setHearing(h);
          setTopic(!h.rule ? "?" : grid.some((r) => r.topic === h.topic) ? h.topic : "?");
        },
        (e: Error) => live && setHearing({ error: e.message }),
      );
    }, 200);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [file, phrase, known, knowsAll, grid, state.revision]);
  const said = pick(ls, topic, tone, rapport, flags);
  const line = ls[sel];

  const add = (row: Row, band: Band) => {
    const when = band.name === "Cold" ? { rapport_at_most: band.max } : band.name === "Neutral" ? undefined : { rapport_at_least: band.min };
    const l: Json = { text: { value: "" } };
    if (row.on) l.on = row.on;
    if (row.topic) l.topic = row.topic;
    if (when) l.when = when;
    ctx.set(["lines", APPEND], l);
    setSel(ls.length);
  };
  const addTopic = (id: string) => {
    if (!id) return;
    ctx.set(["lines", APPEND], { topic: id, text: { value: "" } });
    setSel(ls.length);
    setAdding("");
  };
  const rowName = (r: Row) => (r.on === GREETING ? "greeting" : r.on === ANYTHING ? "anything else" : name(r.topic));
  const rowNote = (r: Row) => {
    if (r.on === GREETING) return "talk, or no topic";
    if (r.on === ANYTHING) return "unknown topics";
    const from = heard.get(r.topic);
    if (selves.includes(r.topic)) return from ? `"who are you", or heard about ${from === "greeting" || from === "anything" ? `in the ${from}` : name(from)}` : `"who are you"`;
    return from === "" ? "nothing mentions it" : from === "greeting" || from === "anything" ? `heard in the ${from}` : `heard about ${name(from!)}`;
  };

  return (
    <>
      <div className="area">
        {head}
        <div className="abody" style={{ overflow: "auto" }}>
          {text ?? <div className="talk">
            <div className="lh" style={{ marginBottom: -4 }}>Topics down, rapport across · the most specific line that holds is said</div>
            <table className="grid">
              <thead>
                <tr>
                  <th><span className="sr">Topic</span></th>
                  {BANDS.map((b) => (
                    <th key={b.name}>{b.name}<small>{bandLabel(b)}</small></th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {grid.map((r) => (
                  <tr key={r.key}>
                    <td className="t">
                      {r.topic ? <button className="ref" onClick={() => onShow(r.topic)} title="Show in Data">{rowName(r)}</button> : <b>{rowName(r)}</b>}
                      <small className={heard.get(r.topic) === "" && !selves.includes(r.topic) ? "warn" : ""}>{rowNote(r)}</small>
                      {r.topic && <small className="says" title="What players can type to bring it up">say {sayWords(r.topic, byId.get(r.topic)?.entity).map((w, i) => <span key={w}>{i > 0 && " · "}<q>{w}</q></span>)}</small>}
                    </td>
                    {(() => {
                      // One set of lines at every rapport: a single wide
                      // cell, not the same lines four times over.
                      const neutral = BANDS.find((b) => b.name === "Neutral")!;
                      const cells = BANDS.map((b) => cell(ls, r, b));
                      if (!cells.every((c, i) => (BANDS[i] === neutral ? c.kind === "own" : c.kind === "shared"))) return null;
                      // Only when Neutral's lines are the unbounded ones the
                      // other bands share, not lines aimed at Neutral alone.
                      if ((cells[BANDS.indexOf(neutral)] as Extract<Cell, { kind: "own" }>).lines.some((l) => l.atLeast !== undefined || l.atMost !== undefined)) return null;
                      const c = cells[BANDS.indexOf(neutral)] as Extract<Cell, { kind: "own" }>;
                      return (
                        <td colSpan={BANDS.length}>
                          <div className="gcell own wide">
                            <span className="anyr">at any rapport</span>
                            {c.lines.map((l) => (
                              <button key={l.index} className={`gline ${l.index === sel ? "sel" : ""}`} onClick={() => setSel(l.index)}>
                                {tags(l).map((x) => <span key={x.title} className={`cond ${x.beat ? "when" : ""}`} title={x.beat ? `Flag ${x.title}` : undefined}>{x.text}</span>)}
                                <Said text={l.text} name={name} empty="no text yet" />
                              </button>
                            ))}
                            <span className="gadds">
                              {BANDS.map((b) => (
                                <button key={b.name} className="gadd" title={`Add a ${b.name.toLowerCase()} line`} onClick={() => add(r, b)}><Icon name="plus" />{b.name}</button>
                              ))}
                            </span>
                          </div>
                        </td>
                      );
                    })() ?? BANDS.map((b, _i, all) => {
                      const c = cell(ls, r, b);
                      // "uses Neutral" only when Neutral shows these very
                      // lines; when Neutral has lines of its own, the
                      // unbounded ones are listed here instead.
                      const nc = cell(ls, r, all.find((x) => x.name === "Neutral")!);
                      const sameAsNeutral = c.kind === "shared" && nc.kind === "own" && nc.lines.length === c.lines.length && nc.lines.every((l, i) => l.index === c.lines[i].index);
                      return (
                        <td key={b.name}>
                          <div className={`gcell ${c.kind}`}>
                            {c.kind === "gap" ? (
                              <span>{r.on === GREETING ? "no greeting" : "falls back to anything"}</span>
                            ) : sameAsNeutral ? (
                              <span>uses Neutral</span>
                            ) : (
                              c.lines.map((l) => (
                                <button key={l.index} className={`gline ${l.index === sel ? "sel" : ""}`} onClick={() => setSel(l.index)}>
                                  {tags(l).map((x) => <span key={x.title} className={`cond ${x.beat ? "when" : ""}`} title={x.beat ? `Flag ${x.title}` : undefined}>{x.text}</span>)}
                                  <Said text={l.text} name={name} empty="no text yet" />
                                </button>
                              ))
                            )}
                            <button className="gadd" title={`Add a ${b.name.toLowerCase()} line`} onClick={() => add(r, b)}><Icon name="plus" /></button>
                          </div>
                        </td>
                      );
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
            <div className="qfoot">
              <select value={adding} onChange={(e) => addTopic(e.target.value)} aria-label="Add a topic">
                <option value="">Add a topic…</option>
                {state.entities.filter((r) => !grid.some((g) => g.topic === r.id)).map((r) => (
                  <option key={r.id} value={r.id}>{label(r, byId)} ({r.id})</option>
                ))}
              </select>
              <span className="muted">A topic is any entity. Make one with only a name for a rumour or idea.</span>
            </div>

            <div className="reach">
              <div className="lh">How a party learns each topic</div>
              <div className="flow">
                <span className="node start">talk</span>
                {[...heard.entries()].filter(([id, from]) => !(from === "" && selves.includes(id))).map(([id, from]) => (
                  <span key={id} className={`node ${from === "" ? "lock" : ""}`} title={from === "" ? "No line mentions it: players can only guess it" : `Mentioned in ${from === "greeting" || from === "anything" ? `the ${from}` : `a line about ${name(from)}`}`}>
                    {from && from !== "greeting" && from !== "anything" && <span className="muted">{name(from)} → </span>}
                    {name(id)}
                    {from === "" && " · no route"}
                  </span>
                ))}
              </div>
            </div>

            <div className="play">
              <div className="lh">Try it</div>
              <div className="tryrow">
                <input className="sayin" value={phrase} onChange={(e) => setPhrase(e.target.value)} placeholder="Type what a player says, e.g. where's the key?" aria-label="What a player says" />
                <label className="muted" title="Off: the party knows this NPC's topics and what its lines mention. On: every name in the world."><input type="checkbox" checked={knowsAll} onChange={(e) => setKnowsAll(e.target.checked)} /> party knows every name</label>
              </div>
              {hearing && <HeardAs h={hearing} name={name} />}
              <div className="tryrow">
                <select value={tone} onChange={(e) => setTone(e.target.value)} aria-label="Tone">
                  {TONES.map((x) => <option key={x} value={x}>{x.replace("TONE_", "").toLowerCase()}</option>)}
                </select>
                <select value={topic} onChange={(e) => { setTopic(e.target.value); setPhrase(""); }} aria-label="Topic">
                  <option value="">no topic (greeting)</option>
                  {grid.filter((r) => r.topic).map((r) => <option key={r.topic} value={r.topic}>about {name(r.topic)}</option>)}
                  <option value="?">about something else</option>
                </select>
                <label className="muted">rapport <input type="number" value={rapport} onChange={(e) => setRapport(Number(e.target.value))} style={{ width: 56 }} /></label>
                {flagsUsed(ls).map((f) => (
                  <label key={f} className="muted" title={`Flag ${f}`}><input type="checkbox" checked={flags.has(f)} onChange={(e) => { const n = new Set(flags); if (e.target.checked) n.add(f); else n.delete(f); setFlags(n); }} /> {flagWhen(f, false, beats)}</label>
                ))}
              </div>
              <div className="you">&gt; {tone.replace("TONE_", "").toLowerCase()} {phrase.trim() ? phrase.trim() : topic ? `about ${topic === "?" ? "something else" : name(topic)}` : ""}</div>
              {said ? (
                <button className="npcline" onClick={() => setSel(said.index)}>
                  <Said text={said.text} name={name} empty="(no text yet)" />
                  {(said.rapport !== 0 || said.sets) && <span className="sys"> · {said.rapport ? `rapport ${said.rapport > 0 ? "+" : ""}${said.rapport}` : ""}{said.sets ? ` sets ${said.sets}` : ""}</span>}
                </button>
              ) : (
                <div className="sys">Nothing holds: the NPC says nothing.</div>
              )}
              <div className="sys">Said the second time: {said?.again ? <Said text={said.again} name={name} empty="" /> : "the same line"}</div>
            </div>
          </div>}
        </div>
      </div>

      <div className="area insp">
        <div className="ahead">
          <span className="t">{line ? `Line ${line.index + 1} · ${line.on === GREETING ? "greeting" : line.on === ANYTHING ? "anything" : name(line.topic)}` : "Line"}</span>
          {line && (
            <span className="r">
              <button className="iconbtn" title="Delete line" onClick={() => { ctx.set(["lines", line.index], new Removal()); setSel(-1); }}><Icon name="trash" /></button>
            </span>
          )}
        </div>
        <div className="abody">
          {!line ? (
            <div className="empty">Pick a line in the grid.</div>
          ) : (
            <>
              <div className="comp" style={{ borderTop: 0 }}>
                <MessageFields message={LINE} value={(d.lines as Json[])[line.index]} path={["lines", line.index]} ctx={ctx} />
              </div>
              <div className="sec">Competing lines · most specific wins</div>
              <div className="compete">
                {ls
                  .filter((l) => l.on === line.on && l.topic === line.topic)
                  .sort((a, b) => b.score - a.score || a.index - b.index)
                  .map((l) => (
                    <button key={l.index} className={l.index === line.index ? "on" : ""} aria-pressed={l.index === line.index} onClick={() => setSel(l.index)}>
                      <span className="s">{l.score}</span>
                      <span>{conditions(l).join(", ") || "no conditions"}</span>
                      <span className="muted">line {l.index + 1}</span>
                    </button>
                  ))}
              </div>
            </>
          )}
        </div>
      </div>
    </>
  );
}

/** How the game took a phrase: which topic, by which rule, and the topic
 * the party would reach if it knew more names. */
function HeardAs({ h, name }: { h: Hearing | { error: string }; name: (id: string) => string }) {
  if ("error" in h) return <div className="heard sys">{h.error}</div>;
  const why = (x: Hearing["unknown"] & object) =>
    x.rule === "id" ? <>“{x.word}” is its id</>
    : x.rule === "name" ? <>“{x.word}” is one of its names</>
    : x.rule === "name end" ? <>“{x.phrase}” ends its name “{x.word}”</>
    : x.rule === "in phrase" ? <>the phrase has “{x.word}” in it</>
    : x.rule === "about you" ? <>the phrase asks about the NPC</>
    : null;
  return (
    <div className="heard">
      <span className="muted">heard</span> <q>{h.phrase}</q> <span className="muted">→</span>{" "}
      {h.rule ? <><b className="said"><mark>{name(h.topic)}</mark></b> <span className="muted">({h.topic}), because {why(h)}</span></> : <><b>no topic</b> <span className="muted">it names nothing the party knows, so an anything line answers</span></>}
      {h.unknown && (
        <div className="sys">
          If the party had heard of <span className="said"><mark>{name(h.unknown.topic)}</mark></span>, it would be about that, because {why(h.unknown)}. Players learn a name when an NPC mentions it, when it is in reach, or, for a room, once they have been there.
        </div>
      )}
    </div>
  );
}

/** Line text with each {id} shown as its entity's name, highlighted. */
function Said({ text, name, empty }: { text: string; name: (id: string) => string; empty: string }) {
  if (!text) return <span className="muted">{empty}</span>;
  const parts = text.split(/(\{[a-z][a-z0-9_-]*\})/g);
  return (
    <span className="said">
      {parts.map((p, i) => {
        const m = /^\{([a-z][a-z0-9_-]*)\}$/.exec(p);
        return m ? <mark key={i} title={m[1]}>{m[1] === "asker" ? "the asker" : name(m[1])}</mark> : <span key={i}>{p}</span>;
      })}
    </span>
  );
}
