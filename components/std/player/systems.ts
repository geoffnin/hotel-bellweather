import { type Entity, system, tell } from "bellweather"
import { Player, Say, Shout } from "bellweather/components"

system("say", { on: Say, at: Player }, (self, { text }) => {
  spoken(self, `"${text}"`, "says")
})

// A shout carries two rooms.
system("shout", { on: Shout, at: Player }, (self, { text }) => {
  spoken(self, `"${text}"`, "shouts", 2)
})

// spoken tells a player's words to those who hear them, in the speaker's
// own voice: the style speaker.<seat>, so the client can give each player
// a colour, with their name in speaker.<seat>.name. The speaker hears no
// echo: the line they typed already shows what they said.
function spoken(self: Entity, words: string, they: string, within = 0) {
  const voice = `speaker.${self.getComponent(Player)?.seat ?? 0}`
  const line = [{ text: `${self}`, style: `${voice}.name` }, { text: ` ${they}, ${words}` }]
  if (within > 0) {
    tell.heard(self, within, line, { except: self, style: voice })
  } else {
    tell.here(self, line, { except: self, style: voice })
  }
}
