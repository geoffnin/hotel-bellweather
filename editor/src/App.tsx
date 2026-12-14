import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, ApiError, type Entity, type Kind, type Schema, type State } from "./api";
import { describe, empty, push, type History, type Step } from "./history";
import { Icon } from "./icons";
import { Inspector } from "./Inspector";
import { mentioned } from "./model";
import { NewEntity } from "./NewEntity";
import { Outliner } from "./Outliner";
import { Placeholder, planned } from "./Placeholder";

const workspaces: [string, string][] = [["Layout", "tree"], ["Map", "map"], ["Logic", "graph"], ["Data", "table"], ["Dialogue", "speech"], ["Playtest", "play"]];

interface Toast {
  text: string;
  error?: boolean;
  undo?: boolean;
}

export function App() {
  const [schema, setSchema] = useState<Schema>();
  const [state, setState] = useState<State>();
  const [selected, setSelected] = useState("");
  const [ws, setWs] = useState("Layout");
  const [history, setHistory] = useState<History>(empty);
  const [toast, setToast] = useState<Toast>();
  const [creating, setCreating] = useState(false);
  const busy = useRef(false);

  useEffect(() => {
    Promise.all([api.schema(), api.state()])
      .then(([sc, st]) => {
        setSchema(sc);
        setState(st);
        setSelected(st.entities.find((e) => e.kind === "room")?.id ?? st.entities[0]?.id ?? "");
      })
      .catch((e) => setToast({ text: `Can't reach the editor server: ${e.message}`, error: true }));
  }, []);

  useEffect(() => {
    if (!toast || toast.error) return;
    const t = setTimeout(() => setToast(undefined), 5000);
    return () => clearTimeout(t);
  }, [toast]);

  /** Runs one API call at a time and keeps the newest state. */
  const run = useCallback(async <T,>(f: () => Promise<T>, apply: (r: T) => State): Promise<T | undefined> => {
    if (busy.current) return undefined;
    busy.current = true;
    try {
      const r = await f();
      setState(apply(r));
      return r;
    } catch (e) {
      if (e instanceof ApiError && e.state) setState(e.state);
      setToast({ text: (e as Error).message, error: true });
      return undefined;
    } finally {
      busy.current = false;
    }
  }, []);

  const apply = useCallback(
    async (s: Step, direction: "do" | "undo"): Promise<boolean> => {
      const fwd = direction === "do";
      let r: unknown;
      switch (s.type) {
        case "update":
          r = await run(() => api.update(fwd ? s.after : s.before), (x) => x);
          break;
        case "create":
          r = fwd ? await run(() => api.create(s.req), (x) => x) : await run(() => api.remove(s.id), (x) => x.state);
          break;
        case "delete":
          if (fwd) {
            const res = await run(() => api.remove(s.id), (x) => x.state);
            if (res) s.removed = res.removed;
            r = res;
          } else r = await run(() => api.restore(s.removed), (x) => x);
          break;
      }
      if (r) setSelected(s.type === "create" && !fwd ? "" : s.id);
      return r !== undefined;
    },
    [run],
  );

  const change = useCallback(
    async (next: Entity) => {
      const before = state?.entities.find((e) => e.id === next.id)?.entity;
      if (!before) return;
      if (await run(() => api.update(next), (x) => x)) setHistory((h) => push(h, { type: "update", id: next.id, before, after: next }));
    },
    [run, state],
  );

  const create = async (req: { kind: Kind; id: string; name: string; in: string }) => {
    setCreating(false);
    if (await run(() => api.create(req), (x) => x)) {
      setHistory((h) => push(h, { type: "create", id: req.id, req }));
      setSelected(req.id);
    }
  };

  const remove = useCallback(async () => {
    if (!selected) return;
    const res = await run(() => api.remove(selected), (x) => x.state);
    if (res) {
      setHistory((h) => push(h, { type: "delete", id: selected, removed: res.removed }));
      setToast({ text: `Deleted ${selected}.`, undo: true });
      setSelected("");
    }
  }, [run, selected]);

  const undo = useCallback(async () => {
    const s = history.done.at(-1);
    if (s && (await apply(s, "undo"))) setHistory((h) => ({ done: h.done.slice(0, -1), undone: [...h.undone, s] }));
  }, [apply, history]);

  const redo = useCallback(async () => {
    const s = history.undone.at(-1);
    if (s && (await apply(s, "do"))) setHistory((h) => ({ done: [...h.done, s], undone: h.undone.slice(0, -1) }));
  }, [apply, history]);

  const dirty = state?.files.filter((f) => f.dirty) ?? [];
  const save = useCallback(async () => {
    if (await run(() => api.save(), (x) => x)) setToast({ text: `Saved ${dirty.map((f) => f.path).join(", ") || "nothing new"}.` });
  }, [run, dirty]);

  const revert = async () => {
    if (await run(() => api.revert(), (x) => x)) {
      setHistory(empty);
      setToast({ text: "Reloaded the world from disk. Unsaved edits were dropped." });
    }
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const typing = e.target instanceof HTMLElement && e.target.closest("input,textarea,select");
      const mod = e.metaKey || e.ctrlKey;
      if (mod && e.key.toLowerCase() === "s") {
        e.preventDefault();
        save();
      } else if (typing) {
        return;
      } else if (mod && e.key.toLowerCase() === "z") {
        e.preventDefault();
        if (e.shiftKey) redo();
        else undo();
      } else if (mod && e.key.toLowerCase() === "y") {
        e.preventDefault();
        redo();
      } else if (e.key === "Delete" || e.key === "Backspace") {
        remove();
      } else if (e.key.toLowerCase() === "n" && !mod) {
        e.preventDefault();
        setCreating(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [save, undo, redo, remove]);

  useEffect(() => {
    if (!dirty.length) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty.length]);

  const row = state?.entities.find((e) => e.id === selected);
  const broken = useMemo(() => (state?.problem ? mentioned(state.problem, state) : []), [state]);
  const counts = useMemo(() => {
    const c: Record<string, number> = {};
    for (const e of state?.entities ?? []) c[e.kind] = (c[e.kind] ?? 0) + 1;
    return c;
  }, [state]);

  return (
    <div className="app">
      <div className="top">
        <div className="brand"><Icon name="hotel" />World editor <span className="sub">· {state?.world ?? "…"}</span></div>
        <nav className="ws">
          {workspaces.map(([name, icon]) => (
            <button key={name} className={name === ws ? "on" : ""} onClick={() => setWs(name)}>
              <Icon name={icon} />
              {name}
              {name !== "Layout" && <span className="soon">soon</span>}
            </button>
          ))}
        </nav>
        <div className="grow" />
        <button className="iconbtn" disabled={!history.done.length} onClick={undo} title={history.done.length ? `Undo ${describe(history.done.at(-1)!)} (Ctrl+Z)` : "Nothing to undo"}><Icon name="undo" /></button>
        <button className="iconbtn" disabled={!history.undone.length} onClick={redo} title={history.undone.length ? `Redo ${describe(history.undone.at(-1)!)} (Ctrl+Shift+Z)` : "Nothing to redo"}><Icon name="redo" /></button>
        <button className="btn" onClick={revert} title="Drop unsaved edits and read the files again"><Icon name="reload" />Revert</button>
        <button className="btn pri" disabled={!dirty.length || !!state?.problem} onClick={save} title={state?.problem ? "Fix the load error first" : dirty.length ? "Save (Ctrl+S)" : "No unsaved changes"}><Icon name="save" />Save{dirty.length ? ` (${dirty.length})` : ""}</button>
      </div>

      {!state || !schema ? (
        <div className="empty">Loading the world…</div>
      ) : ws === "Layout" ? (
        <div className="main" style={{ gridTemplateColumns: "290px 1fr 420px" }}>
          <Outliner state={state} selected={selected} onSelect={setSelected} onNew={() => setCreating(true)} broken={broken} />
          <TextView id={selected} revision={state.revision} />
          <Inspector row={row} state={state} schema={schema} onChange={change} onDelete={remove} onSelect={setSelected} />
        </div>
      ) : (
        <div className="main"><Placeholder view={planned[ws]} /></div>
      )}

      <div className="status">
        {state?.problem ? (
          <span className="bad" title={state.problem}>
            <Icon name="warn" />
            Doesn't load:&nbsp;
            {renderProblem(state.problem, broken, setSelected)}
          </span>
        ) : (
          <span className="ok"><Icon name="check" />World loads</span>
        )}
        <span className="grow" />
        {state && <span>{state.entities.length} entities · {counts.room ?? 0} rooms · {counts.exit ?? 0} exits · {(counts.item ?? 0) + (counts.npc ?? 0)} things</span>}
        <span className={dirty.length ? "dirty" : ""}>{dirty.length ? `Unsaved: ${dirty.map((f) => f.path).join(", ")}` : "All saved"}</span>
      </div>

      {creating && state && <NewEntity state={state} selected={row} onCreate={create} onClose={() => setCreating(false)} />}
      {toast && (
        <div className={`toast ${toast.error ? "err" : ""}`} role="status">
          <span>{toast.text}</span>
          {toast.undo && <button onClick={() => { setToast(undefined); undo(); }}>Undo</button>}
          <button className="iconbtn" onClick={() => setToast(undefined)} title="Dismiss"><Icon name="x" /></button>
        </div>
      )}
    </div>
  );
}

function renderProblem(problem: string, ids: string[], select: (id: string) => void) {
  if (!ids.length) return problem;
  const parts = problem.split(new RegExp(`(?<![a-z0-9_-])(${ids.map((i) => i.replace(/[-]/g, "\\-")).join("|")})(?![a-z0-9_.-])`));
  return parts.map((p, i) => (ids.includes(p) ? <button key={i} onClick={() => select(p)}>{p}</button> : <span key={i}>{p}</span>));
}

function TextView({ id, revision }: { id: string; revision: number }) {
  const [text, setText] = useState("");
  useEffect(() => {
    if (!id) {
      setText("");
      return;
    }
    let live = true;
    api.text(id).then((t) => live && setText(t), () => live && setText(""));
    return () => {
      live = false;
    };
  }, [id, revision]);
  return (
    <div className="area center">
      <div className="ahead"><span className="etype"><Icon name="copy" />Text</span><span className="muted">The selected entity as it will be saved</span></div>
      <div className="abody">{id ? <pre className="text">{text}</pre> : <div className="empty">Nothing selected.</div>}</div>
    </div>
  );
}
