import { useContext, useId, useState, type ReactNode } from "react";
import type { Entity, Field, Json, Message, Obj } from "../api";
import { candidates, label, shortName, summary, valuesAt, zero } from "../model";
import { RootContext, useEnv } from "./context";
import { isRef, resolveRef, stepsFrom } from "./refs";

// The kit: the controls cards are built from. A package's card.tsx
// imports them from "bellweather/editor"; the generic card uses them too.

export function words(name: string): string {
  const s = name.replace(/_/g, " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
}

// Row is one labelled control: a label, an optional hint and tags, and the
// control.
export function Row(props: { label: string; hint?: string; htmlFor?: string; tags?: ReactNode; dim?: boolean; children: ReactNode }) {
  return (
    <div className={"field" + (props.dim ? " unset" : "")}>
      <div className="flabel">
        <label htmlFor={props.htmlFor}>{props.label}</label>
        {props.tags}
      </div>
      {props.hint && <div className="hint">{props.hint}</div>}
      {props.children}
    </div>
  );
}

export function Text(props: { value: string; onChange: (v: string) => void; id?: string; placeholder?: string; multiline?: boolean; mono?: boolean }) {
  const cls = props.mono ? "mono" : undefined;
  if (props.multiline) {
    const rows = Math.min(8, Math.max(2, Math.ceil(props.value.length / 56)));
    return <textarea id={props.id} className={cls} rows={rows} value={props.value} placeholder={props.placeholder} onChange={(e) => props.onChange(e.target.value)} />;
  }
  return <input id={props.id} className={cls} value={props.value} placeholder={props.placeholder} onChange={(e) => props.onChange(e.target.value)} />;
}

export function Switch(props: { value: boolean; onChange: (v: boolean) => void; id?: string; label?: string }) {
  return (
    <button id={props.id} role="switch" aria-checked={props.value} aria-label={props.label} className={"switch" + (props.value ? " on" : "")} onClick={() => props.onChange(!props.value)}>
      <span />
    </button>
  );
}

// Seg picks one of a few options; Select is for many.
export function Seg(props: { value: string; options: { value: string; label?: string }[]; onChange: (v: string) => void }) {
  return (
    <div className="seg" role="radiogroup">
      {props.options.map((o) => (
        <button key={o.value} role="radio" aria-checked={props.value === o.value} className={props.value === o.value ? "on" : ""} onClick={() => props.onChange(o.value)}>
          {o.label ?? o.value}
        </button>
      ))}
    </div>
  );
}

export function Select(props: { value: string; options: (string | { value: string; label: string })[]; onChange: (v: string) => void; id?: string; empty?: string }) {
  return (
    <select id={props.id} value={props.value} onChange={(e) => props.onChange(e.target.value)}>
      {props.empty !== undefined && <option value="">{props.empty}</option>}
      {props.options.map((o) => {
        const x = typeof o === "string" ? { value: o, label: o } : o;
        return (
          <option key={x.value} value={x.value}>
            {x.label}
          </option>
        );
      })}
    </select>
  );
}

// Ref edits a text field that may instead name another value, such as a
// room's arrival text that is its description's text. A reference shows
// the path and what it reads now; plain text has a button to link it.
export function Ref(props: { value: string; onChange: (v: string) => void; id?: string; multiline?: boolean; entityField?: boolean }) {
  const env = useEnv();
  const [picking, setPicking] = useState(false);
  if (isRef(props.value)) {
    const now = resolveRef(props.value, env.entity, env.entities);
    const shown = now === undefined ? undefined : Array.isArray(now) ? now.join(", ") : String(now);
    const target = props.entityField && typeof now === "string" ? env.entities.find((e) => e.id === now) : undefined;
    return (
      <div className="ref">
        <div className="refhead">
          <span className="refpath" title={props.value}>
            {props.value
              .slice(1)
              .split(".")
              .map((t, i) => (
                <span key={i}>{t}</span>
              ))}
          </span>
          <button className="link" onClick={() => props.onChange(shown && !props.entityField ? shown : "")} title="Write a value here instead">
            unlink
          </button>
        </div>
        <div className={"refnow" + (shown === undefined ? " missing" : "")}>
          {shown === undefined ? "leads nowhere" : target ? <button className="link" onClick={() => env.open(target.id)}>{label(target)}</button> : shown}
        </div>
      </div>
    );
  }
  return (
    <div className="refable">
      {picking ? (
        <RefPicker
          onPick={(p) => {
            props.onChange(p);
            setPicking(false);
          }}
          onCancel={() => setPicking(false)}
        />
      ) : (
        <>
          <Text id={props.id} value={props.value} multiline={props.multiline} onChange={props.onChange} />
          <button className="linkbtn" title="Use another value instead, such as this entity's description" aria-label="Link to another value" onClick={() => setPicking(true)}>
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1" />
              <path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1" />
            </svg>
          </button>
        </>
      )}
    </div>
  );
}

// RefPicker builds a reference one step at a time from the entity itself:
// a component's field, then on through fields that hold entity ids.
function RefPicker(props: { onPick: (path: string) => void; onCancel: () => void }) {
  const env = useEnv();
  const [steps, setSteps] = useState<string[]>([]);
  const byId = new Map(env.entities.map((e) => [e.id, e]));
  byId.set(env.entity.id, env.entity);
  const path = "$self" + steps.map((s) => "." + s).join("");
  const now = steps.length > 0 ? resolveRef(path, env.entity, env.entities) : env.entity.id;
  const at = typeof now === "string" ? byId.get(now) : undefined;
  const options = steps.length === 0 || at ? stepsFrom(steps.length === 0 ? env.entity : at, env.schema) : [];
  const shown = now === undefined ? "nothing" : Array.isArray(now) ? now.join(", ") : String(now);
  const last = steps.length > 0 ? options.length === 0 || !at : false;
  return (
    <div className="refpick">
      <div className="refpath">
        <span>self</span>
        {steps.map((s, i) => (
          <span key={i}>{s.replace(".", " › ")}</span>
        ))}
        {options.length > 0 && (
          <select
            autoFocus
            aria-label="Next step"
            value=""
            onChange={(e) => e.target.value && setSteps([...steps, e.target.value])}
          >
            <option value="">{steps.length === 0 ? "this entity's…" : "then…"}</option>
            {options.map((o) => (
              <option key={o.comp + "." + o.field} value={o.comp + "." + o.field}>
                {o.comp} › {o.field}
                {o.entity ? " ›" : ""}
              </option>
            ))}
          </select>
        )}
      </div>
      {steps.length > 0 && <div className="refnow">reads now: {shown}</div>}
      <div className="refbtns">
        <button className="btn" onClick={props.onCancel}>
          Cancel
        </button>
        {steps.length > 0 && (
          <button className="btn" onClick={() => setSteps(steps.slice(0, -1))}>
            Back
          </button>
        )}
        <button className="btn pri" disabled={steps.length === 0} onClick={() => props.onPick(path)}>
          {last ? "Use it" : "Use this"}
        </button>
      </div>
    </div>
  );
}

// EntityPick chooses an entity, offering those with every component the
// field needs (short names such as "Location").
export function EntityPick(props: { value: string; onChange: (v: string) => void; needs?: string[]; id?: string; placeholder?: string; allowRef?: boolean }) {
  const env = useEnv();
  if (props.allowRef !== false && isRef(props.value)) {
    return <Ref value={props.value} onChange={props.onChange} entityField />;
  }
  const list = candidates(env.entities, props.needs);
  const known = props.value === "" || env.entities.some((e) => e.id === props.value);
  return (
    <div className="pick">
      <select id={props.id} value={props.value} onChange={(e) => props.onChange(e.target.value)}>
        <option value="">{props.placeholder ?? "(none)"}</option>
        {!known && <option value={props.value}>{props.value} (missing)</option>}
        {list.map((e) => (
          <option key={e.id} value={e.id}>
            {label(e)} · {e.id}
          </option>
        ))}
      </select>
      {props.value !== "" && props.placeholder === undefined && (
        <button className="go" aria-label="Open this entity" title="Open" onClick={() => env.open(props.value)}>
          ↗
        </button>
      )}
      {props.needs && props.needs.length > 0 && <span className="needs">needs {props.needs.join(", ")}</span>}
    </div>
  );
}

// Chips edits a list of words, or of entities when entity is set.
export function Chips(props: { value: string[]; onChange: (v: string[]) => void; entity?: boolean; needs?: string[]; id?: string; options?: string[] }) {
  const env = useEnv();
  const [text, setText] = useState("");
  const v = props.value;
  const add = (x: string) => {
    const t = x.trim();
    if (t !== "" && !v.includes(t)) {
      props.onChange([...v, t]);
    }
    setText("");
  };
  const byId = new Map(env.entities.map((e) => [e.id, e]));
  return (
    <div className="chips">
      {v.map((x, i) => (
        <span key={x + i} className={"chip" + (props.entity ? " ref" : "")}>
          {props.entity ? (
            <button className="link" onClick={() => env.open(x)}>
              {byId.has(x) ? label(byId.get(x)) : x}
            </button>
          ) : (
            x
          )}
          <button className="x" aria-label={`Remove ${x}`} onClick={() => props.onChange(v.filter((_, j) => j !== i))}>
            ×
          </button>
        </span>
      ))}
      {props.entity ? (
        <EntityPick id={props.id} value="" needs={props.needs} onChange={add} placeholder="+ add" allowRef={false} />
      ) : props.options ? (
        <select id={props.id} className="chipin" value="" onChange={(e) => add(e.target.value)}>
          <option value="">+ add</option>
          {props.options
            .filter((o) => !v.includes(o))
            .map((o) => (
              <option key={o}>{o}</option>
            ))}
        </select>
      ) : (
        <input
          id={props.id}
          className="chipin"
          placeholder="+ add"
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && add(text)}
          onBlur={() => text !== "" && add(text)}
        />
      )}
    </div>
  );
}

