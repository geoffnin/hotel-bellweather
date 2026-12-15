// Pure helpers for the Map workspace. The map is only a drawing: rooms and
// exits are the truth, and an exit may join any two rooms whatever their
// plots say. Nothing here checks directions against positions.
import type { Entity, EntityRow, State } from "./api";
import { get, label } from "./model";

/** One map: a floor, or a zone without floors. */
export interface MapDef {
  /** The floor's id, or the zone's when it has no floors. */
  id: string;
  zone: string;
  floor?: string;
  label: string;
}

export interface Cell {
  x: number;
  y: number;
}

/** Every map in the world: zones in table order, a zone's floors by their
 * order, then by table order. */
export function maps(state: State): MapDef[] {
  const rows = new Map(state.entities.map((r) => [r.id, r]));
  const out: MapDef[] = [];
  for (const z of state.entities.filter((r) => r.components.includes("zone"))) {
    const floors = state.entities
      .filter((r) => r.components.includes("floor") && get(r.entity, "location", "in") === z.id)
      .map((r, i) => ({ r, i, order: Number(get(r.entity, "floor", "order") ?? 0) }))
      .sort((a, b) => a.order - b.order || a.i - b.i);
    if (!floors.length) out.push({ id: z.id, zone: z.id, label: label(z, rows) });
    for (const { r } of floors) out.push({ id: r.id, zone: z.id, floor: r.id, label: `${label(z, rows)} · ${label(r, rows)}` });
  }
  return out;
}

/** The map a room is drawn on: its location (a floor or a zone). */
export function mapOf(row: EntityRow): string {
  return (get(row.entity, "location", "in") as string) ?? "";
}

/** A room's cell, or undefined while it is unplaced. */
export function plotOf(row: EntityRow | Entity): Cell | undefined {
  const entity = "entity" in row ? (row as EntityRow).entity : row;
  const p = get(entity, "plot") as { x?: number; y?: number } | undefined;
  if (!p) return undefined;
  return { x: Number(p.x ?? 0), y: Number(p.y ?? 0) };
}

/** Sets a room's cell, keeping its icons and colors. Zero is left out, as
 * protojson writes it. */
export function withPlot(e: Entity, c: Cell): Entity {
  const old = (get(e, "plot") as Record<string, unknown>) ?? {};
  const plot: Record<string, unknown> = { ...old };
  delete plot.x;
  delete plot.y;
  if (c.x) plot.x = c.x;
  if (c.y) plot.y = c.y;
  return { ...e, plot };
}

export const key = (c: Cell) => `${c.x},${c.y}`;

/** Exit drawn between two rooms, or a mark on a room for a way off the map. */
export interface Link {
  exit: EntityRow;
  from: string;
  to: string;
  direction: string;
  back: string;
  requires: string;
  sound: boolean;
}

export function links(state: State): Link[] {
  return state.entities
    .filter((r) => r.components.includes("exit"))
    .map((r) => ({
      exit: r,
      from: (get(r.entity, "exit", "from") as string) ?? "",
      to: (get(r.entity, "exit", "to") as string) ?? "",
      direction: (get(r.entity, "exit", "direction") as string) ?? "",
      back: (get(r.entity, "exit", "back") as string) ?? "",
      requires: (get(r.entity, "exit", "requires") as string) ?? "",
      sound: !!get(r.entity, "exit", "sound"),
    }))
    .filter((l) => l.from && l.to);
}

const short: Record<string, string> = {
  north: "N", south: "S", east: "E", west: "W", northeast: "NE", northwest: "NW", southeast: "SE", southwest: "SW", up: "↑", down: "↓",
};

/** The short label on an exit's line: `N ⇄ S`, or `N →` one way. */
export function chip(l: Pick<Link, "direction" | "back">): string {
  const s = (d: string) => short[d] ?? d;
  return l.back ? `${s(l.direction)} ⇄ ${s(l.back)}` : `${s(l.direction)} →`;
}

/** Whether two cells touch, sides or corners: their exit is a short line. */
export function adjacent(a: Cell, b: Cell): boolean {
  return Math.max(Math.abs(a.x - b.x), Math.abs(a.y - b.y)) === 1;
}

/** Where rooms land when moved by (dx, dy), or the first room in the way.
 * Rooms that move together never block each other. */
export function moveCells(state: State, map: string, ids: string[], dx: number, dy: number): { cells: Map<string, Cell>; blocked?: string } {
  const moving = new Set(ids);
  const taken = new Map<string, string>();
  for (const r of state.entities) {
    const p = plotOf(r);
    if (r.components.includes("room") && p && mapOf(r) === map && !moving.has(r.id)) taken.set(key(p), r.id);
  }
  const cells = new Map<string, Cell>();
  for (const id of ids) {
    const r = state.entities.find((e) => e.id === id);
    const p = r && plotOf(r);
    if (!p) continue;
    const c = { x: p.x + dx, y: p.y + dy };
    const other = taken.get(key(c));
    if (other) return { cells, blocked: other };
    cells.set(id, c);
  }
  return { cells };
}
