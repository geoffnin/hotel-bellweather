import { Icon } from "./icons";

export interface Planned {
  icon: string;
  title: string;
  summary: string;
  points: string[];
}

export const planned: Record<string, Planned> = {
};

export function Placeholder({ view }: { view: Planned }) {
  return (
    <div className="placeholder">
      <div className="card">
        <Icon name={view.icon} />
        <h1>{view.title} · coming later</h1>
        <p>{view.summary}</p>
        <ul>{view.points.map((p) => <li key={p}>{p}</li>)}</ul>
        <p className="muted">Entities are editable in the Data workspace today.</p>
      </div>
    </div>
  );
}