// List shows items folded to one line each; one opens to edit.
export function List<T extends Json>(props: {
  items: T[];
  onChange: (v: T[]) => void;
  summary?: (item: T) => ReactNode;
  render: (item: T, set: (v: T) => void, i: number) => ReactNode;
  make: () => T;
  noun: string;
  open?: number | null;
}) {
  const v = props.items;
  const [open, setOpen] = useState<number | null>(props.open ?? (v.length === 1 ? 0 : null));
  const put = (i: number, x: T | undefined) => props.onChange(x === undefined ? v.filter((_, j) => j !== i) : v.map((y, j) => (j === i ? x : y)));
  return (
    <div className="mlist">
      {v.map((item, i) => (
        <div key={i} className={"mitem" + (open === i ? " open" : "")}>
          <div className="mhead">
            <button className="fold" aria-expanded={open === i} onClick={() => setOpen(open === i ? null : i)}>
              <span className="caret">{open === i ? "▾" : "▸"}</span>
              <span className="sum">{(props.summary ? props.summary(item) : summary(item)) || <i>empty</i>}</span>
            </button>
            <button className="x" aria-label={`Remove this ${props.noun}`} onClick={() => put(i, undefined)}>
              ×
            </button>
          </div>
          {open === i && <div className="sub">{props.render(item, (x) => put(i, x), i)}</div>}
        </div>
      ))}
      <button
        className="add"
        onClick={() => {
          props.onChange([...v, props.make()]);
          setOpen(v.length);
        }}
      >
        + {props.noun}
      </button>
    </div>
  );
}

