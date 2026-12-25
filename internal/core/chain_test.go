package core

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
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

// Fog, fire and dark stack on Look in the order before gives them: fog
// adjusts the event and yields, fire yields and adds a line after, and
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
}

func TestChainsNeedAnOrder(t *testing.T) {
	_, _, err := Compile(os.DirFS(std), probeWorld(header+`
system("first", { on: Poke, at: Probe }, (_self, _e, next) => next())
system("second", { on: Poke, at: Probe }, (_self, _e, next) => next())
`))
	if err == nil {
		t.Fatal("two unordered systems that take next loaded")
	}
	expect(t, err.Error(), `"first"`)
	expect(t, err.Error(), `"second"`)
	expect(t, err.Error(), "both take next")

	// An order through a third system is enough.
	if _, _, err := Compile(os.DirFS(std), probeWorld(header+`
system("first", { on: Poke, at: Probe, before: ["middle"] }, (_self, _e, next) => next())
system("middle", { on: Poke, at: Probe, before: ["second"] }, () => {})
system("second", { on: Poke, at: Probe }, (_self, _e, next) => next())
`)); err != nil {
		t.Fatal(err)
	}
}

// A system that doesn't call next ends the chain; one that does can work
// on either side of it, and hand on a changed event.
func TestNext(t *testing.T) {
	g, l := probeGame(t, header+`
system("outer", { on: Poke, at: Probe, before: ["inner"] }, (_self, e, next) => {
  tell(e.by, "outer before")
  next({ ...e, word: "changed" })
  tell(e.by, "outer after")
})
system("inner", { on: Poke, at: Probe, before: ["last"] }, (_self, e, next) => {
  tell(e.by, "inner sees " + e.word)
  if (e.by.name != "Ann") {
    next()
  }
})
system("last", { on: Poke, at: Probe }, (_self, e) => { tell(e.by, "last") })
system("twice", { on: Spin, at: Probe }, (_self, _e, next) => {
  next()
  next()
})
system("late", { on: Spin, at: Probe, after: ["twice"] }, async (_self, e, next) => {
  await Promise.resolve()
  tell(e.by, "late resumed")
  next()
})
`)
	ann, bob := g.Join("Ann"), g.Join("Bob")
	said(g, ann)
	said(g, bob)
	if got := do(g, ann, "poke probe"); got != "Outer before\nInner sees changed\nOuter after" {
		t.Errorf("Ann: %q", got)
	}
	if got := do(g, bob, "poke probe"); got != "Outer before\nInner sees changed\nLast\nOuter after" {
		t.Errorf("Bob: %q", got)
	}
	do(g, ann, "spin probe")
	expect(t, l.String(), "called it again")
	// After an await, even one that resolves at once, next throws.
	expect(t, l.String(), "not after an await")
}

// next after an await throws, even when the await resolves at once and
// the system is the first in its chain.
func TestNextAfterAwait(t *testing.T) {
	g, l := probeGame(t, header+`
system("late", { on: Poke, at: Probe, before: ["last"] }, async (_self, _e, next) => {
  await Promise.resolve()
  next()
})
system("last", { on: Poke, at: Probe }, (_self, e) => { tell(e.by, "last") })
`)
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
	g, _ := probeGame(t, header+`
system("first", { on: Poke, at: Probe, before: ["second"] }, (_self, _e, next) => next())
system("second", { on: Poke, at: Probe, where: (_self, e) => { tell(e.by, "where"); return true } }, () => {})
`)
	ann := g.Join("Ann")
	said(g, ann)
	if got := do(g, ann, "poke probe"); got != "Where" {
		t.Errorf("where ran: %q", got)
	}
}
