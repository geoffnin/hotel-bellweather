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
    has(c: Component): boolean
    /** Attaches a component with its default values. */
    attach(c: Component): void
    detach(c: Component): void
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

  /** A signal as a system receives it: the entity it is about, who caused it, and its arguments. */
  export type Event<A> = Readonly<A> & { readonly from: Entity; readonly by: Entity }

  /** Return stop from a system to end the signal for this entity: no later system runs for it. */
  export const stop: unique symbol
  export type Stop = typeof stop

  type Components1<K extends Key> = Component<K> | readonly Component<K>[]

  interface Common<A, K extends Key> {
    on: Signal<A>
    /** Only the entities this returns true for. */
    where?: (self: With<K>, e: Event<A>) => boolean
    /** Systems on the same signal this one runs before or after, by name. */
    before?: string[]
    after?: string[]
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
   * A system's function. An async one can await wait(), but can't return
   * stop: by the time it returns, the signal has moved on.
   */
  export type SystemFn<A, K extends Key> =
    | ((self: With<K>, e: Event<A>) => void | Stop)
    | ((self: With<K>, e: Event<A>) => Promise<void>)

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

  /** Tells one player a line, if `to` is a player. Lines start with a capital. */
  export const tell: {
    (to: Entity | null, text: string, options?: TellOptions): void
    /** Tells the players in the same room as `at`. */
    here(at: Entity | null, text: string, options?: GroupOptions): void
    /** Tells the players up to `within` rooms from `at`, through exits that aren't Hidden. */
    heard(at: Entity | null, within: number, text: string, options?: GroupOptions): void
  }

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
