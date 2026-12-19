import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, ApiError, type Entity, type Json, type NewEntityRequest, type Schema, type State, type TryFrom } from "./api";
import { Batch } from "./Batch";
import { drafts } from "./fields";
import { describe, empty, push, touched, type History, type Step } from "./history";
import { Icon } from "./icons";
import { Inspector } from "./Inspector";
import { label, matches, mentioned, parseQuery } from "./model";
import { NewEntity } from "./NewEntity";
import { Placeholder, planned } from "./Placeholder";
import { Sheet } from "./Sheet";
import { Left } from "./Tree";
import { MapView } from "./Map";
import { LogicView, type LogicMode } from "./Logic";
import { PlaytestView } from "./Playtest";
import { DialogueView } from "./Dialogue";
import { StoryView, type StorySel } from "./Story";
import { tryEntity, tryFact, tryMoment } from "./factsmodel";
import { playFrom, readBeats } from "./beatsmodel";
import { SettingsDialog } from "./Settings";
import { withPlot } from "./mapmodel";
import { refKind, refName } from "./relations";
import { back as navBack, emptyNav, forward as navForward, here as navHere, type Place } from "./nav";

const workspaces: [string, string][] = [["Story", "timeline"], ["Data", "table"], ["Map", "map"], ["Logic", "graph"], ["Dialogue", "speech"], ["Playtest", "play"]];

interface Toast {
  text: string;
  error?: boolean;
  /** A delete whose Undo the toast offers. */
  step?: Step;
}

