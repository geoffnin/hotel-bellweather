// The API that a component package's systems.ts is written against. The
// engine provides it at run time; tsc checks scripts against it and the
// declarations generated for each world's components and signals (see
// core.TypeScript), which fill in Components and bellweather/components.
//
//   import { system, tell, stop } from "bellweather"
//   import { Bell, Description, Ring } from "bellweather/components"
//
//   system("ring", { on: Ring, at: Bell }, (self, { by }) => {
//     self.bell.rings++
//     tell(by, "You strike the bell. Ding.")
//   })
//
// Scripts keep no state of their own: everything a game remembers is in
// components, which is what the editor shows. There is no Date and no
// Math.random. A system may be async and `await wait(ms)` on the game's
// clock.

declare module "bellweather" {
  /** Every component the world's packages define, by its key on an entity. */
  export interface Components {}
  export type Key = keyof Components

  /** A component, imported from bellweather/components. */
  export interface Component<K extends Key = Key> {
    readonly kind: "component"
    readonly name: string
    readonly key: K
  }

  /** A signal, imported from bellweather/components. A is its arguments. */
  export interface Signal<A = {}> {
    readonly kind: "signal"
    readonly name: string
    /** Only for typing: what the signal carries. */
    readonly __args?: A
  }

  interface EntityBase {
    readonly id: string
    /** Names.name, or the id when it has no name. Also what `${entity}` gives. */
    readonly name: string
    /** What it is placed in, or null when offstage. */
    readonly holder: Entity | null
    /** The room it is in: itself if it is a room, or the nearest holder that is. */
    readonly here: Entity | null
    /** What is placed in it, in the order it was put there. */
    readonly contents: Entity[]
    /** Whether it has a component of the type. */
    has(c: Component): boolean
    /**
     * Its component of the type, or undefined if it has none. It throws if
     * the entity has several: use getComponents. entity.<key> is the same.
     */
    getComponent<K extends Key>(c: Component<K>): Components[K] | undefined
    /**
     * All its components of the type, in the order they were added. An
     * entity can have several of a type, such as a door's two
     * StateMachines. Tell them apart by their fields, such as a name.
     */
    getComponents<K extends Key>(c: Component<K>): Components[K][]
    /** Attaches a component with its default values, if it has none of the type. */
    attach(c: Component): void
    /** Adds another component of the type, even if it has one, and returns it. */
    add<K extends Key>(c: Component<K>): Components[K]
    /** Detaches all its components of a type, or one component that all() or add() gave. */
    detach(c: Component | object): void
    /** Puts it in a holder, or offstage for null. via is the exit used. */
    moveTo(holder: Entity | null, via?: Entity | null): void
    /** Whether it is inside holder, directly or anywhere further in. */
    isIn(holder: Entity): boolean
    toString(): string
  }

  /** An entity. Its components are properties by key, present when it has them. */
  export type Entity = EntityBase & { readonly [K in Key]?: Components[K] }

  /** An entity that certainly has the components K. */
  export type With<K extends Key> = Entity & { readonly [P in K]: Components[P] }

  /**
   * A signal as a system receives it: the entity it is about, who caused
   * it, and its arguments. Each system gets its own copy.
   */
  export type Event<A> = Readonly<A> & { readonly from: Entity; readonly by: Entity }

  /**
   * Runs the rest of the entity's chain: the systems after this one on the
   * signal, which get it as it was raised. Call it at most once, and before
   * any await. To tell the systems after it something, write it on a
   * component, where they can read it.
   */
  export type Next = () => void

  /** Return stop from a system that doesn't take next to end the signal for this entity: no later system runs for it. */
  export const stop: unique symbol
  export type Stop = typeof stop

  type Components1<K extends Key> = Component<K> | readonly Component<K>[]

  interface Common<A, K extends Key> {
    on: Signal<A>
    /** Only the entities this returns true for. */
    where?: (self: With<K>, e: Event<A>) => boolean
  }

  /**
   * Registers a system: when the signal is raised, fn runs for the entities
   * it is for. With at, that is the signal's own entity, if it has the
   * components; with for, every entity that has them, in the order they
   * were made. Call it at the top of systems.ts, while the world loads.
   */
  export function system<A, K extends Key>(
    name: string,
    options: Common<A, K> & { at: Components1<K> },
    fn: SystemFn<A, K>,
  ): void
  export function system<A, K extends Key>(
    name: string,
    options: Common<A, K> & { for: Components1<K> },
    fn: SystemFn<A, K>,
  ): void

  /**
   * A system's function. The systems on a signal that run for one entity
   * form its chain: world packages' first, then the standard ones, each in
   * file order, except that chains.textproto, beside world.textproto,
   * puts the ones it lists in its order. A function that
   * takes only self and e passes the signal on when it returns, unless it
   * returns stop. One that also takes next passes it on only by calling
   * next, so it can do something first, afterwards, or both, or end the
   * chain by not calling it:
   *
   *   system("dark room", { on: Look, at: Dark }, (self, e, next) => {
   *     if (!dark(self, e.by)) return next()
   *     tell(e.by, "It is too dark to see.")
   *   })
   *
   * The engine tells the two apart by the function's length, so next must
   * be a plain third parameter: one with a default value, or a rest
   * parameter, isn't counted, and the system passes on as if it didn't take
   * next.
   *
   * A system that takes next must be in its signal's chain in
   * chains.textproto, or the world doesn't load: where it wraps the others
   * is the author's choice, written in one place.
   *
   * An async function can await wait(), but can't return stop or call next
   * after an await: by then the signal has moved on.
   */
  export type SystemFn<A, K extends Key> = (self: With<K>, e: Event<A>, next: Next) => void | Stop | Promise<void>

