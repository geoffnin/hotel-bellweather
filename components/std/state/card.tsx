// The editor's card for StateMachine: the states as a diagram with their
// transitions, and the selected state's data and ways out below it.
import { useState } from "react";
import "./card.css";
import { AnyEditor, anyType, List, Row, Select, Text, shortName, summary, useEnv, type CardProps, type Obj } from "bellweather/editor";

type State = { name?: string; data?: Obj[] };
type Transition = { trigger?: string; from?: string[]; to?: string };

export function StateMachine({ value, onChange }: CardProps) {
  const states = (value.states ?? []) as State[];
  const trans = (value.transitions ?? []) as Transition[];
  const names = states.map((s) => s.name ?? "");
  const current = typeof value.current === "string" ? value.current : "";
  const [sel, setSel] = useState<string>(names[0] ?? "");
  const selected = names.includes(sel) ? sel : (names[0] ?? "");

  const put = (patch: Obj) => onChange({ ...value, ...patch });
  const setStates = (s: State[]) => put({ states: s as Obj[] });
  const setTrans = (t: Transition[]) => put({ transitions: t as Obj[] });

  const rename = (from: string, to: string) => {
    onChange({
      ...value,
      states: states.map((s) => (s.name === from ? { ...s, name: to } : s)) as Obj[],
      transitions: trans.map((t) => ({
        ...t,
        from: (t.from ?? []).map((f) => (f === from ? to : f)),
        to: t.to === from ? to : t.to,
      })) as Obj[],
      ...(current === from ? { current: to } : {}),
    });
    setSel(to);
  };
  const addState = () => {
    let n = "new";
    for (let i = 2; names.includes(n); i++) {
      n = `new ${i}`;
    }
    setStates([...states, { name: n }]);
    setSel(n);
  };
  const removeState = (name: string) => {
    onChange({
      ...value,
      states: states.filter((s) => s.name !== name) as Obj[],
      transitions: trans
        .filter((t) => t.to !== name)
        .map((t) => ({ ...t, from: (t.from ?? []).filter((f) => f !== name) }))
        .filter((t, i) => (trans[i].from ?? []).length === 0 || (t.from ?? []).length > 0) as Obj[],
      ...(current === name ? { current: "" } : {}),
    });
    setSel(names.find((n) => n !== name) ?? "");
  };
  const makeStart = (name: string) => {
    const s = states.find((x) => x.name === name);
    if (s) {
      setStates([s, ...states.filter((x) => x !== s)]);
    }
  };

  const state = states.find((s) => s.name === selected);
  const outs = trans.map((t, i) => ({ t, i })).filter(({ t }) => (t.from ?? []).length === 0 || (t.from ?? []).includes(selected));
  const ins = trans.filter((t) => t.to === selected);

  return (
    <div className="sm">
      <div className="smtop">
        <Row label="Machine" hint="Which of the entity's machines this is, as a Transition names it. One machine can go unnamed.">
          <Text value={String(value.name ?? "")} placeholder="(unnamed)" onChange={(v) => put({ name: v })} />
        </Row>
        <Row label="Starts in" hint="Left empty, the first state. While the game runs, only transitions change it.">
          <Select value={current} options={names} empty={names[0] ? `(first: ${names[0]})` : "(first state)"} onChange={(v) => put({ current: v })} />
        </Row>
      </div>

      <Diagram names={names} trans={trans} current={current || names[0] || ""} selected={selected} onSelect={setSel} />

      <div className="smstates" role="tablist" aria-label="States">
        {names.map((n) => (
          <button key={n} role="tab" aria-selected={n === selected} className={"smstate" + (n === selected ? " on" : "")} onClick={() => setSel(n)}>
            {n || <i>unnamed</i>}
            {n === names[0] && <small> start</small>}
          </button>
        ))}
        <button className="add" onClick={addState}>
          + State
        </button>
      </div>

      {state && (
        <div className="smpanel">
          <div className="smrow">
            <Row label="State">
              <Text value={selected} onChange={(v) => rename(selected, v)} />
            </Row>
            <div className="smacts">
              {selected !== names[0] && (
                <button className="btn" onClick={() => makeStart(selected)}>
                  Make it the start
                </button>
              )}
              <button className="btn" onClick={() => removeState(selected)}>
                Remove state
              </button>
            </div>
          </div>

          <Row label="Ways out" hint="Raise Transition with a trigger to take it. A way out of any state leaves from every state.">
            <div className="smways">
              {outs.map(({ t, i }) => (
                <div key={i} className="smway">
                  <span className="dim">on</span>
                  <Text value={t.trigger ?? ""} placeholder="trigger" mono onChange={(v) => setTrans(trans.map((x, j) => (j === i ? { ...x, trigger: v } : x)))} />
                  <span className="dim">to</span>
                  <Select value={t.to ?? ""} options={names} empty="(choose)" onChange={(v) => setTrans(trans.map((x, j) => (j === i ? { ...x, to: v } : x)))} />
                  {(t.from ?? []).length === 0 ? (
                    <span className="tag" title="This way out leaves from every state">from any state</span>
                  ) : (t.from ?? []).length > 1 ? (
                    <span className="tag" title={`Also from ${(t.from ?? []).filter((f) => f !== selected).join(", ")}`}>
                      also from {(t.from ?? []).length - 1} more
                    </span>
                  ) : null}
                  <button
                    className="x"
                    aria-label={`Remove the way out on ${t.trigger}`}
                    onClick={() => {
                      const from = t.from ?? [];
                      if (from.length > 1) {
                        setTrans(trans.map((x, j) => (j === i ? { ...x, from: from.filter((f) => f !== selected) } : x)));
                      } else {
                        setTrans(trans.filter((_, j) => j !== i));
                      }
                    }}
                  >
                    ×
                  </button>
                </div>
              ))}
              <button className="add" onClick={() => setTrans([...trans, { trigger: "", from: [selected], to: "" }])}>
                + Way out
              </button>
            </div>
          </Row>

          {ins.length > 0 && (
            <div className="smins dim">
              In from:{" "}
              {ins.map((t, i) => (
                <span key={i}>
                  {i > 0 && ", "}
                  {(t.from ?? []).length === 0 ? "any state" : (t.from ?? []).join(" or ")} on <b>{t.trigger}</b>
                </span>
              ))}
            </div>
          )}

          <Row label="While in it" hint="Components that go with this state, such as the Description its entity reads. They are data: a system reads them.">
            <List
              items={state.data ?? []}
              noun="component"
              make={() => ({})}
              summary={(d) => (
                <>
                  <b>{shortName(anyType(d)) || "choose a component"}</b> {summary({ ...d, "@type": "" })}
                </>
              )}
              onChange={(d) => setStates(states.map((s) => (s === state ? { ...s, data: d } : s)))}
              render={(d, set) => <AnyEditor value={d} onChange={set} />}
            />
          </Row>
        </div>
      )}
    </div>
  );
}

