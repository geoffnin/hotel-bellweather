import { useState } from "react";
import type { Component, Json, Obj } from "./api";
import { Fields, type Ctx } from "./Fields";
import { colour, shortName, typeOf, valuesAt } from "./model";

// Card is one component on the selected entity: a header with its name,
// package and colour, and its fields below.
export function Card(props: { c: Component; ctx: Ctx; problems: string[]; onChange: (v: Obj) => void; onRemove: () => void }) {
  const { c, ctx } = props;
  const t = typeOf(ctx.schema, c.type);
  const [folded, setFolded] = useState(false);
  const name = shortName(c.type);
  const empty = t !== undefined && t.fields.length === 0;
  return (
    <section className={"card" + (empty ? " mark" : "")} aria-label={name}>
      <header>
        <span className="dot" style={{ background: colour(c.type) }} />
        {empty ? (
          <b>{name}</b>
        ) : (
          <button className="title" aria-expanded={!folded} onClick={() => setFolded(!folded)}>
            <b>{name}</b>
          </button>
        )}
        <span className="pkg">{t?.package ?? "unknown package"}</span>
        <span className="grow" />
        <span className="note">{note(c, empty)}</span>
        <button className="x" aria-label={`Remove ${name}`} title={`Remove ${name}`} onClick={props.onRemove}>
          ×
        </button>
      </header>
      {props.problems.map((p) => (
        <div key={p} className="cproblem">
          {p}
        </div>
      ))}
      {t?.comment && !folded && !empty && <div className="hint chint">{t.comment}</div>}
      {!t && <div className="cproblem">No package defines {c.type}.</div>}
      {t && !folded && !empty && (
        <div className="cbody">
          {name === "StateMachine" && <States v={c.value} />}
          <Fields msg={t} value={c.value} ctx={{ ...ctx, root: c.value as Json }} onChange={props.onChange} />
        </div>
      )}
    </section>
  );
}

function note(c: Component, empty: boolean): string {
  if (empty) {
    return "a mark";
  }
  const v = c.value;
  switch (shortName(c.type)) {
    case "Speaker":
      return Array.isArray(v.lines) ? `${v.lines.length} lines` : "";
    case "StateMachine":
      return typeof v.current === "string" && v.current !== "" ? `now ${v.current}` : "";
  }
  return "";
}

// States draws a state machine's states and transitions above its fields.
function States(props: { v: Obj }) {
  const states = valuesAt(props.v, "states.name");
  const cur = typeof props.v.current === "string" && props.v.current !== "" ? props.v.current : states[0];
  const trans = Array.isArray(props.v.transitions) ? (props.v.transitions as Obj[]) : [];
  if (states.length === 0) {
    return null;
  }
  return (
    <div className="states" aria-label="States">
      <div className="srow">
        {states.map((s) => (
          <span key={s} className={"state" + (s === cur ? " cur" : "")}>
            {s}
            {s === cur && <small> · {props.v.current ? "now" : "start"}</small>}
          </span>
        ))}
      </div>
      {trans.length > 0 && (
        <div className="trans">
          {trans.map((t, i) => (
            <span key={i}>
              <b>{String(t.trigger ?? "")}</b>: {Array.isArray(t.from) && t.from.length > 0 ? t.from.join(", ") : "any"} → {String(t.to ?? "")}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
