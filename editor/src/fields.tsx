// Forms built from the schema: every component and nested message is edited
// by the same few field editors, so a new schema field shows up without UI
// work. A Text field also shows who wrote it (provenance).
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { Field, Json, Schema, State } from "./api";
import { Icon } from "./icons";
import { APPEND, blank, Removal, get, label, refAccepts, refOptions, TEXT, title } from "./model";

export interface Ctx {
  schema: Schema;
  state: State;
  /** Replace the value at a path within the entity; undefined removes it. */
  set: (path: (string | number)[], value: unknown) => void;
}

export function MessageFields({ message, value, path, ctx }: { message: string; value: Json; path: (string | number)[]; ctx: Ctx }) {
  const shape = ctx.schema.messages[message];
  if (!shape || shape.fields.length === 0) return <div className="muted">No settings. Having this component is what counts.</div>;
  // Fields of a oneof share one row: a picker for which one is set, then
  // that field alone, so a behaviour step shows what it is, not every kind
  // it could be.
  const done = new Set<string>();
  return (
    <>
      {shape.fields.map((f) => {
        if (!f.oneof) return <FieldRow key={f.name} field={f} value={value?.[f.name]} path={[...path, f.name]} ctx={ctx} />;
        if (done.has(f.oneof)) return null;
        done.add(f.oneof);
        return <OneofRow key={f.oneof} fields={shape.fields.filter((g) => g.oneof === f.oneof)} value={value ?? {}} path={path} ctx={ctx} />;
      })}
    </>
  );
}

/** The value a oneof field starts with when picked: present, so a bool is
 * true and the choice sticks. */
function picked(f: Field, schema: Schema): unknown {
  if (f.type === "bool") return true;
  return blank(f, schema);
}

function OneofRow({ fields, value, path, ctx }: { fields: Field[]; value: Json; path: (string | number)[]; ctx: Ctx }) {
  const on = fields.find((f) => value[f.name] !== undefined);
  const id = `f-${[...path, fields[0].oneof!].join("-")}`;
  const choose = (name: string) => {
    const next: Json = { ...value };
    for (const f of fields) delete next[f.name];
    const f = fields.find((g) => g.name === name);
    if (f) next[f.name] = picked(f, ctx.schema);
    ctx.set(path, next);
  };
  return (
    <>
      <div className="f">
        <label htmlFor={id}>{title(fields[0].oneof!)}</label>
        <div className="v">
          <select id={id} value={on?.name ?? ""} onChange={(e) => choose(e.target.value)}>
            <option value="">— none —</option>
            {fields.map((f) => (
              <option key={f.name} value={f.name}>{title(f.name)}</option>
            ))}
          </select>
        </div>
      </div>
      {on && on.type === "message" && on.message !== TEXT && !on.repeated ? (
        <div className="sub">
          <div className="subh">{title(on.name)}</div>
          <MessageFields message={on.message!} value={value[on.name] as Json} path={[...path, on.name]} ctx={ctx} />
        </div>
      ) : on && on.type !== "bool" ? (
        <FieldRow field={on} value={value[on.name]} path={[...path, on.name]} ctx={ctx} />
      ) : null}
    </>
  );
}