// Fields edits a message's fields generically, each with the control its
// type calls for. only and skip pick which fields to show.
export function Fields(props: { msg: Message; value: Obj; onChange: (v: Obj) => void; only?: string[]; skip?: string[] }) {
  const { msg, value, onChange } = props;
  const set = (name: string, v: Json | undefined) => {
    const next = { ...value };
    if (v === undefined) {
      delete next[name];
    } else {
      next[name] = v;
    }
    onChange(next);
  };
  return (
    <div className="fields">
      {msg.fields
        .filter((f) => (!props.only || props.only.includes(f.name)) && !props.skip?.includes(f.name))
        .map((f) => (
          <FieldRow key={f.name} f={f} value={value[f.name]} onChange={(v) => set(f.name, v)} />
        ))}
    </div>
  );
}

// FieldRow is one field of a message, labelled, with the generic control.
export function FieldRow(props: { f: Field; value: Json | undefined; onChange: (v: Json | undefined) => void; label?: string }) {
  const { f } = props;
  const env = useEnv();
  const id = useId();
  const v = props.value ?? zero(f, env.schema);
  const unset = props.value === undefined;
  const tags = (
    <>
      {f.owned && <span className="tag" title="Only its own package's systems change this while the game runs">set by its package</span>}
      {f.optional && unset && <span className="tag">not set</span>}
      {f.optional && !unset && (
        <button className="link" onClick={() => props.onChange(undefined)} title="Leave this unset">
          clear
        </button>
      )}
    </>
  );
  return (
    <Row label={props.label ?? words(f.name)} hint={f.comment} htmlFor={id} tags={tags} dim={unset && !f.list}>
      <FieldControl f={f} value={v} onChange={props.onChange} id={id} />
    </Row>
  );
}

