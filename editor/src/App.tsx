import { useCallback, useEffect, useMemo, useState } from "react";
import { api, type Entity, type World } from "./api";
import { Card } from "./Cards";
import { Inspector } from "./Inspector";
import { EnvContext } from "./kit";
import { usePackageCards } from "./packages";
import { Tree } from "./Tree";
import { comp, label, NAMES, PLACED, sameEntity, tree } from "./model";

const WORKSPACES = ["Entities", "Places", "Talk", "Behaviour", "Story"];

// The page's place is in its hash: #/entity/ID selects an entity, and
// #/card/ID/Type shows that one component's card alone, for working on a
// package's card.tsx.
function hashId(): string {
  const m = /^#\/(?:entity|card)\/([^/]+)/.exec(location.hash);
  return m ? decodeURIComponent(m[1]) : "";
}

function hashCard(): string {
  const m = /^#\/card\/[^/]+\/(.+)$/.exec(location.hash);
  return m ? decodeURIComponent(m[1]) : "";
}

export function App() {
  const [world, setWorld] = useState<World | null>(null);
  const [error, setError] = useState("");
  const [selected, setSelected] = useState(hashId());
  const [only, setOnly] = useState(hashCard());
  const [generic, setGeneric] = useState(false);
  const [draft, setDraft] = useState<Entity | null>(null);
  const [saving, setSaving] = useState(false);
  const [filter, setFilter] = useState("");
  const [showProblems, setShowProblems] = useState(false);
  const [making, setMaking] = useState<string | null>(null);

  const load = useCallback((w: World) => {
    setWorld(w);
    setError("");
  }, []);
  useEffect(() => {
    api.world().then(load, (e: Error) => setError(e.message));
  }, [load]);

  const saved = world?.entities.find((e) => e.id === selected) ?? null;
  const dirty = draft !== null && saved !== null && !sameEntity(draft, saved);
  useEffect(() => {
    setDraft(saved ? structuredClone(saved) : null);
    // Only a new selection or a fresh world resets the draft.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selected, world]);

  const open = useCallback(
    (id: string) => {
      if (dirty && !window.confirm(`${label(draft ?? undefined)} has changes you haven't saved. Leave them?`)) {
        return;
      }
      setSelected(id);
      history.replaceState(null, "", `#/entity/${encodeURIComponent(id)}`);
    },
    [dirty, draft],
  );
  useEffect(() => {
    const on = () => {
      setSelected(hashId());
      setOnly(hashCard());
    };
    addEventListener("hashchange", on);
    return () => removeEventListener("hashchange", on);
  }, []);

  const save = useCallback(async () => {
    if (!draft || !dirty) {
      return;
    }
    setSaving(true);
    try {
      load(await api.save(draft));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }, [draft, dirty, load]);
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key === "s") {
        e.preventDefault();
        void save();
      }
    };
    addEventListener("keydown", on);
    return () => removeEventListener("keydown", on);
  }, [save]);

  const t = useMemo(() => tree(world?.entities ?? []), [world]);
  const cards = usePackageCards(world?.cards ?? {});

  if (!world) {
    return <div className="boot">{error ? <p className="err">The editor's server isn't answering: {error}</p> : <p>Loading the world…</p>}</div>;
  }
  const holds = (e: Entity | null) =>
    e !== null && e.components.some((c) => c.type === "std.location.Location" || c.type === "std.inventory.Inventory");
  const create = async (id: string) => {
    const into = holds(saved) ? saved : null;
    const e: Entity = {
      id,
      components: [{ type: NAMES, value: { name: id.replace(/-/g, " ") } }, ...(into ? [{ type: PLACED, value: { in: into.id } }] : [])],
    };
    try {
      load(await api.create(e, selected));
      setMaking(null);
      open(id);
    } catch (err) {
      setError((err as Error).message);
    }
  };
  if (only !== "" && draft && world.schema) {
    const i = draft.components.findIndex((c) => c.type === only || c.type.endsWith("." + only));
    const c = draft.components[i];
    return (
      <div className="solo">
        <header className="solohead">
          <span className="dim">Card</span>
          <b>{c ? c.type : only}</b>
          <span className="dim">on</span>
          <a href={`#/entity/${encodeURIComponent(draft.id)}`}>{label(draft)}</a>
          <span className="grow" />
          <label className="dim">
            <input type="checkbox" checked={generic} onChange={(e) => setGeneric(e.target.checked)} /> generic fields
          </label>
          <button className="btn" disabled={!dirty || saving} onClick={() => setDraft(saved ? structuredClone(saved) : null)}>
            Revert
          </button>
          <button className="btn pri" disabled={!dirty || saving} onClick={() => void save()}>
            Save
          </button>
        </header>
        {error && <div className="errbar">{error}</div>}
        {c ? (
          <EnvContext.Provider value={{ schema: world.schema, entities: world.entities, entity: draft, open }}>
            <Card
              c={c}
              schema={world.schema}
              cards={cards}
              generic={generic}
              problems={world.problems.filter((p) => p.entity === draft.id).map((p) => p.text)}
              onChange={(v) => setDraft({ ...draft, components: draft.components.map((x, j) => (j === i ? { ...x, value: v } : x)) })}
            />
          </EnvContext.Provider>
        ) : (
          <p className="dim">{label(draft)} has no {only}.</p>
        )}
      </div>
    );
  }
  const worldName = comp(world.entities.find((e) => e.components.some((c) => c.type === "std.world.World")), NAMES)?.name;
  return (
    <div className="app">
      <header className="top">
        <div className="brand">
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path d="M6 16V11a6 6 0 0 1 12 0v5l1.5 2h-15z" />
            <path d="M10 20a2 2 0 0 0 4 0" />
          </svg>
          Bells editor <span className="world">{typeof worldName === "string" && worldName ? worldName : world.id}</span>
        </div>
        <nav className="ws" aria-label="Workspaces">
          {WORKSPACES.map((w) =>
            w === "Entities" ? (
              <a key={w} href="#" aria-current="page" className="on">
                {w}
              </a>
            ) : (
              <span key={w} className="soon" title="Not built yet">
                {w}
              </span>
            ),
          )}
        </nav>
        <span className="grow" />
        <label className="search">
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <circle cx="11" cy="11" r="7" />
            <path d="m20 20-3.5-3.5" />
          </svg>
          <input aria-label="Filter entities" placeholder="Filter: a name, or has:Speaker" value={filter} onChange={(e) => setFilter(e.target.value)} />
        </label>
        <button className={"btn" + (world.problems.length > 0 ? " warnbtn" : "")} aria-expanded={showProblems} onClick={() => setShowProblems(!showProblems)}>
          {world.problems.length === 0 ? "No problems" : `${world.problems.length} problem${world.problems.length === 1 ? "" : "s"}`}
        </button>
      </header>
      {error && (
        <div className="errbar" role="alert">
          {error}
          <button className="x" aria-label="Dismiss" onClick={() => setError("")}>
            ×
          </button>
        </div>
      )}
      {showProblems && (
        <div className="problems">
          {world.problems.length === 0 && <div className="dim">The world loads. {world.warnings.length > 0 && world.warnings.join(" ")}</div>}
          {world.problems.map((p, i) => (
            <div key={i}>
              {p.entity ? (
                <button className="link" onClick={() => open(p.entity!)}>
                  {p.entity}
                </button>
              ) : null}{" "}
              {p.text}
            </div>
          ))}
        </div>
      )}
      <div className="main">
        <section className="left" aria-label="Entities">
          <div className="lhead">
            <h1>Entities</h1>
            <span className="dim">nested by what they're Placed in</span>
            <span className="grow" />
            {making === null ? (
              <button className="btn pri" onClick={() => setMaking("")}>
                + Entity
              </button>
            ) : (
              <form
                className="newent"
                onSubmit={(e) => {
                  e.preventDefault();
                  if (making.trim() !== "") {
                    void create(making.trim());
                  }
                }}
              >
                <input
                  autoFocus
                  aria-label="New entity's id"
                  placeholder={holds(saved) ? `id, inside ${label(saved ?? undefined)}` : "id of the new entity"}
                  value={making}
                  onChange={(e) => setMaking(e.target.value.replace(/[^a-z0-9_-]/gi, "-").toLowerCase())}
                  onKeyDown={(e) => e.key === "Escape" && setMaking(null)}
                />
                <button className="btn pri" type="submit">
                  Make
                </button>
              </form>
            )}
          </div>
          <Tree tree={t} selected={selected} filter={filter} problems={world.problems} onSelect={open} />
        </section>
        {draft && world.schema ? (
          <Inspector
            draft={draft}
            dirty={dirty}
            saving={saving}
            problems={world.problems}
            schema={world.schema}
            entities={world.entities}
            cards={cards}
            open={open}
            onChange={setDraft}
            onSave={() => void save()}
            onRevert={() => setDraft(saved ? structuredClone(saved) : null)}
            onDelete={async () => {
              try {
                load(await api.remove(draft.id));
                setSelected("");
              } catch (e) {
                setError((e as Error).message);
              }
            }}
          />
        ) : (
          <section className="inspector empty">
            <p className="dim">Pick an entity to see its components.</p>
            <p className="dim mono">{world.file}</p>
          </section>
        )}
      </div>
    </div>
  );
}
