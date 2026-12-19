// The beat panel in the Story workspace: the beat itself, edited in place.
// Each part of the beat component gets a section in the author's terms
// (story, what reaches it, pressure, outcomes, what goes differently);
// sections with nothing in them fold to one line with an add button, and
// the raw fields stay under "Every field" for anything the sections miss.
import { useState, type ReactNode } from "react";
import type { Entity, Schema, State } from "./api";
import { Commit, MessageFields, type Ctx } from "./fields";
import { Icon } from "./icons";
import { APPEND, edit, label } from "./model";
import { isNext, pressured, steps, type Beat } from "./beatsmodel";
import { factName } from "./factsmodel";

type Path = (string | number)[];

const reachKinds = [
  { k: "lobby", text: "Lobby", hint: "Players are in the lobby, before the game starts" },
  { k: "start", text: "Start", hint: "The game starts" },
  { k: "flag", text: "Flag", hint: "A flag is set" },
  { k: "enters", text: "Room", hint: "Someone walks into a room" },
  { k: "conditions", text: "States", hint: "Every state listed holds" },
] as const;

export function BeatEditor({ beat: b, all, story, state, schema, onChange, onPick, onNewBeat, kicker, actions, workings, footer }: {
  beat: Beat;
  all: Map<string, Beat>;
  story: Beat[];
  state: State;
  schema: Schema;
  onChange: (id: string, mutate: (e: Entity) => Entity) => void;
  onPick: (id: string) => void;
  /** Makes a beat at an order, needing a beat, and returns its id. */
  onNewBeat: (order: number, needs: string, name: string) => string;
  kicker: string;
  actions: ReactNode;
  workings: ReactNode;
  footer: ReactNode;
}) {
  const row = state.entities.find((r) => r.id === b.id);
  const raw = (row?.entity.beat ?? {}) as Record<string, unknown>;
  const set = (path: Path, value: unknown) => onChange(b.id, edit(["beat", ...path], value));
  const setText = (path: Path, v: string) => set([...path, "value"], v);
  const onBeat = (f: (bt: Record<string, unknown>) => Record<string, unknown>) => onChange(b.id, (e) => ({ ...e, beat: f(((e.beat as Record<string, unknown>) ?? {})) }));
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  const title = (id: string) => all.get(id)?.title || id;
  const others = [...all.values()].filter((x) => x.id !== b.id);
  const beatName = (x: Beat) => (x.number ? `${x.number} · ${x.title}` : `◇ ${x.title}`);
  const rooms = state.entities.filter((r) => r.components.includes("room"));
  const stateFacts = state.facts.facts.filter((f) => f.kind === "state");
  const reachKind = b.reached.lobby ? "lobby" : b.reached.start ? "start" : b.reached.flag ? "flag" : b.reached.enters ? "enters" : b.reached.conditions.length ? "conditions" : "";
  const late = b.turns.map((t, i) => ({ t, i })).filter(({ t }) => t.kind === "late");
  const others2 = b.turns.map((t, i) => ({ t, i })).filter(({ t }) => t.kind !== "late");
  // The next step of the story: the variants an outcome can lead to. Any
  // other beat is a jump.
  const orders = steps(story).map((st) => st[0].order);
  const nextOrder = orders[orders.indexOf(b.order) + 1];
  const nextStep = story.filter((x) => x.order === nextOrder);
  const nextNumber = nextStep[0]?.number.replace(/[A-Z]$/, "") ?? "";
  const jumps = story.filter((x) => x.id !== b.id && x.order !== nextOrder);
  const variantsLed = new Set(b.outcomes.map((o) => all.get(o.next)).filter((x) => x && isNext(b, x, orders)).map((x) => x!.id));
  const [rawOpen, setRawOpen] = useState(false);
  // The thread just added, so its title takes the focus where it appears.
  const [fresh, setFresh] = useState("");

  const reachTo = (k: string) => {
    if (k === reachKind) return;
    if (k === "lobby") set(["reached"], { lobby: true });
    else if (k === "start") set(["reached"], { start: true });
    else if (k === "flag") set(["reached"], { flag: state.flags[0] ?? "" });
    else if (k === "enters") set(["reached"], { enters: rooms[0]?.id ?? "" });
    else if (k === "conditions") {
      const f = stateFacts[0];
      set(["reached"], f ? { conditions: [{ entity: f.entity, state: f.id.split(".").slice(1).join(".") }] } : {});
    }
  };
  const ctx: Ctx = { schema, state, set: (path, value) => onChange(b.id, edit(path, value)) };

  return (
    <div className="beated">
      <header className="behead">
        <span className="k">{kicker}</span>
        <div className="btitle">
          <Commit value={b.title} onCommit={(v) => onChange(b.id, edit(["name", "value"], v))} a={{ "aria-label": "Beat title", placeholder: "Name the beat" }} />
        </div>
        <div className="row2">
          {actions}
          {pressured(b) && <button className="btn" title={`Add another version of beat ${b.number.replace(/[A-Z]$/, "")}, for an outcome of the beat before to lead to`} onClick={() => onPick(onNewBeat(b.order, b.needs[0] ?? "", "New variant"))}><Icon name="plus" />Variant</button>}
        </div>
      </header>

      <Section icon="fact" title="Story">
        <div className="bprose">
          <Commit long grow value={b.story} onCommit={(v) => setText(["story"], v)} a={{ "aria-label": "Story", placeholder: "What happens, told as story." }} />
        </div>
        {b.strands.map((s, i) => (
          <div key={i} className="bstrand">
            <div className="bline">
              <Commit value={s.title} onCommit={(v) => setText(["strands", i, "title"], v)} a={{ "aria-label": `Strand ${i + 1} title`, placeholder: "Strand title", autoFocus: fresh === `${b.id}:${i}` }} />
              <Remove what="strand" onClick={() => set(["strands", i], undefined)} />
            </div>
            <div className="bprose small">
              <Commit long grow value={s.story} onCommit={(v) => setText(["strands", i, "story"], v)} a={{ "aria-label": `Strand ${i + 1} story`, placeholder: "How this thread goes." }} />
            </div>
          </div>
        ))}
        <Add
          onClick={() => {
            setFresh(`${b.id}:${b.strands.length}`);
            set(["strands", APPEND], { title: { value: `Thread ${b.strands.length + 1}` } });
          }}
        >
          {b.strands.length ? "Add another thread" : "Add a thread players can follow in any order"}
        </Add>
        {(b.strands.length > 0 || b.then) && (
          <label className="bfield">
            <span>Then</span>
            <div className="bprose small">
              <Commit long grow value={b.then} onCommit={(v) => setText(["then"], v)} a={{ placeholder: "What happens once the threads are done." }} />
            </div>
          </label>
        )}
      </Section>

      <Section icon="flag" title="Reached when">
        <div className="seg" role="group" aria-label="What reaches the beat">
          {reachKinds.map((r) => (
            <button key={r.k} className={reachKind === r.k ? "on" : ""} aria-pressed={reachKind === r.k} title={r.hint} onClick={() => reachTo(r.k)}>{r.text}</button>
          ))}
        </div>
        {reachKind === "lobby" && <p className="bnote">Players are in the lobby, waiting for the party. This beat opens the story as beat 0.</p>}
        {reachKind === "start" && <p className="bnote">Reached when the host starts the game.</p>}
        {reachKind === "flag" && (
          <label className="bfield">
            <span>Flag</span>
            <select value={b.reached.flag} onChange={(e) => set(["reached", "flag"], e.target.value)}>
              {!state.flags.includes(b.reached.flag) && <option value={b.reached.flag}>{b.reached.flag || "Choose a flag"}</option>}
              {state.flags.map((f) => <option key={f} value={f}>{f.replaceAll("-", " ")}</option>)}
            </select>
          </label>
        )}
        {reachKind === "enters" && (
          <label className="bfield">
            <span>Room</span>
            <select value={b.reached.enters} onChange={(e) => set(["reached", "enters"], e.target.value)}>
              {rooms.map((r) => <option key={r.id} value={r.id}>{label(r)}</option>)}
            </select>
          </label>
        )}
        {reachKind === "conditions" && (
          <div className="bconds">
            {b.reached.conditions.map((c, i) => (
              <div key={i} className="bline">
                {c.in ? (
                  <span className="bfixed">{label(rows.get(c.entity)) || c.entity} {c.unset ? "not " : ""}in {label(rows.get(c.in)) || c.in}</span>
                ) : (
                  <>
                    <select aria-label="State" value={`state:${c.entity}.${c.state}`} onChange={(e) => {
                      const id = e.target.value.slice(6);
                      const dot = id.indexOf(".");
                      set(["reached", "conditions", i], { entity: id.slice(0, dot), state: id.slice(dot + 1), ...(c.unset ? { unset: true } : {}) });
                    }}>
                      {!stateFacts.some((f) => f.id === `state:${c.entity}.${c.state}`) && <option value={`state:${c.entity}.${c.state}`}>{c.entity}.{c.state}</option>}
                      {stateFacts.map((f) => <option key={f.id} value={f.id}>{factName(f, rows)}</option>)}
                    </select>
                    <button className={`tog ${c.unset ? "on" : ""}`} aria-pressed={c.unset} title="Needs it unset instead" onClick={() => set(["reached", "conditions", i, "unset"], c.unset ? undefined : true)}>not</button>
                  </>
                )}
                <Remove what="condition" onClick={() => set(["reached", "conditions", i], undefined)} />
              </div>
            ))}
            {stateFacts.length > 0 && (
              <Add onClick={() => {
                const f = stateFacts[0];
                set(["reached", "conditions", APPEND], { entity: f.entity, state: f.id.split(".").slice(1).join(".") });
              }}>Add a state</Add>
            )}
          </div>
        )}
        {!reachKind && <p className="bnote muted">Nothing reaches it yet: choose what does.</p>}
        {!b.reached.lobby && (
          <div className="bfield">
            <span>After</span>
            <div className="chips">
              {b.needs.map((n, i) => (
                <span key={n} className="chip storybeat">
                  <button className="lnk" onClick={() => onPick(n)}>{all.get(n) ? beatName(all.get(n)!) : n}</button>
                  <button className="x" aria-label={`Doesn't need ${title(n)}`} onClick={() => set(["needs", i], undefined)}><Icon name="x" /></button>
                </span>
              ))}
              <select className="addsel" aria-label="Add a beat it needs first" value="" onChange={(e) => e.target.value && set(["needs", APPEND], e.target.value)}>
                <option value="">{b.needs.length ? "+ another" : "+ a beat it needs first"}</option>
                {others.filter((x) => !b.needs.includes(x.id)).map((x) => <option key={x.id} value={x.id}>{beatName(x)}</option>)}
              </select>
            </div>
          </div>
        )}
      </Section>

      {b.reached.lobby ? (
        <div className="bcalm"><Icon name="clock" />No pressure here. Players wait until the party is ready; nothing they do matters yet.</div>
      ) : (
        pressured(b) && (
          <Section icon="gauge" title="Pressure">
            <div className="btimes">
              <label>Aim to reach it by <Commit type="number" value={b.target ? String(b.target) : ""} onCommit={(v) => set(["target_minutes"], Number(v) > 0 ? Math.round(Number(v)) : undefined)} a={{ "aria-label": "Target minutes", placeholder: "–" }} /> min</label>
              <label>late after <Commit type="number" value={b.late ? String(b.late) : ""} onCommit={(v) => set(["late_minutes"], Number(v) > 0 ? Math.round(Number(v)) : undefined)} a={{ "aria-label": "Late minutes", placeholder: "–" }} /> min</label>
            </div>
            <label className="bfield">
              <span>What pushes them on</span>
              <div className="bprose small">
                <Commit long grow value={b.pressure} onCommit={(v) => setText(["pressure"], v)} a={{ placeholder: "The clock, a rival, a storm coming in…" }} />
              </div>
            </label>
            {late.map(({ t, i }) => (
              <div key={i} className="bturn late">
                <div className="bline">
                  <Commit value={t.when} onCommit={(v) => setText(["turns", i, "when"], v)} a={{ "aria-label": "If late, when", placeholder: "If nobody has… by 9:00" }} />
                  <Remove what="help for late players" onClick={() => set(["turns", i], undefined)} />
                </div>
                <Commit long grow value={t.then} onCommit={(v) => setText(["turns", i, "then"], v)} a={{ "aria-label": "If late, then", placeholder: "What nudges them." }} />
              </div>
            ))}
            <Add onClick={() => set(["turns", APPEND], { kind: "TURN_KIND_LATE", when: { value: b.late ? `If it isn’t done by ${b.late}:00` : "If they’re late" }, then: { value: "…" } })}>Add help for late players</Add>
          </Section>
        )
      )}

      {pressured(b) && (
        <Section icon="fork" title="Outcomes" meta={variantsLed.size > 1 ? <span className="forkchip">Picks between {variantsLed.size} variants of beat {nextNumber}</span> : undefined}>
          {b.outcomes.length === 0 && <p className="bnote muted">How can the beat turn out? Best first. Each outcome leads to a variant of the next beat, or jumps elsewhere in the story, such as an ending.</p>}
          {b.outcomes.map((o, i) => (
            <div key={i} className={`boutcome ${i === 0 ? "best" : ""}`}>
              <div className="bline">
                <span className="rank" title={i === 0 ? "The best outcome" : `Outcome ${i + 1}`}>{i + 1}</span>
                <Commit value={o.name} onCommit={(v) => setText(["outcomes", i, "name"], v)} a={{ "aria-label": `Outcome ${i + 1} name`, placeholder: i === 0 ? "Did well" : "Did poorly" }} />
                {i > 0 && <button className="iconbtn" title="Move up" aria-label="Move up" onClick={() => onBeat((bt) => {
                  // From the beat as it is when the move runs, after any
                  // edit queued before it.
                  const list = [...((bt.outcomes as unknown[]) ?? [])];
                  if (i >= list.length) return bt;
                  [list[i - 1], list[i]] = [list[i], list[i - 1]];
                  return { ...bt, outcomes: list };
                })}><Icon name="chev" className="up" /></button>}
                <Remove what="outcome" onClick={() => set(["outcomes", i], undefined)} />
              </div>
              <Commit value={o.when} onCommit={(v) => setText(["outcomes", i, "when"], v)} a={{ "aria-label": "When", placeholder: "If they…" }} />
              <Commit long grow value={o.then} onCommit={(v) => setText(["outcomes", i, "then"], v)} a={{ "aria-label": "Then", placeholder: "What it means next." }} />
              <label className="bleads">
                <span>Leads to</span>
                <select value={o.next} onChange={(e) => {
                  const v = e.target.value;
                  if (v === "+variant") set(["outcomes", i, "next"], onNewBeat(nextOrder ?? Math.max(0, ...orders) + 1, b.id, o.name || "New variant"));
                  else set(["outcomes", i, "next"], v || undefined);
                }}>
                  <option value="">nothing yet</option>
                  <optgroup label={nextStep.length ? `Beat ${nextNumber}, next` : "Next"}>
                    {nextStep.map((x) => <option key={x.id} value={x.id}>{x.variant ? `Variant ${x.variant} · ${x.title}` : beatName(x)}</option>)}
                    <option value="+variant">{nextStep.length ? `+ a new variant of beat ${nextNumber}` : "+ a new next beat"}</option>
                  </optgroup>
                  <optgroup label="Jump to">
                    {jumps.map((x) => <option key={x.id} value={x.id}>{beatName(x)}</option>)}
                  </optgroup>
                </select>
                {o.next && <button className="lnk" onClick={() => onPick(o.next)}>Open</button>}
              </label>
            </div>
          ))}
          <Add onClick={() => set(["outcomes", APPEND], { name: { value: b.outcomes.length ? "Did poorly" : "Did well" } })}>Add an outcome</Add>
        </Section>
      )}

      <Section icon="graph" title="Goes differently">
        {others2.length === 0 && <p className="bnote muted">Ifs told as story: what changes in this beat, or what a choice here changes later.</p>}
        {others2.map(({ t, i }) => (
          <div key={i} className={`bturn ${t.kind}`}>
            <div className="bline">
              <Commit value={t.when} onCommit={(v) => setText(["turns", i, "when"], v)} a={{ "aria-label": "If", placeholder: "If they…" }} />
              <Remove what="turn" onClick={() => set(["turns", i], undefined)} />
            </div>
            <Commit long grow value={t.then} onCommit={(v) => setText(["turns", i, "then"], v)} a={{ "aria-label": "Then", placeholder: "What happens." }} />
            <label className="bleads">
              <span>Shows</span>
              <select value={t.kind === "carry" ? t.to : ""} onChange={(e) => {
                const to = e.target.value;
                onBeat((bt) => {
                  const turns = [...((bt.turns as Record<string, unknown>[]) ?? [])];
                  if (i >= turns.length) return bt;
                  const t = { ...turns[i] };
                  if (to) Object.assign(t, { kind: "TURN_KIND_CARRY", to });
                  else {
                    delete t.kind;
                    delete t.to;
                  }
                  turns[i] = t;
                  return { ...bt, turns };
                });
              }}>
                <option value="">in this beat</option>
                {others.map((x) => <option key={x.id} value={x.id}>carried to {beatName(x)}</option>)}
              </select>
            </label>
          </div>
        ))}
        <Add onClick={() => set(["turns", APPEND], { when: { value: "If they…" }, then: { value: "…" } })}>Add an if</Add>
      </Section>

      {!b.reached.lobby && <label className="bending">
        <input type="checkbox" checked={b.ending} onChange={(e) => set(["ending"], e.target.checked || undefined)} />
        <span>A planned ending of the story</span>
      </label>}

      <details className="fold">
        <summary><span className="k">How the world does it</span></summary>
        {workings}
      </details>
      <details className="fold" open={rawOpen} onToggle={(e) => setRawOpen((e.target as HTMLDetailsElement).open)}>
        <summary><span className="k">Every field</span></summary>
        {rawOpen && (
          <div className="comp" style={{ borderTop: 0, padding: "8px 0 0" }}>
            <MessageFields message={schema.components.find((c) => c.name === "beat")!.message} value={raw} path={["beat"]} ctx={ctx} />
            <p className="muted">Order puts the beat in the story, from 1; 0 puts it on the side. Beats that share an order are variants of one beat.</p>
          </div>
        )}
      </details>
      {footer}
    </div>
  );
}

function Section({ icon, title, meta, children }: { icon: string; title: string; meta?: ReactNode; children: ReactNode }) {
  return (
    <section className="bsec">
      <h3><Icon name={icon} />{title}{meta}</h3>
      {children}
    </section>
  );
}

function Add({ onClick, children }: { onClick: () => void; children: ReactNode }) {
  return <button className="badd" onClick={onClick}><Icon name="plus" />{children}</button>;
}

function Remove({ what, onClick }: { what: string; onClick: () => void }) {
  return <button className="iconbtn brem" title={`Remove this ${what}`} aria-label={`Remove this ${what}`} onClick={onClick}><Icon name="x" /></button>;
}