// FieldControl is the generic control for a field's type, unlabelled.
export function FieldControl(props: { f: Field; value: Json; onChange: (v: Json | undefined) => void; id?: string }) {
  const { f, value: v, onChange: set, id } = props;
  const env = useEnv();
  const root = useContext(RootContext);
  if (f.map) {
    return <MapEditor f={f} v={v as Obj} set={set} />;
  }
  if (f.list) {
    switch (f.kind) {
      case "message":
      case "any": {
        const msg = f.kind === "message" ? env.schema.messages[f.message ?? ""] : undefined;
        return (
          <List
            items={v as Obj[]}
            onChange={set}
            make={() => ({})}
            noun={words(f.name).replace(/s$/, "").toLowerCase()}
            render={(item, put) => (msg ? <Fields msg={msg} value={item} onChange={put} /> : <AnyEditor value={item} onChange={put} />)}
          />
        );
      }
      case "enum": {
        const vals = (env.schema.enums[f.enum ?? ""] ?? []).filter((x) => x.number !== 0);
        const cur = v as string[];
        return (
          <div className="seg multi">
            {vals.map((x) => {
              const on = cur.includes(x.name);
              return (
                <button key={x.name} aria-pressed={on} className={on ? "on" : ""} onClick={() => set(on ? cur.filter((y) => y !== x.name) : [...cur, x.name])}>
                  {enumWord(x.name)}
                </button>
              );
            })}
          </div>
        );
      }
      default: {
        const items = (v as Json[]).map(String);
        const num = f.kind !== "string";
        return (
          <Chips
            id={id}
            value={items}
            entity={f.entity}
            needs={f.needs}
            options={f.among ? valuesAt(root, f.among) : undefined}
            onChange={(x) => set(num ? x.map(Number) : x)}
          />
        );
      }
    }
  }
  switch (f.kind) {
    case "bool":
      return <Switch id={id} value={v === true} onChange={set} />;
    case "int":
    case "uint":
    case "float":
      return (
        <input
          id={id}
          type="number"
          className="num"
          step={f.kind === "float" ? "any" : 1}
          value={String(v ?? 0)}
          onChange={(e) => set(e.target.value === "" ? undefined : Number(e.target.value))}
        />
      );
    case "enum": {
      const vals = env.schema.enums[f.enum ?? ""] ?? [];
      const opts = vals.map((x) => ({ value: x.name, label: enumWord(x.name) }));
      return vals.length > 6 ? <Select id={id} value={String(v)} options={opts} onChange={set} /> : <Seg value={String(v)} options={opts} onChange={set} />;
    }
    case "message":
      if (v === null) {
        return (
          <button className="add" onClick={() => set({})}>
            + {words(f.name)}
          </button>
        );
      }
      return (
        <div className="sub">
          <Fields msg={env.schema.messages[f.message ?? ""]} value={v as Obj} onChange={set} />
        </div>
      );
    case "any":
      return v === null ? (
        <button className="add" onClick={() => set({})}>
          + {words(f.name)}
        </button>
      ) : (
        <AnyEditor value={v as Obj} onChange={set} />
      );
    case "bytes":
      return <div className="hint">{String(v).length} bytes, not editable here</div>;
  }
  if (f.entity) {
    return <EntityPick id={id} value={String(v)} needs={f.needs} onChange={set} />;
  }
  if (f.among) {
    return <Select id={id} value={String(v)} options={valuesAt(root, f.among)} empty="(none)" onChange={set} />;
  }
  const s = String(v);
  return <Ref id={id} value={s} onChange={set} multiline={s.length > 60 || /text|story|then|when|line|description|summary/.test(f.name)} />;
}

