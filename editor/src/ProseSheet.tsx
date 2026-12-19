// The Inspector's sheet: an entity as a player meets it, in prose, with
// links to the entities it names. See sheetmodel.ts.
import { Icon } from "./icons";
import type { Run, Section } from "./sheetmodel";

/** onEdit opens the component a section comes from. */
export function ProseSheet({ sections, onSelect, onEdit }: { sections: Section[]; onSelect: (id: string) => void; onEdit: (component: string) => void }) {
  const runs = (rs: Run[]) => rs.map((r, i) => (typeof r === "string" ? <span key={i}>{r}</span> : <button key={i} className="lnk" onClick={() => onSelect(r.id)}>{r.text}</button>));
  return (
    <div className="prosesheet">
      {sections.map((s) => (
        <section key={s.title}>
          <h3 className="sec">{s.title}{s.edit && <span className="r"><button className="btn sm" onClick={() => onEdit(s.edit!)} title={`Edit this in the ${s.edit} component`}><Icon name="sliders" />Edit</button></span>}</h3>
          {s.blocks.map((b, i) => (
            <div key={i} className="pblock">
              {b.lead && <span className="plead">{b.lead}</span>}
              {b.note && <span className="pnote">{runs(b.note)}</span>}
              {b.prose && <p className="pprose">{b.prose}</p>}
              {b.aside && <span className="paside">{b.aside}</span>}
            </div>
          ))}
        </section>
      ))}
    </div>
  );
}
