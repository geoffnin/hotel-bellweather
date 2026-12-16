# Workflows: world behaviour as data

Status: proposal (2026-12-16). Data model only; no editor UI and no engine
code yet.

A workflow is a piece of world behaviour written in the world file instead
of in Go: the elevator answering a call, a door that locks at midnight, a
clerk who turns into something else. This doc proposes the smallest model
that can carry the elevator from PR 65, and answers four questions about
it: ticks, overwrites, conflict detection, and bytecode.

## What PR 65 left in data, and what hurts

PR 65 kept the engine free of elevator code. The engine knows docks, exits
into docks, `move_to`/`remove`, and `Action.later`. The elevator itself is
data: six button entities (B, G, 1 inside the car, three call buttons
outside) whose actions move the car.

The pain is in that data:

- **The same behaviour is written six times.** Each button repeats the
  `busy` guard, the `set: busy`, the `remove`, the four-second `later`, the
  `move_to`, the `clear: busy` and the arrival line. About 90 lines each.
- **The elevator's rules live on the buttons, not the elevator.** Nothing
  in the file says "the car takes four seconds and does one ride at a
  time". You learn it by reading all six buttons and noticing they agree.
- **`busy` is a hand-rolled lock.** Every writer of the car's location has
  to remember to check and set it. A seventh button that forgets is a bug
  the loader can't see.
- **Delays are fire-and-forget.** A `later` step can't check anything when
  it runs; if the world changed meanwhile, its change either lands anyway
  or errors and is dropped.

A workflow fixes all four by giving the car one place for its rules.

## The model

Three ideas, and everything else is existing parts.

1. **Events.** Something happened: a player used a thing, entered a room,
   the game started, a timer ran out, or another workflow sent a message.
   An event has a name, a source entity, an actor (the player, if any) and
   a few string arguments.
2. **A workflow is a component on the entity whose state it owns.** The
   elevator's workflow lives on the `elevator` entity. It reacts to events
   with handlers: *on this event, if these conditions hold, do these
   steps*.
3. **Steps** are the four live-state ops the engine already has (set and
   clear state, move, remove), plus `say` (text to a room or the actor),
   `send` (an event to another entity) and `wait` (pause this handler).

Conditions are the existing `Condition` message. Reads are free: any
workflow, description addition or exit can read any entity's state.
Writes are owned (see question 2).

Why a component and not a separate list of workflow objects: putting it on
an entity gives the workflow a `self`, a home for its state, a place in the
editor's hierarchy, and prototype inheritance for free (a second elevator
is an entity `based_on` the first). It is still its own kind of thing in
the schema; it just has an address.

## The four questions

### 1. Is a ticks system needed, or are events enough?

**Events plus timers. No per-tick update.**

A tick system runs every workflow every N milliseconds and asks "anything
to do?". That costs work when nothing happens, makes behaviour depend on
the tick rate, and invites polling ("every tick, if the car has arrived…").
Everything we have is better said as "when X happens" or "N ms from now":

- The ride is `wait 4000 ms`, then arrive.
- A midnight event is a game-time timer: `on { at_ms: … }`.
- A clock chime is a repeating timer: `on { every_ms: 300000 }`.

The engine already has the machinery: `State.pending` is a time-sorted
queue that `Advance` drains, and game time already pauses with the party.
A timer is one more entry in that queue that, when due, delivers an event.
`Action.later` becomes a special case and can be removed once the hotel is
moved over.

If we ever want continuous behaviour (a fire spreading room by room), it is
a handler that does its step and then waits, in a loop. Still a timer, not
a tick.

### 2. How do two workflows that write the same component avoid overwriting each other?

**Each entity's state has one writer: its own workflows. Everyone else
sends it a message.**

This is the actor model, and it fits what we already have. A game runs in
one goroutine (`Session` takes one operation at a time, on a clone it
commits only on success), so there are no data races. The overwrites we
can get are *logical*: two handlers interleave across a `wait`, each acting
on what it read before the other ran. Three rules close that off:

