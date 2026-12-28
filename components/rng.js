// The "bellweather/rng" module: random numbers from the game's own
// generator, so a game plays the same from its seed and its commands,
// and an operation that is rolled back takes its rolls back too. The
// engine calls this with next(), which returns a number in [0, 1).
// Types are in bellweather.d.ts.
(function (next) {
  "use strict"

  function random() {
    return next()
  }

  // A whole number from min to max, both included.
  function int(min, max) {
    min = Math.ceil(min)
    max = Math.floor(max)
    if (!(max >= min)) throw new Error(`int(${min}, ${max}): max is below min`)
    return min + Math.floor(next() * (max - min + 1))
  }

  function roll(sides) {
    return int(1, sides)
  }

  // Dice notation: "d20", "2d6", "3d8+2", "1d4-1".
  function dice(spec) {
    const m = /^\s*(\d*)\s*d\s*(\d+)\s*(?:([+-])\s*(\d+))?\s*$/i.exec(spec)
    if (!m) throw new Error(`dice(${JSON.stringify(spec)}): write it like "2d6" or "1d20+3"`)
    const count = m[1] === "" ? 1 : Number(m[1])
    const sides = Number(m[2])
    if (sides < 1) throw new Error(`dice(${JSON.stringify(spec)}): a die needs a side`)
    let total = 0
    for (let i = 0; i < count; i++) total += roll(sides)
    const mod = m[4] === undefined ? 0 : Number(m[4])
    return m[3] === "-" ? total - mod : total + mod
  }

  // True with probability p, from 0 (never) to 1 (always).
  function chance(p) {
    return next() < p
  }

  function pick(items) {
    return items.length === 0 ? undefined : items[Math.floor(next() * items.length)]
  }

  function shuffle(items) {
    const out = Array.from(items)
    for (let i = out.length - 1; i > 0; i--) {
      const j = Math.floor(next() * (i + 1))
      const t = out[i]
      out[i] = out[j]
      out[j] = t
    }
    return out
  }

  // n different items, in random order; all of them if there are fewer.
  function sample(items, n) {
    return shuffle(items).slice(0, Math.max(0, n))
  }

  // One item, each as likely as its weight: a field's name ("weight" by
  // default) or a function of the item. Weights that aren't positive
  // numbers count as 0. A Table's rows are its items.
  function rollTable(table, weight) {
    const items = table && table.rows
    if (!Array.isArray(items)) throw new Error("rollTable needs a table")
    const w =
      typeof weight === "function" ? weight :
      (item) => item[weight === undefined ? "weight" : weight]
    let total = 0
    const weights = items.map((item) => {
      const x = Number(w(item))
      const v = Number.isFinite(x) && x > 0 ? x : 0
      total += v
      return v
    })
    if (total === 0) return undefined
    let r = next() * total
    for (let i = 0; i < items.length; i++) {
      if (weights[i] === 0) continue
      r -= weights[i]
      if (r < 0) return items[i]
    }
    // Rounding can leave r a hair above 0: the last row with a weight.
    for (let i = items.length - 1; i >= 0; i--) if (weights[i] > 0) return items[i]
    return undefined
  }

  return { random, int, roll, dice, chance, pick, shuffle, sample, rollTable }
})
