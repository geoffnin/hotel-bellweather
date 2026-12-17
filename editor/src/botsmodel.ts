// What the Playtest workspace's Bots tab shows of an LLM bot run.
import type { BotFeedLine, BotRow, BotRunFile } from "./api";

/** Adds new feed lines, dropping any already held, and keeps the newest max. */
export function mergeFeed(held: BotFeedLine[], more: BotFeedLine[], max = 2000): BotFeedLine[] {
  const last = held.at(-1)?.seq ?? -1;
  const out = held.concat(more.filter((l) => l.seq > last));
  return out.length > max ? out.slice(out.length - max) : out;
}

/** Dollars, with cents below a dollar shown to a tenth of a cent. */
export function money(usd: number): string {
  return usd < 1 ? `$${usd.toFixed(3)}` : `$${usd.toFixed(2)}`;
}

/** m:ss from milliseconds. */
export function clock(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** A bot's key, unique in a run: group and name. */
export function botKey(b: { group: number; name?: string; bot?: string }): string {
  return `${b.group}/${b.name ?? b.bot}`;
}

/** The kind of a feed line, for colour: a plan, a command, a refusal, a
 * note, an interruption, an error or the bot stopping. */
export function lineKind(line: string): "plan" | "typed" | "refused" | "note" | "interrupt" | "error" | "stopped" | "other" {
  if (line.startsWith("> ")) return line.endsWith(")") && line.includes(" (refused: ") ? "refused" : "typed";
  if (line.startsWith("turn ")) return /\[(confusing|broken|delightful|boring|other): /.test(line) ? "note" : "plan";
  if (line.startsWith("interrupted")) return "interrupt";
  if (line.startsWith("model error")) return "error";
  if (line.startsWith("stopped")) return "stopped";
  return "other";
}

/** Totals across bots. */
export function totals(bots: BotRow[]) {
  return bots.reduce(
    (t, b) => ({ turns: t.turns + b.turns, commands: t.commands + b.commands, notes: t.notes + b.notes, playing: t.playing + (b.stopped ? 0 : 1) }),
    { turns: 0, commands: 0, notes: 0, playing: 0 },
  );
}

/** The run file to offer first: "quick" if there is one, else the first that loads. */
export function defaultRun(runs: BotRunFile[]): string {
  return (runs.find((r) => r.name === "quick" && !r.problem) ?? runs.find((r) => !r.problem) ?? runs[0])?.file ?? "";
}
