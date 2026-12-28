import { type Entity, now, query, system, tell, wait } from "bellweather"
import { Changed, Description, Hidden, Joined, Opening, Player, Quit, ReportView, Started, Timer, Waiting, World } from "bellweather/components"

// A new player starts at the world's entry. A world system on Joined at
// World that returns stop replaces this one: a world's systems run first,
// and stop ends the signal for the entity it ran for, so it must be at
// World too.
system("join", { on: Joined, at: World }, (self, { by }) => {
  const w = self.world
  if (w.playerDescription != "") {
    by.attach(Description)
    by.description!.text = w.playerDescription.replaceAll("{name}", () => by.name)
  }
  // Once a game with a lobby has started, a latecomer joins the party
  // where the opening took it.
  const entry = w.phase != "LOBBY" && self.opening?.to != null ? self.opening.to : w.entry
  by.moveTo(entry)
  if (w.phase != "LOBBY" || self.opening == null) {
    tell(by, w.startText, { stream: "command" })
  }
  // A new player hasn't been anywhere, so they read the entry room's
  // firstEntry, else its entry, else its Description.
  tell(by, roomText(entry), { stream: "command", style: "room" })
  tell.here(by, `${by} ${w.joinText || "arrives."}`, { except: by })
})

// A game with an Opening waits in its lobby until started: the starter
// reads the start text, everyone reads the lines in turn, and then the
// party moves on together.
system("start", { on: Started, at: [World, Opening] }, async (self, { by }) => {
  const w = self.world
  if (w.phase != "LOBBY") {
    return
  }
  w.phase = "PLAYING"
  // The game can end while the opening waits; then it stops.
  const ended = () => self.world.phase == "FINISHED"
  w.startedMs = now()
  w.closed = !self.opening.lateJoin
  if (self.has(Timer)) {
    self.detach(Timer)
  }
  for (const e of self.opening.reveals) {
    if (e?.has(Hidden)) {
      e.detach(Hidden)
    }
  }
  if (by != null) {
    tell(by, w.startText, { stream: "command" })
  }
  for (const [i, line] of self.opening.lines.entries()) {
    if (i > 0) {
      await wait(self.opening.paceMs)
      if (ended()) {
        return
      }
    }
    for (const p of query(Player)) {
      tell(p, line, { stream: "world", style: "scenery" })
    }
  }
  if (self.opening.paceMs > 0 && self.opening.lines.length > 0) {
    await wait(self.opening.paceMs)
    if (ended()) {
      return
    }
  }
  // An opening without a to leaves everyone where they are.
  const to = self.opening.to
  if (to == null) {
    return
  }
  // Whoever walked there early read the room on arriving.
  for (const p of query(Player)) {
    if (p.holder != to) {
      const been = p.mapView?.visited.some(r => r.id == to.id) ?? false
      p.moveTo(to)
      tell(p, roomText(p.here, been), { stream: "world", style: "room" })
    }
  }
})

// While the party waits, a line about the wait now and then.
system("waiting", { on: Waiting, at: [World, Opening] }, (self) => {
  const lines = self.opening.waiting
  if (self.world.phase != "LOBBY" || lines.length == 0) {
    return
  }
  const line = lines[self.opening.nextWaiting % lines.length]
  self.opening.nextWaiting = (self.opening.nextWaiting + 1) % lines.length
  for (const p of query(Player)) {
    tell(p, line, { stream: "world", style: "scenery" })
  }
})

// Once the game is over, every player reads the final report.
system("game over", {
  on: Changed, at: World,
  where: (self, e) => e.component == "World" && e.field == "phase" && self.world.phase == "FINISHED",
}, () => {
  for (const p of query(Player)) {
    if (!p.has(ReportView)) {
      p.attach(ReportView)
    }
  }
})

// A player who leaves is gone for good. The game can't go on without its
// host, so their leaving ends it for everyone.
system("leave", { on: Quit, at: World }, (self, { by }) => {
  tell.here(by, `${by} has left the game.`, { except: by })
  const w = self.world
  if (by?.player?.host && w.phase != "FINISHED") {
    w.phase = "FINISHED"
    w.won = false
    w.outcome = "Game over"
    w.ending = `${by} left, so the game is over.`
  }
})

// A room's firstEntry, unless the player has been there, else its entry,
// else its Description.
function roomText(room: Entity | null, been = false): string {
  return (!been && room?.room?.firstEntry) || room?.room?.entry || room?.description?.text || ""
}
