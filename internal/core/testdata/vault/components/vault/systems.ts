import { type Entity, query, raise, stop, system, tell, unpack, wait } from "bellweather"
import {
  CloseDoor, Description, Go, LockDoor, OpenDoor, Player, StateChanged, StateMachine, Through, Transition,
  UnlockDoor, VaultDoor,
} from "bellweather/components"

// The door's machines: the one with no name is open and closed, "lock" is
// locked and unlocked.
function state(door: Entity, machine = ""): string {
  return door.get(StateMachine, machine)?.current ?? ""
}

// The verbs ask for a transition. Whether it happens is up to the guards
// below and std's "transition", which raises StateChanged if it does.
system("open", { on: OpenDoor, at: VaultDoor }, (self, { by }) => {
  if (state(self) == "open") return tell(by, `${self} is already open.`)
  raise(Transition, self, { trigger: "open" })
})

system("close", { on: CloseDoor, at: VaultDoor }, (self, { by }) => {
  if (state(self) == "closed") return tell(by, `${self} is already shut.`)
  raise(Transition, self, { trigger: "close" })
})

system("unlock", { on: UnlockDoor, at: VaultDoor }, (self, { by }) => {
  if (state(self, "lock") == "unlocked") return tell(by, `${self} isn't locked.`)
  raise(Transition, self, { machine: "lock", trigger: "unlock" })
})

system("lock", { on: LockDoor, at: VaultDoor }, (self, { by }) => {
  if (state(self, "lock") == "locked") return tell(by, `${self} is already locked.`)
  raise(Transition, self, { machine: "lock", trigger: "lock" })
})

// Guards: chain systems ahead of std's "transition" (chains.textproto).
// Each hands the transition on with next(), or refuses it by not.
system("key fits", { on: Transition, at: VaultDoor }, (self, e, next) => {
  const key = self.vaultDoor.key
  if (e.machine == "lock" && key != null && !key.isIn(e.by)) {
    return tell(e.by, "You have nothing that fits the lock.")
  }
  next()
})

system("door and lock", { on: Transition, at: VaultDoor }, (self, e, next) => {
  if (e.machine == "" && e.trigger == "open" && state(self, "lock") == "locked") {
    return tell(e.by, `${self} is locked.`)
  }
  if (e.machine == "lock" && state(self) == "open") {
    return tell(e.by, `Shut ${self} first.`)
  }
  if (e.trigger == "lock" && shutIn(self)) {
    return tell(e.by, "Someone is still in the vault.")
  }
  next()
})

// Whether a player is where an exit that pushes the door open leaves
// from, so locking it would shut them in.
function shutIn(door: Entity): boolean {
  return query(Through).some(x => x.through.door?.id == door.id && x.through.pushesOpen &&
    (x.holder?.contents.some(p => p.has(Player)) ?? false))
}

// What a change looks like to the player who made it and to the room.
const news: Record<string, [string, string]> = {
  open: ["You haul the iron door open.", "The iron door grinds open."],
  close: ["You push the iron door shut.", "The iron door thuds shut."],
  swing: ["The iron door swings shut under its own weight.", "The iron door swings shut under its own weight."],
  unlock: ["The brass key turns, and the lock clanks open.", "A lock clanks open."],
  lock: ["The brass key turns, and the lock shoots home.", "A lock shoots home."],
}

system("news", { on: StateChanged, at: VaultDoor }, (self, e) => {
  const [mine, theirs] = news[e.trigger] ?? ["", ""]
  // Both sides of the door hear it swing.
  if (e.trigger == "swing") return tell.heard(self, 1, theirs, { stream: "world" })
  tell(e.by, mine)
  tell.here(self, theirs, { except: e.by })
})

// The door reads the Description each of its machines' states carries:
// "The iron door stands open. Its lock hangs open."
system("describe", { on: StateChanged, at: [VaultDoor, Description] }, self => {
  const parts = self.namesOf(StateMachine).map(name => {
    const m = self.get(StateMachine, name)
    const s = m?.states.find(s => s.name == m.current)
    return unpack(s?.data, Description)?.text ?? ""
  })
  self.description.text = parts.filter(p => p != "").join(" ")
})

// Timing lives here, not in the machine: a while after the door opens it
// swings shut, unless someone shut it first.
system("swing shut", { on: StateChanged, at: VaultDoor }, async (self, e) => {
  const after = self.vaultDoor.swingShutMs
  if (e.machine != "" || e.to != "open" || after <= 0) return
  await wait(after)
  if (state(self) == "open") raise(Transition, self, { trigger: "swing" })
})

// An exit through the door goes only while it is open. From the inside,
// going pushes a shut, unlocked door open, so nobody is shut in when it
// swings shut.
system("through the door", { on: Go, at: Through }, (self, { by }) => {
  const door = self.through.door
  if (door == null || state(door) == "open") return
  if (self.through.pushesOpen && state(door, "lock") == "unlocked") {
    raise(Transition, door, { trigger: "open" })
  } else {
    tell(by, `${door} is shut.`)
  }
  return stop
})
