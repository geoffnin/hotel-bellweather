// The story facts an entity or a dialogue file touches, shown wherever it
// is edited, each a link to the fact in the Story workspace.
import { useMemo } from "react";
import type { State } from "./api";
import { Icon } from "./icons";
import { factName, factsOf, factsOfFile, parseFact, type FactUse } from "./factsmodel";

const roleWord: Record<FactUse["role"], string> = { sets: "Sets", clears: "Clears", reads: "Needs", reads_not: "Needs unset", text: "Text changes with" };

export function FactStrip({ state, entity, file, onFact, narrow }: { state: State; entity?: string; file?: string; onFact: (id: string) => void; narrow?: boolean }) {
  const rows = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state.entities]);
  const { uses, about } = useMemo(() => {
    if (file) return { uses: factsOfFile(file, state.facts), about: [] };
    return factsOf(entity ?? "", state.facts);
  }, [state.facts, entity, file]);
  const extra = about.filter((f) => !uses.some((u) => u.fact === f.id));
  if (!uses.length && !extra.length) return null;
  const facts = new Map(state.facts.facts.map((f) => [f.id, f]));
  const name = (id: string) => factName(facts.get(id) ?? parseFact(id), rows);
  const chip = (id: string, key: string) => (
    <button key={key} className="chip fact" onClick={() => onFact(id)} title="Show in Story">
      <Icon name={id.startsWith("item:") ? "item" : id.startsWith("flag:") ? "flag" : "fact"} />
      {name(id)}
    </button>
  );
  const roles = (["reads", "reads_not", "sets", "clears", "text"] as const).filter((r) => uses.some((u) => u.role === r));
  return (
    <div className={`factstrip ${narrow ? "narrow" : ""}`}>
      <div className="sec">Story facts</div>
      <div className="frows">
        {roles.map((r) => (
          <div key={r} className="frow">
            <span className="k">{roleWord[r]}</span>
            <span className="chips">{uses.filter((u) => u.role === r).map((u) => chip(u.fact, r + u.fact))}</span>
          </div>
        ))}
        {extra.length > 0 && (
          <div className="frow">
            <span className="k">About it</span>
            <span className="chips">{extra.map((f) => chip(f.id, "about" + f.id))}</span>
          </div>
        )}
      </div>
    </div>
  );
}
