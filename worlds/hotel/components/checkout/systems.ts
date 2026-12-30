import { system, tell } from "bellweather"
import { Checkout, StateChanged } from "bellweather/components"

// Once a guest's state turns to leaving, they say goodbye and go: the
// guest is moved nowhere, so a Test with nowhere can see they have gone.
system("checkout", { on: StateChanged, at: Checkout }, (self, e) => {
  if (e.to != (self.checkout.state || "leaving")) {
    return
  }
  tell.here(self, self.checkout.farewell)
  self.moveTo(null)
})
