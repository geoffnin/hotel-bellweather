import { type Entity, stop, system, tell } from "bellweather"
import { Keyhole, Lock, Locked, Unlock } from "bellweather/components"

// Its key, carried, unlocks or locks the door the exit shares with the
// exit back, so both sides change at once.
system("unlock", { on: Unlock, at: Keyhole }, (self, { by }) => {
  const door = self.exit?.door ?? null
  if (door == null) {
    tell(by, `${self} has no door to lock.`)
    return stop
  }
  if (!door.has(Locked)) {
    tell(by, `${door} isn't locked.`)
    return stop
  }
  if (!carries(by, self.keyhole.key)) {
    tell(by, `You have no key that fits ${door}.`)
    return stop
  }
  door.detach(Locked)
  tell(by, `You turn ${self.keyhole.key} in the lock. It clicks open.`)
  tell.here(by, `${by} unlocks ${door}.`, { except: by })
  tell.here(self.exit?.to ?? null, `A key turns in the lock of ${door}.`)
})

system("lock", { on: Lock, at: Keyhole }, (self, { by }) => {
  const door = self.exit?.door ?? null
  if (door == null) {
    tell(by, `${self} has no door to lock.`)
    return stop
  }
  if (door.has(Locked)) {
    tell(by, `${door} is already locked.`)
    return stop
  }
  if (!carries(by, self.keyhole.key)) {
    tell(by, `You have no key that fits ${door}.`)
    return stop
  }
  door.attach(Locked)
  tell(by, `You turn ${self.keyhole.key} and the bolt shoots home.`)
  tell.here(by, `${by} locks ${door}.`, { except: by })
  tell.here(self.exit?.to ?? null, `A key turns in the lock of ${door}.`)
})

function carries(person: Entity, key: Entity | null): boolean {
  return key != null && key.isIn(person)
}
