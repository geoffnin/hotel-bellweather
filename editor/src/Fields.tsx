import { useId, useState } from "react";
import type { Entity, Field, Json, Message, Obj, Schema } from "./api";
import { candidates, label, shortName, summary, valuesAt, zero } from "./model";

// Ctx is what every field editor needs to know besides its own value.
export type Ctx = {
  schema: Schema;
  entities: Entity[];
  // The whole component being edited, for among fields.
  root: Json;
  open: (id: string) => void;
};

// Fields edits a message's fields as a list of labelled controls.
export function Fields(props: { msg: Message; value: Obj; ctx: Ctx; onChange: (v: Obj) => void; skip?: string[] }) {
  const { msg, value, ctx, onChange } = props;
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
        .filter((f) => !props.skip?.includes(f.name))
        .map((f) => (
          <FieldRow key={f.name} f={f} value={value[f.name]} ctx={ctx} onChange={(v) => set(f.name, v)} />
        ))}
    </div>
  );
}

function words(name: string): string {
  const s = name.replace(/_/g, " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
}

function FieldRow(props: { f: Field; value: Json | undefined; ctx: Ctx; onChange: (v: Json | undefined) => void }) {
  const { f, ctx } = props;
  const id = useId();
  const v = props.value ?? zero(f, ctx.schema);
  const unset = props.value === undefined;
  const control = editor(f, v, ctx, props.onChange, id);
  return (
    <div className={"field" + (unset && !f.list ? " unset" : "")}>
      <div className="flabel">
        <label htmlFor={id}>{words(f.name)}</label>
        {f.owned && <span className="tag" title="Only its own package's systems change this while the game runs">set by its package</span>}
        {f.optional && unset && <span className="tag">not set</span>}
        {f.optional && !unset && (
          <button className="link" onClick={() => props.onChange(undefined)} title="Leave this unset">
            clear
          </button>
        )}
      </div>
      {f.comment && <div className="hint">{f.comment}</div>}
      {control}
    </div>
  );
}

function editor(f: Field, v: Json, ctx: Ctx, set: (v: Json | undefined) => void, id: string) {
  if (f.map) {
    return <MapEditor f={f} v={v as Obj} ctx={ctx} set={set} />;
  }
  if (f.list) {
    switch (f.kind) {
      case "message":
      case "any":
        return <MessageList f={f} v={v as Json[]} ctx={ctx} set={set} />;
      case "enum":
        return <EnumSet f={f} v={v as string[]} ctx={ctx} set={set} />;
      default:
        return <Chips f={f} v={(v as Json[]).map(String)} ctx={ctx} set={set} id={id} />;
    }
  }
  return <Scalar f={f} v={v} ctx={ctx} set={set} id={id} />;
}

function Scalar(props: { f: Field; v: Json; ctx: Ctx; set: (v: Json | undefined) => void; id: string }) {
  const { f, v, ctx, set, id } = props;
  switch (f.kind) {
    case "bool":
      return (
        <button id={id} role="switch" aria-checked={v === true} className={"switch" + (v === true ? " on" : "")} onClick={() => set(!v)}>
          <span />
        </button>
      );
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
    case "enum":
      return <EnumOne f={f} v={String(v)} ctx={ctx} set={set} />;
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
          <Fields msg={ctx.schema.messages[f.message ?? ""]} value={v as Obj} ctx={ctx} onChange={set} />
        </div>
      );
    case "any":
      return v === null ? (
        <button className="add" onClick={() => set({})}>
          + {words(f.name)}
        </button>
      ) : (
        <AnyEditor v={v as Obj} ctx={ctx} set={set} />
      );
    case "bytes":
      return <div className="hint">{String(v).length} bytes, not editable here</div>;
  }
  if (f.entity) {
    return <EntityPick id={id} v={String(v)} needs={f.needs} ctx={ctx} set={(x) => set(x)} />;
  }
  if (f.among) {
    const opts = valuesAt(ctx.root, f.among);
    return (
      <select id={id} value={String(v)} onChange={(e) => set(e.target.value)}>
        <option value="">(none)</option>
        {opts.map((o) => (
          <option key={o}>{o}</option>
        ))}
      </select>
    );
  }
  const s = String(v);
  if (s.length > 60 || /text|story|then|when|line|description|summary/.test(f.name)) {
    return <textarea id={id} rows={Math.min(8, Math.max(2, Math.ceil(s.length / 56)))} value={s} onChange={(e) => set(e.target.value)} />;
  }
  return <input id={id} value={s} onChange={(e) => set(e.target.value)} />;
}

