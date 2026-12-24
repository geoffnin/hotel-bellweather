import { system, tell } from "bellweather"
import { Player, Say, Shout } from "bellweather/components"

system("say", { on: Say, at: Player }, (self, { text }) => {
  tell(self, `You say, "${text}"`)
  tell.here(self, `${self} says, "${text}"`, { except: self })
})

// A shout carries two rooms.
system("shout", { on: Shout, at: Player }, (self, { text }) => {
  tell(self, `You shout, "${text}"`)
  tell.heard(self, 2, `${self} shouts, "${text}"`, { except: self })
})
