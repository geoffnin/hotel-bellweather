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
  /** A delete whose Undo the toast offers. */
  step?: Step;
}

export function App() {
  const [schema, setSchema] = useState<Schema>();
  const [state, setState] = useState<State>();
  const [selected, setSelected] = useState("");
  const [ws, setWs] = useState("Layout");
  const [history, setHistory] = useState<History>(empty);
  const [toast, setToast] = useState<Toast>();
  const [creating, setCreating] = useState(false);


  useEffect(() => {
    if (!toast || toast.error) return;
    const t = setTimeout(() => setToast(undefined), 5000);
    return () => clearTimeout(t);
  }, [toast]);

  // Refs mirror the newest state and history so queued operations work on
  // what the server last accepted, not on what a render captured.
  const stateRef = useRef<State>(undefined);
  const historyRef = useRef<History>(empty);
  const queue = useRef<Promise<unknown>>(Promise.resolve());
  const [pending, setPending] = useState(0);

  const commitState = useCallback((s: State) => {
    stateRef.current = s;
    setState(s);
  }, []);
  const commitHistory = useCallback((next: History) => {
    historyRef.current = next;
    setHistory(next);
  }, []);
  const record = useCallback(
    (step: Step) => {
      commitHistory(push(historyRef.current, step));
      // A new step means a delete toast's Undo would no longer undo that delete.
      setToast((t) => (t?.step && t.step !== step ? undefined : t));
    },
    [commitHistory],
  );

  useEffect(() => {
    Promise.all([api.schema(), api.state()])
      .then(([sc, st]) => {
        setSchema(sc);
        commitState(st);
        setSelected(st.entities.find((e) => e.kind === "room")?.id ?? st.entities[0]?.id ?? "");
      })
      .catch((e) => setToast({ text: `Can't reach the editor server: ${e.message}`, error: true }));
  }, [commitState]);

  /** Queues an operation: they run one at a time, in order, so no edit is
   * dropped or applied to a stale copy of an entity. */
  const failures = useRef(0);
  const enqueue = useCallback(
    <T,>(op: () => Promise<T>): Promise<T | undefined> => {
      setPending((n) => n + 1);
      const p = queue.current.then(async () => {
        try {
          return await op();
        } catch (e) {
          failures.current++;
          if (e instanceof ApiError && e.state) commitState(e.state);
          setToast({ text: (e as Error).message, error: true });
          return undefined;
        } finally {
          setPending((n) => n - 1);
        }
      });
      queue.current = p;
      return p;
    },
    [commitState],
  );

  /** Applies a history step forward or backward. Throws on failure. */
  const applyStep = useCallback(
    async (s: Step, fwd: boolean) => {
      switch (s.type) {
        case "update":
          commitState(await api.restoreVersion(fwd ? s.after : s.before));
          break;
        case "create":
          commitState(fwd ? await api.create(s.req) : (await api.remove(s.id)).state);
          break;
        case "delete":
          if (fwd) {
            const res = await api.remove(s.id);
            s.removed = res.removed;
            commitState(res.state);
          } else commitState(await api.restore(s.removed));
          break;
      }
      setSelected(s.type === "create" && !fwd ? "" : s.id);
    },
    [commitState],
  );

  const change = useCallback(
    (id: string, mutate: (e: Entity) => Entity) =>
      enqueue(async () => {
        const before = stateRef.current?.entities.find((e) => e.id === id)?.entity;
        if (!before) return;
        const after = mutate(before);
        if (JSON.stringify(after) === JSON.stringify(before)) return;
        const next = await api.update(after);
        commitState(next);
        // Record what the server kept, provenance stamps included, so undo
        // and redo put back exact versions.
        const kept = next.entities.find((e) => e.id === id)?.entity ?? after;
        record({ type: "update", id, before, after: kept });
      }),
    [enqueue, commitState, record],
  );

  const create = (req: { kind: Kind; id: string; name: string; in: string }) => {
    setCreating(false);
    enqueue(async () => {
      commitState(await api.create(req));
      record({ type: "create", id: req.id, req });
      setSelected(req.id);
    });
  };

  const remove = useCallback(() => {
    const id = selected;
    if (!id) return;
    enqueue(async () => {
      if (!stateRef.current?.entities.some((e) => e.id === id)) return;
      const res = await api.remove(id);
      commitState(res.state);
      const step: Step = { type: "delete", id, removed: res.removed };
      record(step);
      setToast({ text: `Deleted ${id}.`, step });
      setSelected("");
    });
  }, [enqueue, commitState, record, selected]);

  /** Undoes the newest step; with only, only if that step is still newest. */
  const undo = useCallback(
    (only?: Step) =>
      enqueue(async () => {
        const s = historyRef.current.done.at(-1);
        if (!s) return;
        if (only && s !== only) {
          setToast({ text: "Other changes came after that; use Undo in the toolbar to step back through them." });
          return;
        }
        await applyStep(s, false);
        const h = historyRef.current;
        commitHistory({ done: h.done.slice(0, -1), undone: [...h.undone, s] });
      }),
    [enqueue, applyStep, commitHistory],
  );

  const redo = useCallback(
    () =>
      enqueue(async () => {
        const s = historyRef.current.undone.at(-1);
        if (!s) return;
        await applyStep(s, true);
        const h = historyRef.current;
        commitHistory({ done: [...h.done, s], undone: h.undone.slice(0, -1) });
      }),
    [enqueue, applyStep, commitHistory],
  );

  const save = useCallback(() => {
    // Leaving the focused field commits its draft first; the queue keeps
    // that edit ahead of the save.
    const mark = failures.current;
    if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
    enqueue(async () => {
      // An edit queued ahead of the save failed (the draft included): don't
      // save without it, and keep its error showing.
      if (failures.current !== mark) return;
      const files = stateRef.current?.files.filter((f) => f.dirty).map((f) => f.path) ?? [];
      commitState(await api.save());
      setToast({ text: files.length ? `Saved ${files.join(", ")}.` : "Nothing new to save." });
    });
  }, [enqueue, commitState]);

  const revert = () =>
    enqueue(async () => {
      commitState(await api.revert());
      commitHistory(empty);
      setToast({ text: "Reloaded the world from disk. Unsaved edits were dropped." });
    });

  const dirty = state?.files.filter((f) => f.dirty) ?? [];

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // The new-entity dialog handles its own keys.
      if (creating) return;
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
        if (!e.repeat) remove();
      } else if (e.key.toLowerCase() === "n" && !mod) {
        e.preventDefault();
        setCreating(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [save, undo, redo, remove, creating]);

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
        <button className="iconbtn" disabled={!history.done.length} onClick={() => undo()} title={history.done.length ? `Undo ${describe(history.done.at(-1)!)} (Ctrl+Z)` : "Nothing to undo"}><Icon name="undo" /></button>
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
          <Inspector key={row?.id ?? ""} row={row} state={state} schema={schema} onChange={change} onDelete={remove} onSelect={setSelected} />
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
        {pending > 0 && <span className="dirty">Working…</span>}
        {state && <span>{state.entities.length} entities · {counts.room ?? 0} rooms · {counts.exit ?? 0} exits · {(counts.item ?? 0) + (counts.npc ?? 0)} things</span>}
        <span className={dirty.length ? "dirty" : ""}>{dirty.length ? `Unsaved: ${dirty.map((f) => f.path).join(", ")}` : "All saved"}</span>
      </div>

      {creating && state && <NewEntity state={state} selected={row} onCreate={create} onClose={() => setCreating(false)} />}
      {toast && (
        <div className={`toast ${toast.error ? "err" : ""}`} role="status">
          <span>{toast.text}</span>
          {toast.step && <button onClick={() => { const step = toast.step; setToast(undefined); undo(step); }}>Undo</button>}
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
