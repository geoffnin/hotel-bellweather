import { system, tell, wait } from "bellweather"
import { MusicBox, Wind } from "bellweather/components"

// The tune plays out over several seconds; winding it again while it
// plays does nothing.
system("wind", { on: Wind, at: MusicBox }, async (self, { by }) => {
  if (self.musicBox.playing) {
    tell(by, `${self} is still playing.`)
    return
  }
  self.musicBox.playing = true
  tell(by, `You turn the key in the base of ${self}.`)
  tell.here(by, `${by} winds ${self}.`, { except: by })
  await wait(1500)
  tell.here(self, "The music box picks out the opening bars of a waltz.", { style: "chime" })
  await wait(3000)
  tell.here(self, "Tiny dancers turn under the lid as the waltz climbs.", { style: "chime" })
  await wait(3000)
  tell.here(self, "The tune slows, catches on a note, and stops.", { style: "chime.distant" })
  self.musicBox.playing = false
})
