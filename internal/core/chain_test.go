package core

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func weather(t *testing.T) (*Game, Entity) {
	t.Helper()
	g, _, err := Load(std, "testdata/weather", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ann := g.Join("Ann")
	said(g, ann)
	return g, ann
}

// Fog, fire and dark stack on Look in the order chains.textproto gives
// them: fog and fire yield and add a line after, and
// the dark ends the chain unless there's a light.
func TestChainsStack(t *testing.T) {
	look := "Bare walls."
	dark := "It is too dark to see."
	cold := "Cold fog clings to your skin."
	for _, c := range []struct {
		room  string
		light bool
		want  []string
	}{
		{"clear", false, []string{look}},
		{"dark", false, []string{dark}},
		{"dark", true, []string{look}},
		{"foggy", false, []string{look, cold}},
		{"burning", false, []string{look, "Smoke stings your eyes."}},
		{"foggy-burning", false, []string{look, "Smoke thickens the fog and stings your eyes.", cold}},
		{"everything", false, []string{dark, "Smoke thickens the fog and stings your eyes.", cold}},
		{"everything", true, []string{look, "Smoke thickens the fog and stings your eyes.", cold}},
	} {
		g, ann := weather(t)
		if c.light {
			if err := g.move("torch", ann, "", nil); err != nil {
				t.Fatal(err)
			}
		}
		if err := g.move(ann, c.room, "", nil); err != nil {
			t.Fatal(err)
		}
		g.drain()
		said(g, ann)
		got := do(g, ann, "look")
		// The room's title comes first when there is light to read it by.
		lines := strings.Split(got, "\n")
		if len(lines) > 0 && strings.HasPrefix(lines[0], "The ") {
			lines = lines[1:]
		}
		if strings.Join(lines, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("look in %s (light %v):\n%s\nwant:\n%s", c.room, c.light, got, strings.Join(c.want, "\n"))
		}
	}
}

// In the dark, arriving shows only the dark, doesn't put the room on the
// map, and the room panel lists nothing; a light shows it all.
func TestDarkRoomPane(t *testing.T) {
	g, ann := weather(t)
	if got := do(g, ann, "north"); got != "It is too dark to see." {
		t.Errorf("arriving in the dark: %q", got)
	}
	if g.Visited(ann, "dark") {
		t.Error("the dark room is visited")
	}
	p := g.RoomPane(ann)
	if p.Name != "Darkness" || len(p.Exits)+len(p.Things)+len(p.People) != 0 {
		t.Errorf("dark pane: %+v", p)
	}
	if p.Party[0].Where != "Darkness" {
		t.Errorf("party where: %q", p.Party[0].Where)
	}
	if err := g.move("torch", ann, "", nil); err != nil {
		t.Fatal(err)
	}
	g.drain()
	p = g.RoomPane(ann)
	if p.Name != "The dark room" || len(p.Exits) != 1 || len(p.Things) != 1 || p.Things[0].Name != "the crate" {
		t.Errorf("lit pane: %+v", p)
	}
	if !g.Visited(ann, "dark") {
		t.Error("lighting the room didn't put it on the map")
	}

	// Ann's torch lights the room for Bob too, until she takes it away.
	bob := g.Join("Bob")
	said(g, bob)
	if got := do(g, bob, "north"); strings.Contains(got, "too dark") {
		t.Errorf("Bob arriving by Ann's torch: %q", got)
	}
	if p := g.RoomPane(bob); p.Name != "The dark room" {
		t.Errorf("Bob's pane by Ann's torch: %+v", p)
	}
	do(g, ann, "south")
	if p := g.RoomPane(bob); p.Name != "Darkness" {
		t.Errorf("Bob's pane after Ann leaves: %+v", p)
	}
}

// Nothing can be taken in the dark, but a light lets it be.
func TestDarkRoomTake(t *testing.T) {
	g, ann := weather(t)
	do(g, ann, "north")
	if got := do(g, ann, "take crate"); got != "Your hands find nothing in the dark." {
		t.Errorf("taking in the dark: %q", got)
	}
	if g.Holder("crate") != "dark" {
		t.Errorf("the crate moved in the dark: %q", g.Holder("crate"))
	}
	if err := g.move("torch", ann, "", nil); err != nil {
		t.Fatal(err)
	}
	g.drain()
	if got := do(g, ann, "take crate"); got != "You take the crate." {
		t.Errorf("taking by torchlight: %q", got)
	}
	if g.Holder("crate") != ann {
		t.Errorf("the crate's holder: %q", g.Holder("crate"))
	}
}

// chained is the probe world with a chains.textproto.
func chained(script, chains string) fstest.MapFS {
	w := probeWorld(header + script)
	w[ChainsFile] = &fstest.MapFile{Data: []byte(chains)}
	return w
}

func chainGame(t *testing.T, script, chains string) (*Game, *logs) {
	t.Helper()
	w, _, err := Compile(os.DirFS(std), chained(script, chains))
	if err != nil {
		t.Fatal(err)
	}
	l := &logs{}
	g, err := w.New(l.logger())
	if err != nil {
		t.Fatal(err)
	}
	return g, l
}

func TestChainsFile(t *testing.T) {
	two := `
system("first", { on: Poke, at: Probe }, (_self, _e, next) => next())
system("second", { on: Poke, at: Probe }, (_self, _e, next) => next())
`
	for name, c := range map[string]struct{ script, chains, want string }{
		"a system that takes next, not in a chain": {two, `chains { on: "poke" systems: ["first"] }`, `"second" takes next, so it needs a place in the chain for poke`},
		"a name that isn't a system":               {two, `chains { on: "poke" systems: ["first", "second", "third"] }`, `names "third", which isn't a system on poke`},
		"a name on a signal with no systems":       {two, `chains { on: "poke" systems: ["first", "second"] } chains { on: "echoed" systems: ["missing"] }`, `names "missing", which isn't a system on echoed`},
		"a name twice":                             {two, `chains { on: "poke" systems: ["first", "second", "first"] }`, `names "first" twice`},
		"two chains for a signal":                  {two, `chains { on: "poke" systems: ["first", "second"] } chains { on: "poke" }`, "two chains for poke"},
		"a signal that isn't one":                  {two, `chains { on: "prod" systems: ["first", "second"] }`, `no signal "prod"`},
		"a name two packages use": {`import { Look } from "bellweather/components"
system("look", { on: Look, at: Probe }, () => {})`, ``, `names "look", but two packages have a system by that name on look`},
		"before in system()": {`system("x", { on: Poke, at: Probe, before: ["y"] } as any, () => {})`, ``, "before and after are gone"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := Compile(os.DirFS(std), chained(c.script, c.chains))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}

	// The chain's order wins over file order, and the systems it leaves
	// out keep their places around it.
	g, _ := chainGame(t, `
system("plain", { on: Poke, at: Probe }, (_self, e) => { tell(e.by, "plain") })
system("first", { on: Poke, at: Probe }, (_self, e, next) => { tell(e.by, "first"); next() })
system("second", { on: Poke, at: Probe }, (_self, e, next) => { tell(e.by, "second"); next() })
system("last", { on: Poke, at: Probe }, (_self, e) => { tell(e.by, "last") })
`, `chains { on: "poke" systems: ["second", "first"] }`)
	ann := g.Join("Ann")
	said(g, ann)
	if got := do(g, ann, "poke probe"); got != "Plain\nSecond\nFirst\nLast" {
		t.Errorf("order: %q", got)
	}
}

// A system that doesn't call next ends the chain; one that does can work
// on either side of it. next takes no event, and each system gets its own
// copy, so what one writes on e doesn't reach the next.
func TestNext(t *testing.T) {
	g, l := chainGame(t, `
system("outer", { on: Poke, at: Probe }, (_self, e, next) => {
  tell(e.by, "outer before")
  ;(e as any).word = "changed"
  next()
  tell(e.by, "outer after")
})
system("inner", { on: Poke, at: Probe }, (_self, e, next) => {
  tell(e.by, "inner sees " + (e as any).word)
  if (e.by.name != "Ann") {
    next()
  }
})
system("last", { on: Poke, at: Probe }, (_self, e) => { tell(e.by, "last") })
system("twice", { on: Spin, at: Probe }, (_self, _e, next) => {
  next()
  next()
})
`, `
chains { on: "poke" systems: ["outer", "inner", "last"] }
chains { on: "spin" systems: ["twice"] }
`)
	ann, bob := g.Join("Ann"), g.Join("Bob")
	said(g, ann)
	said(g, bob)
	if got := do(g, ann, "poke probe"); got != "Outer before\nInner sees undefined\nOuter after" {
		t.Errorf("Ann: %q", got)
	}
	if got := do(g, bob, "poke probe"); got != "Outer before\nInner sees undefined\nLast\nOuter after" {
		t.Errorf("Bob: %q", got)
	}
	do(g, ann, "spin probe")
	expect(t, l.String(), "called it again")
}

// next given an event throws: the systems after it get the signal as it
// was raised, and read anything more from components.
func TestNextTakesNoEvent(t *testing.T) {
	g, l := chainGame(t, `
system("handing", { on: Poke, at: Probe }, (_self, e, next) => {
  (next as any)({ ...e, word: "changed" })
})
system("last", { on: Poke, at: Probe }, (_self, e) => { tell(e.by, "last") })
`, `chains { on: "poke" systems: ["handing", "last"] }`)
	ann := g.Join("Ann")
	said(g, ann)
	if got := do(g, ann, "poke probe"); got != "" {
		t.Errorf("the chain went on with an event: %q", got)
	}
	expect(t, l.String(), "next() takes no event")
}

// next after an await throws, even when the await resolves at once and
// the system is the first in its chain.
func TestNextAfterAwait(t *testing.T) {
	g, l := chainGame(t, `
system("late", { on: Poke, at: Probe }, async (_self, _e, next) => {
  await Promise.resolve()
  next()
})
system("last", { on: Poke, at: Probe }, (_self, e) => { tell(e.by, "last") })
`, `chains { on: "poke" systems: ["late", "last"] }`)
	ann := g.Join("Ann")
	said(g, ann)
	if got := do(g, ann, "poke probe"); got != "" {
		t.Errorf("the chain went on after an await: %q", got)
	}
	expect(t, l.String(), "not after an await")
}

// A where filter runs once for an entity, even when next already ran its
// system.
func TestWhereRunsOnceInAChain(t *testing.T) {
	g, _ := chainGame(t, `
system("first", { on: Poke, at: Probe }, (_self, _e, next) => next())
system("second", { on: Poke, at: Probe, where: (_self, e) => { tell(e.by, "where"); return true } }, () => {})
`, `chains { on: "poke" systems: ["first", "second"] }`)
	ann := g.Join("Ann")
	said(g, ann)
	if got := do(g, ann, "poke probe"); got != "Where" {
		t.Errorf("where ran: %q", got)
	}
}
