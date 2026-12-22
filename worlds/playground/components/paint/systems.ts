import { system, tell } from "bellweather"
import { Entered, Location, Painted, Player, Sink, Wash, WetPaint } from "bellweather/components"

// A room observes who enters it: wet walls mark them.
system("paint", { on: Entered, at: WetPaint }, (self, { thing }) => {
  if (thing?.has(Player) && !thing.has(Painted)) {
    thing.attach(Painted)
    tell(thing, "The wet wall leaves a green stripe down your sleeve.")
    tell.here(self, `${thing} brushes the wet wall and comes away with a green stripe.`, { except: thing })
  }
})

// Every room shows who arrives striped.
system("stripe", { on: Entered, at: Location, after: ["arrive"] }, (self, { thing, via }) => {
  if (thing?.has(Painted) && via != null) {
    tell.here(self, `${thing} has a stripe of green paint down one sleeve.`, { except: thing })
  }
})

system("wash", { on: Wash, at: Sink }, (self, { by }) => {
  if (by.has(Painted)) {
    by.detach(Painted)
    tell(by, "The green paint lifts away under the cold tap.")
    tell.here(by, `${by} scrubs green paint off one sleeve at the sink.`, { except: by })
  } else {
    tell(by, "Cold water runs over your hands.")
    tell.here(by, `${by} rinses their hands at the sink.`, { except: by })
  }
})
