// The story an entity or a dialogue file touches, shown wherever it is
// edited. A fact that reaches a beat is named as that beat and opens it;
// any other fact opens in the Story workspace.
import { useMemo } from "react";
import type { State } from "./api";
import { Icon } from "./icons";
import { factName, factsOf, factsOfFile, parseFact, type FactUse } from "./factsmodel";
import { beatLabel, beatOfFact, readBeats } from "./beatsmodel";

const roleWord: Record<FactUse["role"], string> = { sets: "Sets", clears: "Clears", reads: "Needs", reads_not: "Needs unset", text: "Text changes with" };
// The same roles for a fact that is a beat, in story time.
const beatWord: Record<FactUse["role"], string> = { sets: "Reaches", clears: "Undoes", reads: "After", reads_not: "Before", text: "Text changes at" };

/** onFact gets a fact id, or a beat's id for a fact that reaches it. */
export function FactStrip({ state, entity, file, onFact, narrow }: { state: State; entity?: string; file?: string; onFact: (id: string) => void; narrow?: boolean }) {
  const rows = useMemo(() => new Map(state.entities.map((r) => [r.id, r])), [state.entities]);
  const beats = useMemo(() => readBeats(state.entities).all, [state.entities]);
  const { uses, about } = useMemo(() => {
    if (file) return { uses: factsOfFile(file, state.facts), about: [] };
    return factsOf(entity ?? "", state.facts);
  }, [state.facts, entity, file]);
  const extra = about.filter((f) => !uses.some((u) => u.fact === f.id));
  if (!uses.length && !extra.length) return null;
  const facts = new Map(state.facts.facts.map((f) => [f.id, f]));
  const name = (id: string) => factName(facts.get(id) ?? parseFact(id), rows);
  const chip = (id: string, key: string) => {
    const b = beatOfFact(id, beats);
    if (b) {
      return (
        <button key={key} className="chip storybeat" onClick={() => onFact(b.id)} title={`Show the beat in Story (${name(id)})`}>
          <Icon name="timeline" />
          {beatLabel(b)}
        </button>
      );
    }
    return (
      <button key={key} className="chip fact" onClick={() => onFact(id)} title="Show in Story">
        <Icon name={id.startsWith("item:") ? "item" : id.startsWith("flag:") ? "flag" : "fact"} />
        {name(id)}
      </button>
    );
  };
  // Beats first, in story words, then the other facts each role touches.
  const groups = (["reads", "reads_not", "sets", "clears", "text"] as const).flatMap((r) => {
    const here = uses.filter((u) => u.role === r);
    const isBeat = (u: FactUse) => !!beatOfFact(u.fact, beats);
    return [
      { key: "b" + r, word: beatWord[r], uses: here.filter(isBeat) },
      { key: "f" + r, word: roleWord[r], uses: here.filter((u) => !isBeat(u)) },
    ].filter((g) => g.uses.length);
  });
  return (
    <div className={`factstrip ${narrow ? "narrow" : ""}`}>
      <div className="sec">Story</div>
      <div className="frows">
        {groups.map((g) => (
          <div key={g.key} className="frow">
            <span className="k">{g.word}</span>
            <span className="chips">{g.uses.map((u) => chip(u.fact, g.key + u.fact))}</span>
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