  /**
   * Pauses an async system for ms of game time: `await wait(3000)`. The
   * command that started it finishes meanwhile, and the game takes other
   * commands. It carries on only if self still has the system's
   * components; a paused game's clock, and so its waits, stand still.
   */
  export function wait(ms: number): Promise<void>

  export interface TellOptions {
    /** A style name the client draws, such as "chime" or "room". */
    style?: string
    /**
     * Which stream it goes to. By default, the command stream of the player
     * whose command started this, and everyone else's world stream.
     */
    stream?: "command" | "world"
  }

  export interface GroupOptions extends TellOptions {
    /** Players who aren't told. */
    except?: Entity | null | readonly (Entity | null)[]
  }

  /** A part of a line with a style of its own, such as a topic in dialogue. */
  export interface Run {
    text: string
    style?: string
  }

  /** A line: plain text, or runs joined into one line. */
  export type Text = string | readonly Run[]

  /** Tells one player a line, if `to` is a player. Lines start with a capital. */
  export const tell: {
    (to: Entity | null, text: Text, options?: TellOptions): void
    /** Tells the players in the same room as `at`. */
    here(at: Entity | null, text: Text, options?: GroupOptions): void
    /** Tells the players up to `within` rooms from `at`, through exits that aren't Hidden. */
    heard(at: Entity | null, within: number, text: Text, options?: GroupOptions): void
  }

  export interface PlayOptions {
    /** Loudness against the recording, in decibels: 0 as recorded, -6 about half as loud. */
    volumeDb?: number
    /** Plays it over and over until a cue with stop names it. */
    loop?: boolean
    /** Stops the sound, if it is playing, instead. */
    stop?: boolean
  }

  /**
   * Gives one player a sound to play, if `to` is a player: the client
   * plays it by name from its own library, such as "rain-roof". std/sound
   * plays sounds from data; call this for a sound a system decides on.
   */
  export function play(to: Entity | null, sound: string, options?: PlayOptions): void

  /** The component with this name, such as "Locked", or null: for component names kept in data. */
  export function component(name: string): Component | null

  /**
   * A component held as data in a field of google.protobuf.Any, such as a
   * state's data in a StateMachine: its fields, read as plain data, and its
   * type's name in "@type". unpack reads it as the component.
   */
  export interface Data {
    readonly "@type": string
  }

  /**
   * The first component of type c among data, read as that component
   * (entity fields as entities), or null:
   * `unpack(state.data, Description)?.text`.
   */
  export function unpack<K extends Key>(data: Data | readonly Data[] | null | undefined, c: Component<K>): Readonly<Components[K]> | null

  /** The entity with this id, or null. Entities in a field's message, such as a line's topic, are ids. */
  export function entity(id: string): Entity | null

  /** The game's clock: milliseconds of play, which stands still while it is paused. */
  export function now(): number

  /**
   * What a player's command can name: their room, what is placed in it,
   * what is inside holders there that can be seen into, and what they
   * carry, leaving out Hidden entities.
   */
  export function reach(player: Entity): Entity[]

  /** Whether a phrase is one of an entity's names: its name or an alias, with or without a leading article. */
  export function named(e: Entity, phrase: string): boolean

  /** The rooms a room's exits lead to, leaving out Hidden exits. */
  export function adjacentTo(room: Entity): Entity[]

  /** Raises a signal at an entity, caused by the same player as the signal being handled. */
  export function raise<A>(signal: Signal<A>, at: Entity, args?: Partial<A>): void

  /**
   * Every entity that has all the components, in the order they were made,
   * as an iterator: query(Speaker).filter(s => s.speaker.pa == pa).
   */
  export function query<K extends Key>(...components: Component<K>[]): IteratorObject<With<K>, undefined, unknown>
}

/**
 * Random numbers from the game's own generator. A game plays the same from
 * its seed (World.seed, or one drawn for each game) and its commands, and a
 * command that is rolled back takes its rolls back too. Call these only
 * inside a system.
 *
 *   import { chance, dice, rollTable } from "bellweather/rng"
 *
 *   const hit = dice("1d20+2") >= 12
 *   const drop = rollTable(self.drops.from!, "weight")
 */
declare module "bellweather/rng" {
  import type { Table } from "bellweather/components"

  /** A number from 0 up to, but not including, 1. */
  export function random(): number
  /** A whole number from min to max, both included. */
  export function int(min: number, max: number): number
  /** A die with this many sides: 1 to sides. */
  export function roll(sides: number): number
  /** The total of dice notation: "d20", "2d6", "3d8+2", "1d4-1". */
  export function dice(spec: string): number
  /** True with probability p, from 0 (never) to 1 (always). */
  export function chance(p: number): boolean
  /** One of the items, each as likely, or undefined if there are none. */
  export function pick<T>(items: readonly T[]): T | undefined
  /** The items in a random order, as a new array. */
  export function shuffle<T>(items: readonly T[]): T[]
  /** n different items in a random order; all of them if there are fewer. */
  export function sample<T>(items: readonly T[], n: number): T[]

  /** The names of T's number fields. */
  export type NumberField<T> = { [K in keyof T]-?: T[K] extends number | null | undefined ? K : never }[keyof T] & string

  /**
   * One row of a table, each as likely as its weight: the number in a
   * field of the row, by name ("weight" if none is given), or a function of
   * the row. Weights that aren't positive count as 0; undefined if every
   * weight is 0: rollTable(self.drops.from!, "chance").
   */
  export function rollTable<Row>(table: Table<Row>, weight?: NumberField<Row> | ((row: Row) => number)): Row | undefined
}
