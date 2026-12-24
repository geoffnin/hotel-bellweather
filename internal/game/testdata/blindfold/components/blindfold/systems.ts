import { system, tell } from "bellweather"
import { Blindfold, RoomView, Unwear, Wear } from "bellweather/components"

system("wear", { on: Wear, at: Blindfold }, (self, { by }) => {
  by.detach(RoomView)
  tell(by, "Everything goes dark.")
})

system("unwear", { on: Unwear, at: Blindfold }, (self, { by }) => {
  by.attach(RoomView)
  tell(by, "You can see again.")
})