function FieldRow({ field, value, path, ctx }: { field: Field; value: unknown; path: (string | number)[]; ctx: Ctx }) {
  const name = title(field.name);
  if (field.repeated) {
    const list = (value as unknown[]) ?? [];
    const one = field.name.endsWith("s") ? title(field.name.slice(0, -1)) : name;
    if (field.type === "message" && field.message !== TEXT) {
      return (
        <div className="sub">
          <div className="subh">{name}</div>
          {list.map((item, i) => (
            <div className="sub" key={i}>
              <div className="subh">
                {one} {i + 1}
                <button className="iconbtn r" title={`Remove ${one.toLowerCase()}`} onClick={() => ctx.set([...path, i], new Removal())}>
                  <Icon name="x" />
                </button>
              </div>
              <MessageFields message={field.message!} value={item as Json} path={[...path, i]} ctx={ctx} />
            </div>
          ))}
          <button className="add" onClick={() => ctx.set([...path, APPEND], blank({ ...field, repeated: false }, ctx.schema))}>
            <Icon name="plus" />
            Add {one.toLowerCase()}
          </button>
        </div>
      );
    }
    return (
      <div className="f">
        <label>{name}</label>
        <div style={{ display: "flex", flexDirection: "column", gap: 5 }}>
          {list.map((item, i) => (
            <div className="v" key={i}>
              <Scalar field={{ ...field, repeated: false }} value={item} path={[...path, i]} ctx={ctx} label={`${one} ${i + 1}`} />
              <button className="iconbtn" title="Remove" onClick={() => ctx.set([...path, i], new Removal())}>
                <Icon name="x" />
              </button>
            </div>
          ))}
          <button className="add" onClick={() => ctx.set([...path, APPEND], blank({ ...field, repeated: false }, ctx.schema))}>
            <Icon name="plus" />
            Add {one.toLowerCase()}
          </button>
        </div>
      </div>
    );
  }
  if (field.type === "message" && field.message !== TEXT) {
    if (value === undefined) {
      return (
        <div className="f">
          <label>{name}</label>
          <div>
            <button className="add" onClick={() => ctx.set(path, blank(field, ctx.schema))}>
              <Icon name="plus" />
              Add {field.name}
            </button>
          </div>
        </div>
      );
    }
    return (
      <div className="sub">
        <div className="subh">
          {name}
          <button className="iconbtn r" title={`Remove ${field.name}`} onClick={() => ctx.set(path, undefined)}>
            <Icon name="x" />
          </button>
        </div>
        <MessageFields message={field.message!} value={value as Json} path={path} ctx={ctx} />
      </div>
    );
  }
  const id = `f-${path.join("-")}`;
  return (
    <div className="f">
      <label htmlFor={id}>{name}</label>
      <div className="v">
        <Scalar field={field} value={value} path={path} ctx={ctx} id={id} />
      </div>
    </div>
  );
}

function Scalar({ field, value, path, ctx, id, label: aria }: { field: Field; value: unknown; path: (string | number)[]; ctx: Ctx; id?: string; label?: string }) {
  const { schema, state } = ctx;
  const a = { id, "aria-label": aria };
  if (field.type === "message") return <TextField value={value as Json} path={path} ctx={ctx} long={field.name !== "name"} a={a} />;
  if (field.type === "bool")
    return <input {...a} type="checkbox" checked={!!value} onChange={(e) => ctx.set(path, e.target.checked || undefined)} />;
  if (field.type === "enum") {
    const names = schema.enums[field.enum!] ?? [];
    return (
      <select {...a} value={(value as string) ?? names[0]} onChange={(e) => ctx.set(path, e.target.value === names[0] ? undefined : e.target.value)}>
        {names.map((n, i) => (
          <option key={n} value={n}>
            {i === 0 ? "—" : title(n.replace(/^[A-Z]+_/, "").toLowerCase())}
          </option>
        ))}
      </select>
    );
  }
  if (field.type === "float" || field.type === "int") {
    // Optional fields distinguish a blank (use the default) from an explicit zero.
    const implicitZero = field.type === "int" && !field.optional;
    return <Commit a={field.optional ? { ...a, placeholder: "Default" } : a} value={String(value ?? (implicitZero ? 0 : ""))} type="number" onCommit={(v) => ctx.set(path, v === "" || (implicitZero && Number(v) === 0) ? undefined : Number(v))} />;
  }
  if (refAccepts(field.ref).length) {
    const options = refOptions(state, field.ref);
    const v = (value as string) ?? "";
    const known = !v || options.some((o) => o.id === v);
    return (
      <select {...a} value={v} className={known ? "" : "bad"} onChange={(e) => ctx.set(path, e.target.value || undefined)}>
        <option value="">— none —</option>
        {!known && <option value={v}>{v} (missing)</option>}
        {options.map((o) => (
          <option key={o.id} value={o.id}>
            {label(o)} · {o.id}
          </option>
        ))}
      </select>
    );
  }
  if (field.ref === "dialogue") {
    const v = (value as string) ?? "";
    return (
      <select {...a} value={v} onChange={(e) => ctx.set(path, e.target.value || undefined)}>
        <option value="">— choose a dialogue file —</option>
        {/* The list is a convenience (it skips hidden folders and other
            extensions); the loader decides whether a path works, and the
            status bar reports it if not. */}
        {v && !state.dialogues.includes(v) && <option value={v}>{v} (not listed)</option>}
        {state.dialogues.map((d) => (
          <option key={d} value={d}>
            {d}
          </option>
        ))}
      </select>
    );
  }
  const list = field.ref === "flag" ? `flags-${path.join("-")}` : undefined;
  return (
    <>
      <Commit a={a} value={(value as string) ?? ""} list={list} mono={!!field.ref} onCommit={(v) => ctx.set(path, v || undefined)} />
      {list && (
        <datalist id={list}>
          {state.flags.map((f) => (
            <option key={f} value={f} />
          ))}
        </datalist>
      )}
    </>
  );
}

