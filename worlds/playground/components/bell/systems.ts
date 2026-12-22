import { stop, system, tell } from "bellweather"
import { Bell, Description, Look, Ring } from "bellweather/components"

system("ring", { on: Ring, at: Bell }, (self, { by }) => {
  self.bell.rings++
  tell(by, "You strike the bell. Ding.", { style: "chime.near" })
  tell.heard(self, 2, `Ding. The desk bell rings in ${self.holder}.`, { except: by, style: "chime" })
})

// Looking at the bell says how often it has rung.
system("look-bell", { on: Look, at: [Bell, Description] }, (self, { by }) => {
  const n = self.bell.rings
  const told = n == 0 ? "Nobody has struck it today."
    : n == 1 ? "It has been struck once today."
    : `It has been struck ${n} times today.`
  tell(by, `${self.description.text} ${told}`)
  return stop
})
