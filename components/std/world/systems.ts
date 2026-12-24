import { system, tell } from "bellweather"
import { Joined, World } from "bellweather/components"

// A new player starts at the world's entry. A world system on Joined at
// World that returns stop replaces this one, for example to hold everyone
// in a lobby until the game starts: a world's systems run first, and stop
// ends the signal for the entity it ran for, so it must be at World too.
system("join", { on: Joined, at: World }, (self, { by }) => {
  const entry = self.world.entry
  by.moveTo(entry)
  tell(by, self.world.startText, { stream: "command" })
  // A new player hasn't been anywhere, so they read the entry room's
  // firstEntry, else its entry, else its Description.
  tell(by, entry?.room?.firstEntry || entry?.room?.entry || entry?.description?.text || "", { stream: "command", style: "room" })
  tell.here(by, `${by} arrives.`, { except: by })
})
