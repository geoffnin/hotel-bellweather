import { system, tell } from "bellweather"
import { Description, Look } from "bellweather/components"

system("look", { on: Look, at: Description }, (self, { by }) => {
  tell(by, self.description.text)
})