function EnumOne(props: { f: Field; v: string; ctx: Ctx; set: (v: Json) => void }) {
  const vals = props.ctx.schema.enums[props.f.enum ?? ""] ?? [];
  if (vals.length > 6) {
    return (
      <select value={props.v} onChange={(e) => props.set(e.target.value)}>
        {vals.map((x) => (
          <option key={x.name}>{x.name}</option>
        ))}
      </select>
    );
  }
  return (
    <div className="seg" role="radiogroup">
      {vals.map((x) => (
        <button key={x.name} role="radio" aria-checked={props.v === x.name} className={props.v === x.name ? "on" : ""} onClick={() => props.set(x.name)}>
          {enumWord(x.name)}
        </button>
      ))}
    </div>
  );
}

function enumWord(n: string): string {
  return n.toLowerCase().replace(/_/g, " ");
}

function EnumSet(props: { f: Field; v: string[]; ctx: Ctx; set: (v: Json) => void }) {
  const vals = (props.ctx.schema.enums[props.f.enum ?? ""] ?? []).filter((x) => x.number !== 0);
  return (
    <div className="seg multi">
      {vals.map((x) => {
        const on = props.v.includes(x.name);
        return (
          <button
            key={x.name}
            aria-pressed={on}
            className={on ? "on" : ""}
            onClick={() => props.set(on ? props.v.filter((y) => y !== x.name) : [...props.v, x.name])}
          >
            {enumWord(x.name)}
          </button>
        );
      })}
    </div>
  );
}

