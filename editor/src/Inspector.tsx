import { useEffect, useRef, useState } from "react";
import type { Entity, Problem, Schema } from "./api";
import { Card } from "./Cards";
import { EnvContext, type CardEnv } from "./kit";
import type { Loaded } from "./packages";
import { colour, label, newComponent, shortName } from "./model";

// Inspector shows the selected entity: its name and id, then one card per
// component, and a way to add more.
export function Inspector(props: {
  draft: Entity;
  dirty: boolean;
  saving: boolean;
  problems: Problem[];
  schema: Schema;
  entities: Entity[];
  cards: Record<string, Loaded>;
  open: (id: string) => void;
  onChange: (e: Entity) => void;
  onSave: () => void;
  onRevert: () => void;
  onDelete: () => void;
}) {
  const { draft, schema } = props;
  const env: CardEnv = { schema, entities: props.entities, entity: draft, open: props.open };
  const [sure, setSure] = useState(false);
  useEffect(() => setSure(false), [draft.id]);
  const mine = props.problems.filter((p) => p.entity === draft.id);
  const forCard = (type: string) => mine.filter((p) => p.text.includes(shortName(type))).map((p) => p.text);
  const loose = mine.filter((p) => !draft.components.some((c) => p.text.includes(shortName(c.type))));
  return (
    <EnvContext.Provider value={env}>
    <section className="inspector" aria-label={`Components of ${label(draft)}`}>
      <div className="ihead">
        <div className="grow">
          <div className="kicker">Entity</div>
          <h2>{label(draft)}</h2>
          <div className="mono dim">
            {draft.id} · {draft.components.length} component{draft.components.length === 1 ? "" : "s"}
          </div>
        </div>
        {props.dirty ? (
          <div className="savebar">
            <button className="btn" onClick={props.onRevert} disabled={props.saving}>
              Revert
            </button>
            <button className="btn pri" onClick={props.onSave} disabled={props.saving}>
              {props.saving ? "Saving…" : "Save"}
            </button>
          </div>
        ) : (
          <button className={"btn" + (sure ? " danger" : "")} onClick={() => (sure ? props.onDelete() : setSure(true))}>
            {sure ? "Delete it?" : "Delete"}
          </button>
        )}
      </div>
      {loose.map((p) => (
        <div key={p.text} className="cproblem">
          {p.text}
        </div>
      ))}
      {draft.components.map((c, i) => (
        <Card
          key={c.type + i}
          c={c}
          schema={schema}
          cards={props.cards}
          problems={forCard(c.type)}
          onChange={(v) => props.onChange({ ...draft, components: draft.components.map((x, j) => (j === i ? { ...x, value: v } : x)) })}
          onRemove={() => props.onChange({ ...draft, components: draft.components.filter((_, j) => j !== i) })}
        />
      ))}
      <AddComponent
        schema={schema}
        has={draft.components.map((c) => c.type)}
        onAdd={(t) => props.onChange({ ...draft, components: [...draft.components, newComponent(t)] })}
      />
    </section>
    </EnvContext.Provider>
  );
}

function AddComponent(props: { schema: Schema; has: string[]; onAdd: (t: Schema["components"][number]) => void }) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (open) {
      input.current?.focus();
    }
  }, [open]);
  if (!open) {
    return (
      <button className="addc" onClick={() => setOpen(true)}>
        + Add component <span className="dim">· from std and the world's packages</span>
      </button>
    );
  }
  const list = props.schema.components.filter(
    (c) => (c.many || !props.has.includes(c.full_name)) && (q === "" || (c.name + " " + c.package).toLowerCase().includes(q.toLowerCase())),
  );
  return (
    <div className="addpop">
      <input
        ref={input}
        aria-label="Find a component"
        placeholder="Find a component…"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            setOpen(false);
          }
          if (e.key === "Enter" && list.length > 0) {
            props.onAdd(list[0]);
            setOpen(false);
          }
        }}
      />
      <div className="alist">
        {list.map((c) => (
          <button
            key={c.full_name}
            onClick={() => {
              props.onAdd(c);
              setOpen(false);
            }}
          >
            <span className="dot" style={{ background: colour(c.full_name) }} />
            <b>{c.name}</b>
            <span className="pkg">{c.package}</span>
            <span className="adesc">{c.comment?.split("\n")[0] ?? ""}</span>
          </button>
        ))}
      </div>
    </div>
  );
}