/** A text field that keeps typing local and commits on blur or Enter. */
type A11y = { id?: string; "aria-label"?: string; placeholder?: string; autoFocus?: boolean };

/** Fields whose typing hasn't been committed yet, so leaving the page can
 * warn about them. */
export const drafts = new Set<symbol>();

export function Commit({ value, onCommit, long, type, list, mono, a, grow }: { value: string; onCommit: (v: string) => void; long?: boolean; type?: string; list?: string; mono?: boolean; a?: A11y; grow?: boolean }) {
  const [draft, setDraft] = useState(value);
  // A growing text area is as tall as its text, so prose reads whole.
  const area = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const t = area.current;
    if (!grow || !t) return;
    t.style.height = "auto";
    t.style.height = `${t.scrollHeight + 2}px`;
  });
  const shown = useRef(value);
  useEffect(() => {
    // Follow the server's value unless the author has typed since the last
    // one arrived, so a slow response doesn't wipe newer typing.
    setDraft((d) => (d === shown.current ? value : d));
    shown.current = value;
  }, [value]);
  const me = useRef(Symbol("draft"));
  useEffect(() => {
    const id = me.current;
    if (draft !== value) drafts.add(id);
    else drafts.delete(id);
    return () => {
      drafts.delete(id);
    };
  }, [draft, value]);
  const commit = () => {
    if (draft !== value) onCommit(draft);
  };
  const props = {
    ...a,
    value: draft,
    onChange: (e: { target: { value: string } }) => setDraft(e.target.value),
    onBlur: commit,
    className: mono ? "mono" : undefined,
    onKeyDown: (e: React.KeyboardEvent) => {
      if (e.key === "Escape") setDraft(value);
      if (e.key === "Enter" && (!long || e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        commit();
      }
    },
  };
  return long ? <textarea ref={area} rows={grow ? 1 : Math.min(10, Math.max(2, Math.ceil((draft.length + 8) / 34)))} {...props} /> : <input type={type ?? "text"} list={list} {...props} />;
}

const origins: Record<string, [string, string]> = {
  ORIGIN_HUMAN: ["Human", "h"],
  ORIGIN_AI: ["AI", "ai"],
  ORIGIN_HUMAN_THEN_AI: ["AI edited", "ai2"],
};

function TextField({ value, path, ctx, long, a }: { value: Json | undefined; path: (string | number)[]; ctx: Ctx; long: boolean; a?: A11y }) {
  const text = (get(value, "value") as string) ?? "";
  const origin = get(value, "provenance", "origin") as string | undefined;
  const [name, cls] = origins[origin ?? ""] ?? [];
  const who = [get(value, "provenance", "author"), get(value, "provenance", "changed_at")].filter(Boolean).join(" · ");
  return (
    <div style={{ position: "relative" }}>
      <Commit a={a} value={text} long={long} onCommit={(v) => ctx.set([...path, "value"], v)} />
      {name && (
        <span className={`prov ${cls}`} title={who} style={{ position: "absolute", right: 6, bottom: long ? 8 : 6, background: "var(--bg)" }}>
          {name}
        </span>
      )}
    </div>
  );
}