- **Single writer.** A workflow's steps can change only its own entity:
  its state keys and its location. To change something else, it `send`s
  that entity an event, and that entity's workflow decides. The buttons
  stop moving the car; they send `call` to it.
- **Atomic segments.** Each run of steps up to a `wait` (or the end)
  happens as one change, inside the command or timer that caused it.
  Nothing else runs in between.
- **One run at a time per workflow, with a stated policy for what arrives
  meanwhile.** A handler that waits is still *running*. An event for that
  workflow while it runs is handled by its `overlap` policy:
  - `DROP`: ignore it (today's `busy` flag; the button says nothing
    happens).
  - `QUEUE`: run it after the current run ends (a real elevator: calls
    line up).
  - `RESTART`: cancel the current run at its wait and start over.

  The `busy` flag and every guard on it disappear. The policy is on the
  workflow, so a seventh button can't forget it.

Engine systems also write state: players carry items, so an item's
location changes without its workflow knowing. For those few fields
(location of a Portable thing, mostly) the workflow is told by an event
(`taken`, `dropped`) and must not assume the value is still what it was
before a `wait`. Steps after a wait can carry their own `if`, and that is
how they re-check.

### 3. How do we detect that two workflows can conflict?

**At load time, from declared write sets. Plus a cause on every change at
run time.**

Because a workflow's steps name exactly what they write, the loader can
compute each workflow's write set without running anything: the state keys
it sets or clears and whether it moves itself. It then rejects:

- a step that writes another entity (single-writer rule),
- two workflows on the same entity that write the same key or both move
  the entity (merge them, or split the key),
- a `send` to an entity with no handler for that event (a typo, today
  silently dropped),
- a workflow that moves a Portable entity across a `wait` with no `if`
  after it (the engine also writes that location).

It warns on cycles in the send graph (A sends to B, B sends back to A on
the same event), which can loop forever; the engine also caps sends per
command at run time.

At run time every applied change records its cause (workflow, handler,
event, actor). That is the trace the editor's playtest view will show
later, and it makes "who moved the car?" a lookup rather than a hunt.

### 4. Bytecode for a Go VM, or an interpreter over the config?

**An interpreter over the loaded config. No bytecode.**

The loader already turns textproto into checked Go structs (`Condition`,
`Change`, `Later`). A workflow is a list of handlers, each a list of steps.
Running one is a loop over steps with a program counter. A paused run is a
small value: workflow, handler, step index, the event's arguments, and when
it resumes. That value lives in `State`, so `Clone` copies it and a game
can be replayed from a seed and its commands.

A bytecode VM would buy speed we don't need (four players, events at
typing speed, a handful of steps per event) and cost a compiler, an
instruction set, and a debugger that maps instructions back to the config.
The step list already *is* the instruction list. Revisit only if a
profile ever shows the interpreter matters, and even then a cached,
pre-resolved form of the same structs comes before a VM.

The same reasoning says: no expression language yet. Conditions stay
declarative, arguments are strings substituted by name (`$dock`), and
numbers (counters, health) wait until a world needs them.

## Schema sketch

New messages in `proto/bellweather/world/v2/world.proto`. Field numbers are
illustrative.