// Diagram draws the states in a row, the start first, with each
// transition an arc: forward ones above, backward ones below. A way out
// of any state comes down into its state from a mark above.
function Diagram(props: { names: string[]; trans: Transition[]; current: string; selected: string; onSelect: (n: string) => void }) {
  const env = useEnv();
  const { names, trans } = props;
  if (names.length === 0) {
    return <div className="hint">No states yet.</div>;
  }
  const W = 128;
  const GAP = 56;
  const H = 34;
  const at = (n: string) => names.indexOf(n);
  const x = (i: number) => 24 + i * (W + GAP) + W / 2;
  const pairs = new Map<string, number>();
  type Arc = { a: number; b: number; label: string; k: number; any: boolean };
  const arcs: Arc[] = [];
  for (const t of trans) {
    const b = at(t.to ?? "");
    if (b < 0) {
      continue;
    }
    const froms = (t.from ?? []).length === 0 ? [-1] : (t.from ?? []).map(at).filter((i) => i >= 0);
    for (const a of froms) {
      const key = `${a}>${b}`;
      const k = pairs.get(key) ?? 0;
      pairs.set(key, k + 1);
      arcs.push({ a, b, label: t.trigger || "?", k, any: a < 0 });
    }
  }
  const lift = (r: Arc) => (r.a === r.b ? 26 : 22 + 16 * Math.abs(r.b - r.a) + 28 * r.k);
  const up = arcs.filter((r) => r.any || r.a <= r.b);
  const down = arcs.filter((r) => !r.any && r.a > r.b);
  const top = 22 + Math.max(36, ...up.map((r) => (r.any ? 40 + 16 * r.k : lift(r))));
  const bottom = Math.max(14, ...down.map(lift)) + 22;
  // Room on the right for the label of a way in from any state.
  const width = 48 + names.length * W + (names.length - 1) * GAP + (arcs.some((r) => r.any) ? 110 : 0);
  const height = top + H + bottom;
  const y0 = top;
  const y1 = top + H;
  return (
    <svg className="smdiagram" viewBox={`0 0 ${width} ${height}`} width={width} height={height} role="img" aria-label={`States: ${names.join(", ")}`}>
      <defs>
        <marker id="sm-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
          <path d="M0 0 L10 5 L0 10 z" fill="currentColor" />
        </marker>
      </defs>
      {arcs.map((r, i) => {
        if (r.any) {
          const bx = x(r.b) + (r.k - 0.5) * 14;
          const ty = y0 - 40 - 16 * r.k;
          return (
            <g key={i} className="smarc any">
              <path d={`M${bx} ${ty + 10} L${bx} ${y0 - 2}`} markerEnd="url(#sm-arrow)" />
              <text x={bx + 6} y={ty + 6}>
                {r.label} <tspan className="smany">from any</tspan>
              </text>
            </g>
          );
        }
        const ax = x(r.a);
        const bx = x(r.b);
        if (r.a === r.b) {
          return (
            <g key={i} className="smarc">
              <path d={`M${ax - 18} ${y0} C ${ax - 30} ${y0 - 34}, ${ax + 30} ${y0 - 34}, ${ax + 18} ${y0}`} markerEnd="url(#sm-arrow)" />
              <text x={ax} y={y0 - 30} textAnchor="middle">
                {r.label}
              </text>
            </g>
          );
        }
        const fwd = r.b > r.a;
        const h = lift(r);
        const sy = fwd ? y0 : y1;
        const cy = fwd ? sy - h * 1.3 : sy + h * 1.3;
        // Arcs between the same states fan out at their ends.
        const sx = ax + (fwd ? 14 : -14) - (fwd ? 1 : -1) * 12 * r.k;
        const ex = bx + (fwd ? -14 : 14) + (fwd ? 1 : -1) * 12 * r.k;
        const mid = (sx + ex) / 2;
        return (
          <g key={i} className="smarc">
            <path d={`M${sx} ${sy} Q ${mid} ${cy}, ${ex} ${sy}`} markerEnd="url(#sm-arrow)" />
            <text x={mid} y={fwd ? sy - h * 0.65 - 4 : sy + h * 0.65 + 12} textAnchor="middle">
              {r.label}
            </text>
          </g>
        );
      })}
      {names.map((n, i) => (
        <g
          key={n + i}
          className={"smnode" + (n === props.selected ? " sel" : "") + (n === props.current ? " cur" : "")}
          onClick={() => props.onSelect(n)}
          role="button"
          aria-label={`State ${n}`}
        >
          <rect x={x(i) - W / 2} y={y0} width={W} height={H} rx={8} />
          <text x={x(i)} y={y0 + H / 2 + 5} textAnchor="middle">
            {n || "unnamed"}
          </text>
          {i === 0 && (
            <path className="smstart" d={`M${x(i) - W / 2 - 20} ${y0 + H / 2} L${x(i) - W / 2 - 3} ${y0 + H / 2}`} markerEnd="url(#sm-arrow)" />
          )}
        </g>
      ))}
      <title>{env.entity.id} state machine</title>
    </svg>
  );
}
