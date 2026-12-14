import { Icon } from "./icons";

export interface Planned {
  icon: string;
  title: string;
  summary: string;
  points: string[];
}

export const planned: Record<string, Planned> = {
  Map: {
    icon: "map",
    title: "Map",
    summary: "Rooms drawn as boxes and exits as lines, per zone and floor. Drawing a line between two rooms creates an exit entity.",
    points: ["Drag rooms to lay them out (positions saved as an editor-only component)", "Draw exits; edit direction and way back on the line", "Things shown inside their room; drag between rooms to move them"],
  },
  Logic: {
    icon: "graph",
    title: "Logic",
    summary: "Rules as a node graph: events in, conditions, effects out. Needs the State component and events to replace global flags first.",
    points: ["Event nodes from components (bell rung, clock chime)", "Rules with conditions and once/each-time", "Effects that set components, narrate or swap behaviour sets", "A timeline of beats with author-named lanes"],
  },
  Data: {
    icon: "table",
    title: "Data",
    summary: "The whole entity table as a spreadsheet: saved queries like has:Location -has:Room, one column per component field, batch edits across a selection.",
    points: ["Saved queries and by-component lists", "Edit a cell, or one field across many rows", "Live textproto for the selection"],
  },
  Dialogue: {
    icon: "speech",
    title: "Dialogue",
    summary: "Topics as shared entities, responses as rows inside each NPC's Speech, grouped by behaviour set.",
    points: ["Conversation grid: topics by behaviour set, gaps marked", "Topic view: phrasings, near misses, keywords and who answers", "Sentence tester using the real matcher", "Inbox of unmatched and wrong turns from play and bots"],
  },
  Playtest: {
    icon: "play",
    title: "Playtest",
    summary: "Start a game server on the world being edited and play it in a panel next to the editor, with the event log alongside.",
    points: ["Uses unsaved edits", "Jump from an event to the entity that caused it", "Bot runs and their reports"],
  },
};

export function Placeholder({ view }: { view: Planned }) {
  return (
    <div className="placeholder">
      <div className="card">
        <Icon name={view.icon} />
        <h1>{view.title} · coming later</h1>
        <p>{view.summary}</p>
        <ul>{view.points.map((p) => <li key={p}>{p}</li>)}</ul>
        <p className="muted">Entities are editable in the Layout workspace today.</p>
      </div>
    </div>
  );
}