```proto
// Workflow is behaviour owned by its entity. Its handlers react to events,
// read anything, and change only this entity; to change another entity
// they send it an event.
message Workflow {
  // What happens to an event that arrives while a handler is waiting.
  Overlap overlap = 1;
  repeated Handler handlers = 2;
}

enum Overlap {
  OVERLAP_UNSPECIFIED = 0; // same as DROP
  OVERLAP_DROP = 1;
  OVERLAP_QUEUE = 2;
  OVERLAP_RESTART = 3;
}

message Handler {
  // The event that starts this handler: a name sent to this entity, an
  // engine event (`used`, `entered`, `taken`, `started`), or a timer.
  string event = 1;
  int64 at_ms = 2;    // game time, for a one-off timer
  int64 every_ms = 3; // repeat interval, for a recurring timer
  // All must hold when the event arrives, or the handler doesn't run.
  repeated Condition conditions = 4;
  // Said to the actor when the conditions fail. Empty says nothing.
  Text blocked = 5;
  repeated Step steps = 6;
}

message Step {
  // Only when these hold at this step; otherwise the step is skipped.
  repeated Condition conditions = 1;
  oneof op {
    string set = 2;        // a state key on this entity
    string clear = 3;
    string move_to = 4;    // a room, container or dock; `$name` for an argument
    bool remove = 5;       // offstage, or travelling for a docked room
    Effect say = 6;        // room may be `$self`, or empty for the actor
    Send send = 7;
    int32 wait_ms = 8;     // pause; the next steps run later
  }
}

message Send {
  string to = 1 [(ref) = "workflow"];
  string event = 2;
  map<string, string> args = 3;
}
```

On `Condition`: `string running = 5;`, true while that entity's workflow
has a handler waiting. On `Entity`: `Workflow workflow = 41;`. On `Action`: `Send send = 18;`, so
a usable thing can raise an event after its own result text.

## The elevator, rewritten

The car owns its rules:

```textproto
entities: {
  id: "elevator"
  name: { value: "Service elevator" }
  room: {}
  location: { in: "shaft-b" }
  workflow: {
    overlap: OVERLAP_DROP
    handlers: {
      event: "call"
      # Already there: nothing to do.
      conditions: { entity: "elevator" in: "$dock" unset: true }
      steps: { say: { room: "$self" text: { value: "The grille rattles shut, and the car starts to move." } } }
      steps: { remove: true }
      steps: { wait_ms: 4000 }
      steps: { move_to: "$dock" }
      steps: { say: { room: "$self" text: { value: "The car hums through the dark and settles with a bump. A bell chimes, and the grille folds open." } } }
    }
  }
}
```

Each button shrinks to its own words and a message:

```textproto
entities: {
  id: "button"
  name: { value: "elevator button" }
  location: { in: "hallway" }
  usable: {
    actions: {
      verb: VERB_USE
      result: { value: "You press the call button. Somewhere in the shaft, chains clatter." }
      observation: { value: "calls the elevator." }
      send: { to: "elevator" event: "call" args: { key: "dock" value: "shaft-g" } }
    }
  }
}
```

The B button keeps its own `panel powered` condition, because that is the
button's rule, not the car's. The `busy` state, its six guards and its six
clears go away; so do six copies of the ride. Swapping `OVERLAP_DROP` for
`OVERLAP_QUEUE` would make the car take calls in turn, with no other
change.

One thing gets worse and needs a choice: today a press during a ride says
"The button clicks, but nothing changes." With `DROP`, the button no longer
knows the car is busy. Either the button reads `running: "elevator"` in a
condition (a read, so allowed), or a dropped event can carry a reply to the
actor. The first is simpler and is what this proposal assumes.

## What stays in Go

Docks, exits into docks, map drawing, movement, carrying, looking,
dialogue matching and the game clock stay engine systems. Workflows sit on
top: they decide *when* the car moves, and the engine decides what a moved
car means. A built-in system can move to a workflow later, one at a time,
when a world needs to change it.

## Build order

1. Engine: events from `used` and `send`, the `Workflow` component,
   interpreter with `set`/`clear`/`move_to`/`remove`/`say`/`send`/`wait`,
   paused runs in `State`, `DROP` only. Loader write-set checks.
2. Move the hotel elevator over; remove `busy`. `TestHotelElevatorDocksAtEachFloor`
   must pass unchanged.
3. `QUEUE` and `RESTART`, timers (`at_ms`, `every_ms`), engine events
   (`entered`, `taken`, `started`), change causes in the trace.
4. Remove `Action.later` once nothing uses it.

Editor support comes after the model has carried two or three real
behaviours.