function Chips(props: { f: Field; v: string[]; ctx: Ctx; set: (v: Json) => void; id: string }) {
  const [text, setText] = useState("");
  const { f, v, ctx } = props;
  const add = (x: string) => {
    if (x.trim() !== "" && !v.includes(x.trim())) {
      props.set([...v, f.kind === "string" ? x.trim() : Number(x)]);
    }
    setText("");
  };
  const byId = new Map(ctx.entities.map((e) => [e.id, e]));
  return (
    <div className="chips">
      {v.map((x, i) => (
        <span key={x + i} className={"chip" + (f.entity ? " ref" : "")}>
          {f.entity ? (
            <button className="link" onClick={() => ctx.open(x)}>
              {byId.has(x) ? label(byId.get(x)) : x}
            </button>
          ) : (
            x
          )}
          <button className="x" aria-label={`Remove ${x}`} onClick={() => props.set(v.filter((_, j) => j !== i))}>
            ×
          </button>
        </span>
      ))}
      {f.entity ? (
        <EntityPick id={props.id} v="" needs={f.needs} ctx={ctx} set={(x) => add(x)} placeholder="+ add" />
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

// EntityPick chooses an entity, offering those with the components the
// field needs.
function EntityPick(props: { id: string; v: string; needs?: string[]; ctx: Ctx; set: (v: string) => void; placeholder?: string }) {
  const { ctx } = props;
  const list = candidates(ctx.entities, props.needs);
  const known = props.v === "" || ctx.entities.some((e) => e.id === props.v);
  return (
    <div className="pick">
      <select id={props.id} value={props.v} onChange={(e) => props.set(e.target.value)}>
        <option value="">{props.placeholder ?? "(none)"}</option>
        {!known && <option value={props.v}>{props.v} (missing)</option>}
        {list.map((e) => (
          <option key={e.id} value={e.id}>
            {label(e)} · {e.id}
          </option>
        ))}
      </select>
      {props.v !== "" && props.placeholder === undefined && (
        <button className="go" aria-label="Open this entity" title="Open" onClick={() => ctx.open(props.v)}>
          ↗
        </button>
      )}
      {props.needs && props.needs.length > 0 && <span className="needs">needs {props.needs.join(", ")}</span>}
    </div>
  );
}

function MessageList(props: { f: Field; v: Json[]; ctx: Ctx; set: (v: Json) => void }) {
  const { f, v, ctx } = props;
  const [open, setOpen] = useState<number | null>(v.length === 1 ? 0 : null);
  const msg = f.kind === "message" ? ctx.schema.messages[f.message ?? ""] : undefined;
  const put = (i: number, x: Json | undefined) => props.set(x === undefined ? v.filter((_, j) => j !== i) : v.map((y, j) => (j === i ? x : y)));
  return (
    <div className="mlist">
      {v.map((item, i) => (
        <div key={i} className={"mitem" + (open === i ? " open" : "")}>
          <div className="mhead">
            <button className="fold" aria-expanded={open === i} onClick={() => setOpen(open === i ? null : i)}>
              <span className="caret">{open === i ? "▾" : "▸"}</span>
              <span className="sum">{summary(item) || <i>empty</i>}</span>
            </button>
            <button className="x" aria-label="Remove this one" onClick={() => put(i, undefined)}>
              ×
            </button>
          </div>
          {open === i && (
            <div className="sub">
              {msg ? (
                <Fields msg={msg} value={item as Obj} ctx={ctx} onChange={(x) => put(i, x)} />
              ) : (
                <AnyEditor v={item as Obj} ctx={ctx} set={(x) => put(i, x)} />
              )}
            </div>
          )}
        </div>
      ))}
      <button
        className="add"
        onClick={() => {
          props.set([...v, {}]);
          setOpen(v.length);
        }}
      >
        + {words(f.name).replace(/s$/, "")}
      </button>
    </div>
  );
}

function MapEditor(props: { f: Field; v: Obj; ctx: Ctx; set: (v: Json) => void }) {
  const [key, setKey] = useState("");
  const { f, v, ctx } = props;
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
          <div className="sub">{editor(valueField, x, ctx, (y) => props.set({ ...v, [k]: y ?? zero(valueField, ctx.schema) }), `${f.name}-${k}`)}</div>
        </div>
      ))}
      <input className="chipin" placeholder="+ key" value={key} onChange={(e) => setKey(e.target.value)} onKeyDown={(e) => {
        if (e.key === "Enter" && key !== "" && !(key in v)) {
          props.set({ ...v, [key]: zero(valueField, ctx.schema) });
          setKey("");
        }
      }} />
    </div>
  );
}

// AnyEditor edits a field that holds any component, such as a state's
// data: pick the type, then its fields.
function AnyEditor(props: { v: Obj; ctx: Ctx; set: (v: Json) => void }) {
  const { v, ctx } = props;
  const url = typeof v["@type"] === "string" ? v["@type"] : "";
  const full = url.slice(url.lastIndexOf("/") + 1);
  const t = ctx.schema.components.find((c) => c.full_name === full);
  const rest: Obj = { ...v };
  delete rest["@type"];
  return (
    <div className="anyed">
      <select value={full} onChange={(e) => props.set({ "@type": `type.googleapis.com/${e.target.value}` })}>
        <option value="">Choose a component…</option>
        {ctx.schema.components.map((c) => (
          <option key={c.full_name} value={c.full_name}>
            {c.name} · {c.package}
          </option>
        ))}
      </select>
      {t && <Fields msg={t} value={rest} ctx={ctx} onChange={(x) => props.set({ "@type": url, ...x })} />}
      {!t && full !== "" && <div className="hint">{shortName(full)} isn't a component any package defines.</div>}
    </div>
  );
}