function enumWord(n: string): string {
  return n.toLowerCase().replace(/_/g, " ");
}

function MapEditor(props: { f: Field; v: Obj; set: (v: Json) => void }) {
  const env = useEnv();
  const [key, setKey] = useState("");
  const { f, v } = props;
  const valueField: Field = { ...f, map: undefined, list: false, name: "value" };
  return (
    <div className="mlist">
      {Object.entries(v).map(([k, x]) => (
        <div key={k} className="mitem open">
          <div className="mhead">
            <span className="key">{k}</span>
            <button
              className="x"
              aria-label={`Remove ${k}`}
              onClick={() => {
                const n = { ...v };
                delete n[k];
                props.set(n);
              }}
            >
              ×
            </button>
          </div>
          <div className="sub">
            <FieldControl f={valueField} value={x} onChange={(y) => props.set({ ...v, [k]: y ?? zero(valueField, env.schema) })} />
          </div>
        </div>
      ))}
      <input
        className="chipin"
        placeholder="+ key"
        value={key}
        onChange={(e) => setKey(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && key !== "" && !(key in v)) {
            props.set({ ...v, [key]: zero(valueField, env.schema) });
            setKey("");
          }
        }}
      />
    </div>
  );
}

// AnyEditor edits a field that holds any component, such as a state's
// data: pick the type, then its fields.
export function AnyEditor(props: { value: Obj; onChange: (v: Obj) => void }) {
  const env = useEnv();
  const v = props.value;
  const url = typeof v["@type"] === "string" ? v["@type"] : "";
  const full = url.slice(url.lastIndexOf("/") + 1);
  const t = env.schema.components.find((c) => c.full_name === full);
  const rest: Obj = { ...v };
  delete rest["@type"];
  return (
    <div className="anyed">
      <select value={full} onChange={(e) => props.onChange({ "@type": `type.googleapis.com/${e.target.value}` })}>
        <option value="">Choose a component…</option>
        {env.schema.components.map((c) => (
          <option key={c.full_name} value={c.full_name}>
            {c.name} · {c.package}
          </option>
        ))}
      </select>
      {t && (
        <RootContext.Provider value={rest}>
          <Fields msg={t} value={rest} onChange={(x) => props.onChange({ "@type": url, ...x })} />
        </RootContext.Provider>
      )}
      {!t && full !== "" && <div className="hint">{shortName(full)} isn't a component any package defines.</div>}
    </div>
  );
}

// anyType is the full name of the component an Any value holds.
export function anyType(v: Json): string {
  const url = v && typeof v === "object" && !Array.isArray(v) && typeof v["@type"] === "string" ? v["@type"] : "";
  return url.slice(url.lastIndexOf("/") + 1);
}

export type { Entity };
