package core

import (
	"os"
	"strings"
	"testing"
)

// rngGame is the probe world with a seed and a script that uses
// bellweather/rng.
func rngGame(t *testing.T, seed, script string) *Game {
	t.Helper()
	w := probeWorld(`import { system, tell } from "bellweather"
import { Poke, Probe, Spin, type Table } from "bellweather/components"
import { chance, dice, int, pick, random, roll, rollTable, sample, shuffle } from "bellweather/rng"
` + script)
	if seed != "" {
		w[WorldFile].Data = []byte(strings.Replace(string(w[WorldFile].Data), "max_players: 4", "max_players: 4 seed: "+seed, 1))
	}
	c, _, err := Compile(os.DirFS(std), w)
	if err != nil {
		t.Fatal(err)
	}
	g, err := c.New((&logs{}).logger())
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// Each function stays in its range and keeps its promises, over many
// rolls; a failure tells the player what broke.
func TestRNGFunctions(t *testing.T) {
	g := rngGame(t, "7", `
system("poke", { on: Poke, at: Probe }, (_self, { by }) => {
  const fail = (what: string) => { throw new Error(what) }
  const seen = new Set<number>()
  for (let i = 0; i < 300; i++) {
    const r = random()
    if (r < 0 || r >= 1) fail("random " + r)
    const n = int(-2, 3)
    if (n < -2 || n > 3 || n !== Math.floor(n)) fail("int " + n)
    seen.add(n)
    const d = roll(6)
    if (d < 1 || d > 6) fail("roll " + d)
    const s = dice("2d6+1")
    if (s < 3 || s > 13) fail("dice " + s)
    if (dice("d4-1") > 3) fail("d4-1")
    if (chance(0) || !chance(1)) fail("chance")
  }
  if (seen.size !== 6) fail("int missed a value: " + [...seen])
  const items = ["a", "b", "c", "d"]
  if (!items.includes(pick(items)!)) fail("pick")
  if (pick([]) !== undefined) fail("pick of nothing")
  if (shuffle(items).slice().sort().join("") !== "abcd") fail("shuffle")
  if (sample(items, 2).length !== 2 || new Set(sample(items, 4)).size !== 4 || sample(items, 9).length !== 4) fail("sample")

  const table = <Row,>(rows: Row[]) => ({ rows }) as unknown as Table<Row>
  const rows = table([{ name: "never", w: 0 }, { name: "rare", w: 1 }, { name: "common", w: 9 }])
  const counts: Record<string, number> = {}
  for (let i = 0; i < 300; i++) {
    const r = rollTable(rows, "w")!
    counts[r.name] = (counts[r.name] ?? 0) + 1
  }
  if (counts.never) fail("a weight of 0 was picked")
  if (!(counts.common > counts.rare * 4)) fail("weights ignored: " + JSON.stringify(counts))
  if (rollTable(table([{ weight: 0 }])) !== undefined) fail("all weights 0")
  if (rollTable(table([{ weight: 2, x: 1 }]))?.x !== 1) fail("default field")
  if (rollTable(rows, r => (r.name === "rare" ? 1 : 0))?.name !== "rare") fail("weight function")
  try { rollTable(rows.rows as any); fail("an array is not a table") } catch (e) { if (!String(e).includes("needs a table")) throw e }
  tell(by, "ok")
})
`)
	ann := g.Join("Ann")
	said(g, ann)
	expect(t, do(g, ann, "poke probe"), "Ok")
}

// The same seed rolls the same; a rolled-back command takes its rolls
// back with it.
func TestRNGSeedAndRollback(t *testing.T) {
	script := `
system("poke", { on: Poke, at: Probe }, (_self, { by }) => {
  tell(by, "rolled " + [roll(100), roll(100), roll(100)].join(" "))
})
`
	rolls := func(g *Game) string {
		ann := g.Join("Ann")
		said(g, ann)
		return do(g, ann, "poke probe") + " / " + do(g, ann, "poke probe")
	}
	a, b := rolls(rngGame(t, "42", script)), rolls(rngGame(t, "42", script))
	if a != b {
		t.Errorf("one seed rolled two ways: %q and %q", a, b)
	}
	if c := rolls(rngGame(t, "43", script)); c == a {
		t.Errorf("seeds 42 and 43 rolled the same: %q", c)
	}

	g := rngGame(t, "42", script)
	ann := g.Join("Ann")
	said(g, ann)
	g.Begin()
	first := do(g, ann, "poke probe")
	g.Rollback()
	if again := do(g, ann, "poke probe"); again != first {
		t.Errorf("after a rollback the dice rolled %q, want %q again", again, first)
	}
}

// Without a seed, each game draws its own.
func TestRNGUnseeded(t *testing.T) {
	g1, g2 := rngGame(t, "", ""), rngGame(t, "", "")
	if g1.rng == g2.rng {
		t.Error("two unseeded games share a generator state")
	}
}