export function App() {
  const [schema, setSchema] = useState<Schema>();
  const [state, setState] = useState<State>();
  // The global selection: the entities selected, shared by every
  // workspace. Focus is an object that isn't an entity (a fact, a moment)
  // when one was chosen; choosing entities clears it.
  const [selected, setSelectedRaw] = useState<string[]>([]);
  const [focus, setFocus] = useState("");
  const setSelectedIds = useCallback((v: string[] | ((s: string[]) => string[])) => {
    setSelectedRaw(v);
    setFocus("");
  }, []);
  // anchor is where a range starts; cursor is the row the keyboard is on.
  const anchor = useRef("");
  const cursor = useRef("");
  // The list the selection was last made in: arrows step through its order.
  const activeList = useRef<"table" | "tree">("table");
  const treeOrder = useRef<string[] | null>(null);
  const [query, setQuery] = useState("");
  const [panel, setPanel] = useState<"inspector" | "text">("inspector");
  const [ws, setWs] = useState("Data");
  const [history, setHistory] = useState<History>(empty);
  const [toast, setToast] = useState<Toast>();
  const [creating, setCreating] = useState(false);
  // The Settings dialog (editor settings only, such as AI provider keys).
  const [settingsOpen, setSettingsOpen] = useState(false);
  // The entity whose name is being edited in the hierarchy, as after a
  // create in Godot.
  const [renaming, setRenaming] = useState("");
  // The dialogue file open in the Dialogue workspace.
  const [talkFile, setTalkFile] = useState("");
  // Where Try from here starts the next game, and a count that starts it.
  const [tryFrom, setTryFrom] = useState<TryFrom>();
  const [tryNonce, setTryNonce] = useState(0);
  // The beat or story fact the Map rings the rooms of.
  const [mapLens, setMapLens] = useState("");
  // Logic's view: the overview, a workflow's flow, or the thread.
  const [logicMode, setLogicMode] = useState<LogicMode>("overview");
  // Back and Forward through the places the author has been.
  const [nav, setNav] = useState(emptyNav);
  useEffect(() => {
    setNav((n) => navHere(n, { ws, sel: selected, focus, talk: talkFile }, Date.now()));
  }, [ws, selected, focus, talkFile]);
  const toPlace = useCallback((p: Place) => {
    const ids = new Set(stateRef.current?.entities.map((e) => e.id));
    setWs(p.ws);
    setSelectedRaw(p.sel.filter((id) => ids.has(id)));
    setFocus(p.focus);
    setTalkFile(p.talk);
  }, []);
  const back = useCallback(() => {
    const r = navBack(nav);
    setNav(r.nav);
    if (r.to) toPlace(r.to);
  }, [nav, toPlace]);
  const forward = useCallback(() => {
    const r = navForward(nav);
    setNav(r.nav);
    if (r.to) toPlace(r.to);
  }, [nav, toPlace]);
  // What Story shows selected is the global selection seen as a story: a
  // selected beat, and a chosen fact or moment.
  const storySel = useMemo<StorySel>(() => {
    const one = selected.length === 1 ? state?.entities.find((e) => e.id === selected[0]) : undefined;
    const beat = one?.components.includes("beat") ? one.id : undefined;
    const isFact = /^(flag|state|item):/.test(focus);
    return { beat, fact: isFact ? focus : undefined, moment: focus && !isFact ? focus : undefined };
  }, [selected, focus, state?.entities]);
  const setStorySel = useCallback((s: StorySel) => {
    setSelectedRaw(s.beat ? [s.beat] : []);
    setFocus(s.fact ?? s.moment ?? "");
  }, []);


  const showError = useCallback((text: string) => setToast({ text, error: true }), []);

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
  // The same count, current between renders: Revert reads it on click.
  const inflight = useRef(0);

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
        const first = st.entities.find((e) => e.components.includes("room"))?.id ?? st.entities[0]?.id;
        setSelectedIds(first ? [first] : []);
      })
      .catch((e) => setToast({ text: `Can't reach the editor server: ${e.message}`, error: true }));
  }, [commitState]);

  /** Queues an operation: they run one at a time, in order, so no edit is
   * dropped or applied to a stale copy of an entity. */
  const failures = useRef(0);
  const enqueue = useCallback(
    <T,>(op: () => Promise<T>): Promise<T | undefined> => {
      setPending((n) => n + 1);
      inflight.current++;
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
          inflight.current--;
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
          commitState(await api.restoreVersions(fwd ? s.after : s.before));
          break;
        case "dialogue":
          commitState(await api.updateDialogue(s.file, fwd ? s.after : s.before, true));
          // Entity selection stays as it was; show the file that changed.
          setTalkFile(s.file);
          return;
        case "create":
          if (fwd) {
            // Bring back the entity that was made, provenance and all,
            // rather than building a new one from the template.
            commitState(s.removed ? await api.restore(s.removed) : await api.create(s.req));
          } else {
            const res = await api.remove([s.id]);
            s.removed = res.removed;
            commitState(res.state);
          }
          break;
        case "move":
          commitState(await api.move(s.id, fwd ? s.to : s.from));
          break;
        case "delete":
          // Both directions are all or none, so a failure leaves the step
          // where it was and the world as it was.
          if (fwd) {
            const res = await api.remove(s.removed.map((r) => r.entity.id));
            s.removed = res.removed;
            commitState(res.state);
          } else {
            // Put back in reverse order, so each index is right again.
            commitState(await api.restore([...s.removed].reverse()));
          }
          break;
      }
      setSelectedIds((s.type === "create" || s.type === "delete") && fwd === (s.type === "delete") ? [] : touched(s));
    },
    [commitState],
  );

  /** Edits entities as one step: one row, or a batch across rows. */
  const changeMany = useCallback(
    (ids: string[], mutate: (e: Entity) => Entity) =>
      enqueue(async () => {
        const rows = stateRef.current?.entities ?? [];
        const before: Entity[] = [];
        const after: Entity[] = [];
        for (const id of ids) {
          const b = rows.find((e) => e.id === id)?.entity;
          if (!b) continue;
          const a = mutate(b);
          if (JSON.stringify(a) === JSON.stringify(b)) continue;
          before.push(b);
          after.push(a);
        }
        if (!after.length) return;
        const next = await api.update(after);
        commitState(next);
        // Record what the server kept, provenance stamps included, so undo
        // and redo put back exact versions.
        const kept = after.map((a) => next.entities.find((e) => e.id === a.id)?.entity ?? a);
        record({ type: "update", before, after: kept });
      }),
    [enqueue, commitState, record],
  );
  const change = useCallback((id: string, mutate: (e: Entity) => Entity) => changeMany([id], mutate), [changeMany]);
  /** Moves an entity to the place another holds in the world file, as one
   * undo step. Story uses it to reorder beats. */
  const move = useCallback(
    (id: string, to: string) =>
      enqueue(async () => {
        const list = stateRef.current?.entities ?? [];
        const from = list.findIndex((e) => e.id === id);
        const at = list.findIndex((e) => e.id === to);
        if (from < 0 || at < 0 || from === at) return;
        commitState(await api.move(id, at));
        record({ type: "move", id, from, to: at });
      }),
    [enqueue, commitState, record],
  );

  /** Edits a dialogue file as one step, from its newest working copy. */
  const changeDialogue = useCallback(
    (file: string, mutate: (d: Json) => Json) =>
      enqueue(async () => {
        const before = (await api.dialogue(file)).dialogue;
        const after = mutate(before);
        if (JSON.stringify(after) === JSON.stringify(before)) return;
        commitState(await api.updateDialogue(file, after));
        // Record what the server kept, provenance stamps included.
        record({ type: "dialogue", file, before, after: (await api.dialogue(file)).dialogue });
      }),
    [enqueue, commitState, record],
  );

  const newDialogue = (file: string, speaker: string) => {
    enqueue(async () => {
      commitState(await api.newDialogue(file));
      setTalkFile(file);
    });
    if (speaker) change(speaker, (e) => ({ ...e, speech: { ...((e.speech as object) ?? {}), dialogue: file } }));
  };

  const create = (req: NewEntityRequest) => {
    setCreating(false);
    enqueue(async () => {
      commitState(await api.create(req));
      record({ type: "create", id: req.id, req });
      setSelectedIds([req.id]);
      anchor.current = cursor.current = req.id;
      // Name it in place in the hierarchy; on the Map, the Inspector shows it.
      if (req.template !== "exit" && ws === "Data") setRenaming(req.id);
    });
  };

  const remove = useCallback(() => {
    const ids = selected;
    if (!ids.length) return;
    enqueue(async () => {
      const live = ids.filter((id) => stateRef.current?.entities.some((e) => e.id === id));
      if (!live.length) return;
      const res = await api.remove(live);
      commitState(res.state);
      const step: Step = { type: "delete", removed: res.removed };
      record(step);
      setToast({ text: `Deleted ${describe(step).replace(/^delete /, "")}.`, step });
      setSelectedIds([]);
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

  /** Starts Try once queued edits are in the working copy, so the game
   * plays them; not if one of them failed. A setup given as a function is
   * worked out from the world as it is then. */
  const startTry = useCallback(
    (from: TryFrom | ((s: State) => TryFrom | undefined)) => {
      const mark = failures.current;
      void enqueue(async () => {
        if (failures.current !== mark) return;
        const s = stateRef.current;
        const setup = typeof from === "function" ? (s ? from(s) : undefined) : from;
        if (!setup) return;
        setTryFrom(setup);
        setTryNonce((n) => n + 1);
        setWs("Playtest");
      });
    },
    [enqueue],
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
      const dirty = stateRef.current?.dirty;
      commitState(await api.save());
      setToast({ text: dirty ? "Saved." : "Nothing new to save." });
    });
  }, [enqueue, commitState]);

  // Revert drops every unsaved edit and the undo history with them, so it
  // asks first when there is anything to lose.
  const [confirmRevert, setConfirmRevert] = useState(false);
  const revert = () => {
    setConfirmRevert(false);
    enqueue(async () => {
      commitState(await api.revert());
      commitHistory(empty);
      setToast({ text: "Reloaded the world from disk. Unsaved edits were dropped." });
    });
  };

  const dirty = !!state?.dirty;
  const broken = useMemo(() => (state?.problem ? mentioned(state.problem, state) : []), [state]);
  const visible = useMemo(() => {
    if (!state) return [];
    const q = parseQuery(query);
    const byId = new Map(state.entities.map((r) => [r.id, r]));
    return state.entities.filter((r) => matches(r, q, byId, broken));
  }, [state, query, broken]);

  const select = useCallback(
    (id: string, how: "only" | "toggle" | "range" = "only", order?: string[]) => {
      commitFocused();
      activeList.current = order ? "tree" : "table";
      if (how === "toggle") {
        setSelectedIds((s) => (s.includes(id) ? s.filter((x) => x !== id) : [...s, id]));
        anchor.current = id;
      } else if (how === "range" && anchor.current) {
        // A range runs in the order of the list clicked: table or tree.
        const ids = order ?? visible.map((r) => r.id);
        const a = ids.indexOf(anchor.current);
        const b = ids.indexOf(id);
        if (a < 0 || b < 0) setSelectedIds([id]);
        else setSelectedIds(ids.slice(Math.min(a, b), Math.max(a, b) + 1));
        cursor.current = id;
      } else {
        setSelectedIds([id]);
        anchor.current = id;
      }
      if (how !== "range") cursor.current = id;
    },
    [visible],
  );
  const showOne = useCallback((id: string) => {
    commitFocused();
    // A link to an entity the query hides clears the query.
    if (!visible.some((r) => r.id === id)) setQuery("");
    setSelectedIds([id]);
    anchor.current = cursor.current = id;
    setPanel("inspector");
  }, [visible]);

  /** Goes to an object from a link: an entity is selected where you are
   * (Story and Dialogue show entities in Data), a beat or a fact opens in
   * Story, a dialogue file in Dialogue. */
  const go = useCallback(
    (ref: string) => {
      const s = stateRef.current;
      if (!s) return;
      const rows = new Map(s.entities.map((e) => [e.id, e]));
      switch (refKind(ref, rows)) {
        case "file":
          setTalkFile(ref.slice(5));
          setWs("Dialogue");
          return;
        case "entity":
          if (rows.get(ref)!.components.includes("beat")) {
            setStorySel({ beat: ref });
            setWs("Story");
            return;
          }
          showOne(ref);
          if (ws === "Story" || ws === "Dialogue") setWs("Data");
          return;
        default:
          // A fact, or a moment of the fact index.
          setStorySel(/^(flag|state|item):/.test(ref) ? { fact: ref } : { moment: ref });
          setWs("Story");
      }
    },
    [showOne, ws, setStorySel],
  );

  /** Makes an object the one in hand without leaving the workspace: an
   * entity is selected, anything else (a fact, a dialogue file) is the
   * focus. */
  const pick = useCallback((ref: string) => {
    const s = stateRef.current;
    if (s?.entities.some((e) => e.id === ref)) showOne(ref);
    else {
      setSelectedRaw([]);
      setFocus(ref);
    }
  }, [showOne]);
  /** Follows the thread from an object, in Logic. */
  const follow = useCallback((ref: string) => {
    pick(ref);
    setLogicMode("thread");
    setWs("Logic");
  }, [pick]);

  /** Moves the selection up or down the rows of the list in use. */
  const step = useCallback(
    (delta: number, extend: boolean) => {
      commitFocused();
      const inTree = activeList.current === "tree" && treeOrder.current !== null;
      const ids = inTree ? treeOrder.current! : visible.map((r) => r.id);
      if (!ids.length) return;
      // Move from the keyboard cursor, not from whichever row was selected
      // last, so Shift+Up after Shift+Down shrinks the range again.
      const from = selected.includes(cursor.current) ? cursor.current : (selected.at(-1) ?? "");
      const at = ids.indexOf(from);
      const next = ids[Math.max(0, Math.min(ids.length - 1, at < 0 ? 0 : at + delta))];
      cursor.current = next;
      const a = ids.indexOf(anchor.current);
      if (extend && a >= 0) {
        const b = ids.indexOf(next);
        setSelectedIds(ids.slice(Math.min(a, b), Math.max(a, b) + 1));
      } else {
        setSelectedIds([next]);
        anchor.current = next;
      }
      document.querySelector(`${inTree ? ".trow" : "tr"}[data-id="${CSS.escape(next)}"]`)?.scrollIntoView({ block: "nearest" });
    },
    [visible, selected],
  );

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // The new-entity dialog handles its own keys.
      // The new-entity dialog and the Revert question handle their own keys.
      if (creating || confirmRevert) return;
      const typing = e.target instanceof HTMLElement && e.target.closest("input,textarea,select");
      const mod = e.metaKey || e.ctrlKey;
      if (mod && e.key.toLowerCase() === "s") {
        e.preventDefault();
        save();
      } else if (typing) {
        return;
      } else if ((e.altKey && e.key === "ArrowLeft") || (e.metaKey && e.key === "[")) {
        e.preventDefault();
        back();
      } else if ((e.altKey && e.key === "ArrowRight") || (e.metaKey && e.key === "]")) {
        e.preventDefault();
        forward();
      } else if (mod && e.key.toLowerCase() === "z") {
        e.preventDefault();
        if (e.shiftKey) redo();
        else undo();
      } else if (mod && e.key.toLowerCase() === "y") {
        e.preventDefault();
        redo();
      } else if (ws === "Story") {
        // Story selects beats, not entities: entity shortcuts would act on
        // a selection that isn't on screen.
        return;
      } else if (e.key === "Delete" || e.key === "Backspace") {
        if (!e.repeat) remove();
      } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        step(e.key === "ArrowDown" ? 1 : -1, e.shiftKey);
      } else if (mod && e.key.toLowerCase() === "a" && ws === "Data") {
        e.preventDefault();
        setSelectedIds(visible.map((r) => r.id));
      } else if (e.key.toLowerCase() === "n" && !mod) {
        e.preventDefault();
        setCreating(true);
      } else if (e.key === "F2" && selected.length === 1) {
        // Rename in the hierarchy, as in Godot.
        e.preventDefault();
        setRenaming(selected[0]);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [save, undo, redo, remove, creating, confirmRevert, step, visible, ws, selected, back, forward]);

  // The mouse's own back and forward buttons.
  useEffect(() => {
    const onUp = (e: MouseEvent) => {
      if (e.button === 3) back();
      else if (e.button === 4) forward();
      else return;
      e.preventDefault();
    };
    window.addEventListener("mouseup", onUp);
    return () => window.removeEventListener("mouseup", onUp);
  }, [back, forward]);

  // Warn before leaving with unsaved edits, edits still on their way to the
  // server, or typing not yet committed from a field.
  const unsaved = useRef(false);
  unsaved.current = dirty || pending > 0;
  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (unsaved.current || drafts.size > 0) e.preventDefault();
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, []);

  const chosen = (state?.entities ?? []).filter((e) => selected.includes(e.id));
  const worldRow = state?.entities.find((e) => e.components.includes("world"));
  const worldName = (worldRow && label(worldRow)) || state?.world || "…";
  const row = chosen.length === 1 ? chosen[0] : undefined;
  const counts = useMemo(() => {
    const c: Record<string, number> = {};
    for (const e of state?.entities ?? []) c[e.template || "none"] = (c[e.template || "none"] ?? 0) + 1;
    return c;
  }, [state]);

  /** Places every unplaced room from its exits, as one undo step. */
  const arrange = () =>
    enqueue(async () => {
      const { plots } = await api.placement();
      const ids = Object.keys(plots);
      if (!ids.length) return setToast({ text: "Every room already has a place." });
      changeMany(ids, (e) => withPlot(e, plots[e.id]));
      setToast({ text: ids.length === 1 ? "Placed 1 room from its exits." : `Placed ${ids.length} rooms from their exits.` });
    });

  // The inspector beside the Data table and the Map.
  const inspectorArea = state && schema && (
    <div className="area insp">
      <div className="ahead">
        <div className="tabs" role="tablist">
          <button role="tab" aria-selected={panel === "inspector"} className={panel === "inspector" ? "on" : ""} onClick={() => setPanel("inspector")}><Icon name="sliders" />Inspector</button>
          <button role="tab" aria-selected={panel === "text"} className={panel === "text" ? "on" : ""} onClick={() => setPanel("text")}><Icon name="copy" />Textproto</button>
        </div>
        <span className="r">
          <button className="btn sm" onClick={() => setCreating(true)} title="New entity (N)"><Icon name="plus" />New</button>
          <button className="iconbtn" disabled={!chosen.length} title="Delete selected (Del)" onClick={remove}><Icon name="trash" /></button>
        </span>
      </div>
      <div className="abody">
        {panel === "text" ? (
          <TextView ids={chosen.map((c) => c.id)} revision={state.revision} />
        ) : row ? (
          <Inspector key={row.id} row={row} state={state} schema={schema} onChange={change} onSelect={showOne} onGo={go} onFollow={follow} />
        ) : chosen.length > 1 ? (
          <Batch rows={chosen} state={state} schema={schema} onChange={changeMany} onSelect={showOne} />
        ) : (
          <div className="empty">Select a row. Shift or Ctrl click selects several to edit at once.</div>
        )}
      </div>
    </div>
  );

  return (
    <div className="app">
      <header className="top">
        <h1 className="brand"><Icon name="hotel" />World editor <span className="world">{worldName}</span></h1>
        <nav className="ws" aria-label="Workspaces">
          {workspaces.map(([name, icon]) => (
            <button key={name} className={name === ws ? "on" : ""} aria-current={name === ws ? "page" : undefined} onClick={() => setWs(name)}>
              <Icon name={icon} />
              {name}
            </button>
          ))}
        </nav>
        <div className="grow" />
        <div className="navbtns" role="group" aria-label="History of places">
          <button className="iconbtn" disabled={!nav.back.length} onClick={back} title={nav.back.length ? `Back to ${placeWords(nav.back.at(-1)!, state)} (Alt+Left)` : "Nowhere to go back to"} aria-label="Back"><Icon name="back" /></button>
          <button className="iconbtn" disabled={!nav.fwd.length} onClick={forward} title={nav.fwd.length ? `Forward to ${placeWords(nav.fwd.at(-1)!, state)} (Alt+Right)` : "Nowhere to go forward to"} aria-label="Forward"><Icon name="forward" /></button>
        </div>
        <button className="btn try" disabled={!state || !!state.problem} onClick={() => {
          if (!state) return;
          // Worked out once queued edits are in, from the world as it is
          // then. In Story, from what Story shows selected, not the entity
          // selected elsewhere.
          const s = storySel;
          const id = row?.id;
          if (ws === "Story") {
            startTry((st) => {
              if (s.beat && !s.moment && !s.fact) {
                // Say what the setup can't arrange, as the beat's own button does.
                const p = playFrom(s.beat, readBeats(st.entities).all, st.facts);
                if (p.missing.length) setToast({ text: `The setup can't arrange ${p.missing.join("; ")}. Set it up by hand once the game starts.`, error: true });
                return p.from;
              }
              return s.moment ? tryMoment(s.moment, st.facts) : s.fact ? tryFact(s.fact, st.facts) : { room: "", facts: [], carry: [] };
            });
            return;
          }
          startTry((st) => (id ? tryEntity(id, st.facts, new Map(st.entities.map((e) => [e.id, e]))) : { room: "", facts: [], carry: [] }));
        }} title={state?.problem ? "The world doesn't load, so it can't be played" : ws === "Story" ? (storySel.moment || storySel.fact || storySel.beat ? "Play from what's selected in Story, with what it needs already set" : "Play from the start") : row ? `Play from ${label(row)}, with what it needs already set` : "Play from the start"}><Icon name="play" />Try from here</button>
        <button className="iconbtn" disabled={!history.done.length} onClick={() => undo()} title={history.done.length ? `Undo ${describe(history.done.at(-1)!)} (Ctrl+Z)` : "Nothing to undo"}><Icon name="undo" /></button>
        <button className="iconbtn" disabled={!history.undone.length} onClick={redo} title={history.undone.length ? `Redo ${describe(history.undone.at(-1)!)} (Ctrl+Shift+Z)` : "Nothing to redo"}><Icon name="redo" /></button>
        <button className="btn" onClick={() => (dirty || inflight.current > 0 || drafts.size > 0 ? setConfirmRevert(true) : revert())} title={dirty ? "Drop unsaved edits and read the files again" : "Read the files again, to pick up changes made outside the editor"}><Icon name="reload" />Revert</button>
        <button className="btn pri" disabled={!dirty || !!state?.problem} onClick={save} title={state?.problem ? "Fix the load error first" : dirty ? "Save (Ctrl+S)" : "No unsaved changes"}><Icon name="save" />Save</button>
        <button className="iconbtn" onClick={() => setSettingsOpen(true)} title="Settings" aria-label="Settings"><Icon name="gear" /></button>
      </header>
      {confirmRevert && <ConfirmRevert onRevert={revert} onCancel={() => setConfirmRevert(false)} />}
      {settingsOpen && <SettingsDialog onClose={() => setSettingsOpen(false)} onError={showError} />}

      {!state || !schema ? (
        <main className="main"><div className="empty">Loading the world…</div></main>
      ) : ws === "Story" ? (
        <main className="main" style={{ gridTemplateColumns: "230px 1fr 380px" }}>
          <StoryView state={state} schema={schema} onChange={change} onCreate={create} sel={storySel} onSel={setStorySel} onShow={go} onDialogue={(f) => go("file:" + f)} onTry={startTry} onMap={(f) => { setMapLens(f); setWs("Map"); }} onMove={move} onFollow={follow} />
        </main>
      ) : ws === "Data" ? (
        <main className="main" style={{ gridTemplateColumns: "230px 1fr 420px" }}>
          <Left state={state} schema={schema} query={query} broken={broken} selected={selected} onQuery={setQuery} onSelect={select} onChangeMany={changeMany} onNew={() => setCreating(true)} renaming={renaming} onRename={setRenaming} orderRef={treeOrder} />
          <Sheet state={state} schema={schema} rows={visible} query={query} selected={selected} broken={broken} onQuery={setQuery} onSelect={select} onChange={change} />
          {inspectorArea}
        </main>
      ) : ws === "Map" ? (
        <main className="main" style={{ gridTemplateColumns: "1fr 420px" }}>
          <MapView state={state} selected={selected} onSelect={(id, how) => select(id, how)} onClear={() => setSelectedIds([])} onChangeMany={changeMany} onArrange={arrange} onCreate={create} onError={(text) => setToast({ text, error: true })} lens={mapLens} onLens={setMapLens} />
          {inspectorArea}
        </main>
      ) : ws === "Logic" ? (
        <main className="main" style={{ gridTemplateColumns: "1fr 420px" }}>
          <LogicView state={state} schema={schema} selected={selected} onSelect={(id, how) => select(id, how)} onClear={() => setSelectedIds([])} onChange={change} mode={logicMode} onMode={setLogicMode} center={focus || (selected.length === 1 ? selected[0] : "")} onPick={pick} />
          {inspectorArea}
        </main>
      ) : ws === "Playtest" ? (
        <main className="main" style={{ gridTemplateColumns: "1fr 420px" }}>
          <PlaytestView state={state} onSelect={(id) => select(id)} onError={showError} onSettings={() => setSettingsOpen(true)} from={tryFrom} onFrom={setTryFrom} tryNonce={tryNonce} />
          {inspectorArea}
        </main>
      ) : ws === "Dialogue" ? (
        <main className="main" style={{ gridTemplateColumns: "240px 1fr 440px" }}>
          <DialogueView state={state} schema={schema} file={talkFile || state.dialogues[0] || ""} onFile={setTalkFile} onNew={newDialogue} onChange={changeDialogue} onShow={go} onGo={go} onFollow={follow} />
        </main>
      ) : (
        <main className="main"><Placeholder view={planned[ws]} /></main>
      )}

      <footer className="status">
        {state?.problem ? (
          <span className="bad" title={state.problem}>
            <Icon name="warn" />
            Doesn't load:&nbsp;
            {renderProblem(state.problem, broken, showOne)}
          </span>
        ) : (
          <span className="ok"><Icon name="check" />World loads</span>
        )}
        {!state?.problem && (state?.warnings.length ?? 0) > 0 && (
          <button className="warnbtn" onClick={() => setWs("Story")} title={state!.warnings.join("\n")}>
            <Icon name="warn" />
            {state!.warnings.length === 1 ? "1 story warning" : `${state!.warnings.length} story warnings`}
          </button>
        )}
        <span className="grow" />
        {pending > 0 && <span className="dirty">Working…</span>}
        {chosen.length > 1 && <span>{chosen.length} selected</span>}
        {state && <span>{state.entities.length} entities · {counts.room ?? 0} rooms · {counts.exit ?? 0} exits · {counts.item ?? 0} items · {counts.npc ?? 0} character{counts.npc === 1 ? "" : "s"}</span>}
        <span className={dirty ? "dirty" : ""}>{dirty ? "Unsaved changes" : "All saved"}</span>
      </footer>

      {creating && state && schema && <NewEntity state={state} schema={schema} selected={row} onCreate={create} onClose={() => setCreating(false)} />}
      {toast && (
        <div className={`toast ${toast.error ? "err" : ""}`} role={toast.error ? "alert" : "status"}>
          <span>{toast.text}</span>
          {toast.step && <button onClick={() => { const step = toast.step; setToast(undefined); undo(step); }}>Undo</button>}
          <button className="iconbtn" onClick={() => setToast(undefined)} title="Dismiss" aria-label="Dismiss"><Icon name="x" /></button>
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

function TextView({ ids, revision }: { ids: string[]; revision: number }) {
  const [text, setText] = useState("");
  const key = ids.join(" ");
  useEffect(() => {
    if (!key) {
      setText("");
      return;
    }
    let live = true;
    api.text(key.split(" ")).then((t) => live && setText(t), () => live && setText(""));
    return () => {
      live = false;
    };
  }, [key, revision]);
  if (!key) return <div className="empty">Select rows to see them in text format.</div>;
  return (
    <>
      <div className="muted" style={{ marginBottom: 8 }}>How Save will write these rows to world.textproto, unsaved edits included. Read-only.</div>
      <pre className="text">{text}</pre>
    </>
  );
}

/** Commits the focused field's typing before the inspector it belongs to
 * goes away: its draft commits on blur. */
function commitFocused() {
  const el = document.activeElement;
  if (el instanceof HTMLElement && el.closest("input,textarea,select")) el.blur();
}

/** Asks before Revert throws away unsaved edits, which Undo can't bring back. */
function ConfirmRevert({ onRevert, onCancel }: { onRevert: () => void; onCancel: () => void }) {
  const bg = useRef<HTMLDivElement>(null);
  const keep = useRef<HTMLButtonElement>(null);
  // A modal, as NewEntity: the rest of the page is inert while it is open,
  // and focus goes back to Revert when it closes.
  useEffect(() => {
    const before = document.activeElement;
    const others = [...(bg.current?.parentElement?.children ?? [])].filter((el): el is HTMLElement => el !== bg.current && el instanceof HTMLElement && !el.inert);
    for (const el of others) el.inert = true;
    keep.current?.focus();
    return () => {
      for (const el of others) el.inert = false;
      if (before instanceof HTMLElement && before.isConnected) before.focus();
    };
  }, []);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onCancel();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onCancel]);
  return (
    <div className="modal-bg" ref={bg} onMouseDown={onCancel}>
      <div className="modal" onMouseDown={(e) => e.stopPropagation()} role="alertdialog" aria-modal="true" aria-labelledby="revert-title" aria-describedby="revert-body">
        <h2 id="revert-title">Drop unsaved edits?</h2>
        <div className="body" id="revert-body">
          Revert reads the world from disk again. Your unsaved edits will be lost, and Undo can't bring them back.
        </div>
        <div className="foot">
          <button className="btn" ref={keep} onClick={onCancel}>Keep editing</button>
          <button className="btn danger" onClick={onRevert}><Icon name="reload" />Drop edits and revert</button>
        </div>
      </div>
    </div>
  );
}

/** A place in words, for the Back and Forward buttons. */
function placeWords(p: Place, state: State | undefined): string {
  const rows = new Map((state?.entities ?? []).map((e) => [e.id, e]));
  const what = p.focus ? refName(p.focus, rows) : p.sel.length === 1 ? refName(p.sel[0], rows) : p.sel.length ? `${p.sel.length} selected` : p.ws === "Dialogue" && p.talk ? refName("file:" + p.talk, rows) : "";
  return what ? `${what} in ${p.ws}` : p.ws;
}
