import { type Entity, system, tell } from "bellweather"
import { Hidden, Inventory, TakeInventory } from "bellweather/components"

// Hidden things aren't listed.
system("inventory", { on: TakeInventory, at: Inventory }, (self, { by }) => {
  const carried = listOf(self.inventory.contents)
  tell(by, carried == "" ? "You are carrying nothing." : `You are carrying ${carried}.`)
})

// "a, b and c"
function listOf(things: readonly (Entity | null)[]): string {
  const names = things.filter(t => t != null && !t.has(Hidden)).map(t => t!.name).filter(n => n != "")
  if (names.length < 2) {
    return names.join("")
  }
  return `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`
}
