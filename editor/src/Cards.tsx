import { Component as ReactComponent, useState, type ComponentType as RC, type ReactNode } from "react";
import type { Component, Json, Obj, Schema } from "./api";
import { Fields, RootContext, type CardProps } from "./kit";
import { colour, shortName, typeOf } from "./model";
import type { Loaded } from "./packages";

// Card is one component on the selected entity: a header with its name,
// package and colour, and its body below: the package's own card if its
// card.tsx draws one, otherwise the generic fields.
export function Card(props: {
  c: Component;
  schema: Schema;
  cards: Record<string, Loaded>;
  problems: string[];
  onChange: (v: Obj) => void;
  onRemove?: () => void;
  generic?: boolean;
}) {
  const { c } = props;
  const t = typeOf(props.schema, c.type);
  const [folded, setFolded] = useState(false);
  const name = shortName(c.type);
  const empty = t !== undefined && t.fields.length === 0;
  const loaded = t ? props.cards[t.package] : undefined;
  const own = t && !props.generic ? (loaded?.mod?.[t.name] as RC<CardProps> | undefined) : undefined;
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
        {typeof own === "function" && (
          <span className="tag" title={`Drawn by ${t?.package}/card.tsx`}>
            card.tsx
          </span>
        )}
        <span className="grow" />
        <span className="note">{note(c, empty)}</span>
        {props.onRemove && (
          <button className="x" aria-label={`Remove ${name}`} title={`Remove ${name}`} onClick={props.onRemove}>
            ×
          </button>
        )}
      </header>
      {props.problems.map((p) => (
        <div key={p} className="cproblem">
          {p}
        </div>
      ))}
      {loaded?.error && !props.generic && <div className="cproblem mono">{t?.package}/card.tsx: {loaded.error}</div>}
      {t?.comment && !folded && !empty && typeof own !== "function" && <div className="hint chint">{t.comment}</div>}
      {!t && <div className="cproblem">No package defines {c.type}.</div>}
      {t && !folded && !empty && (
        <div className="cbody">
          <RootContext.Provider value={c.value as Json}>
            {typeof own === "function" ? (
              <Guard key={t.package + (loaded?.mod ? "" : "-")} what={`${t.package}/card.tsx`} fallback={<Fields msg={t} value={c.value} onChange={props.onChange} />}>
                {(() => {
                  const Own = own;
                  return <Own value={c.value} onChange={props.onChange} type={t} />;
                })()}
              </Guard>
            ) : (
              <Fields msg={t} value={c.value} onChange={props.onChange} />
            )}
          </RootContext.Provider>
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
  }
  return "";
}

// Guard shows the generic fields, and the error, when a package's card
// fails while drawing.
class Guard extends ReactComponent<{ what: string; fallback: ReactNode; children: ReactNode }, { error?: string }> {
  state: { error?: string } = {};
  static getDerivedStateFromError(e: unknown) {
    return { error: String(e) };
  }
  render() {
    if (this.state.error) {
      return (
        <>
          <div className="cproblem mono">
            {this.props.what} failed: {this.state.error}
          </div>
          {this.props.fallback}
        </>
      );
    }
    return this.props.children;
  }
}
