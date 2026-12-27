import { entity, system, tell } from "bellweather"
import { Drops, Hoard, Kick, type loot_Drop } from "bellweather/components"

// With no dice yet, a kicked goblin drops its table's rarest row: the
// lowest weight. A row that names another table looks in that one.
function rarest(rows: readonly loot_Drop[]): string {
  for (;;) {
    const row = rows.reduce((a, b) => (b.weight < a.weight ? b : a))
    const next = entity(row.pick)?.table
    if (!next) return entity(row.pick)?.name ?? row.pick
    rows = next.rows as readonly loot_Drop[]
  }
}

system("kick", { on: Kick, at: Drops }, (self, { by }) => {
  const table = self.drops.from
  if (!table) return tell(by, `${self} has nothing.`)
  tell(by, `${self} drops ${rarest(table.rows)} (one of ${table.rows.length}).`)
})

system("search", { on: Kick, at: Hoard }, (self, { by }) => {
  tell(by, `In ${self} you find ${rarest(self.hoard.from?.rows ?? [])}.`)
})
