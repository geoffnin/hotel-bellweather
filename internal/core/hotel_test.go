package core

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// world loads a world from worlds/ on the standard packages.
func world(t *testing.T, name string) *Game {
	t.Helper()
	w, warnings, err := Compile(os.DirFS(std), os.DirFS("../../worlds/"+name))
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) > 0 {
		t.Errorf("warnings: %v", warnings)
	}
	l := &logs{}
	g, err := w.New(l.logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if strings.Contains(l.String(), "level=ERROR") {
			t.Errorf("errors logged:\n%s", l.String())
		}
	})
	return g
}

func phase(g *Game) string {
	p, _ := g.Get(g.WorldEntity(), "World", "phase").(string)
	return p
}

// TestHotelWalkthrough plays the hotel from the car to the win, with a
// second player along: the lobby and opening, the bell, the clerk, the
// key and the elevator, the press, the switchboard and the telephone.
func TestHotelWalkthrough(t *testing.T) {
	g := world(t, "hotel")
	ann := g.Join("Ann")
	bo := g.Join("Bo")
	h := heard(g)
	expect(t, h[ann], "Rain beads on the windshield")
	expect(t, h[ann], "Bo takes a seat.")
	run := func(p Entity, line string) map[Entity]string {
		t.Helper()
		g.Command(p, line)
		return heard(g)
	}
	tick := func(ms int64) map[Entity]string {
		g.Advance(g.Now() + ms)
		return heard(g)
	}

	// The lobby: nobody leaves the car, and the wait is narrated.
	if phase(g) != "LOBBY" {
		t.Fatalf("phase %q, want LOBBY", phase(g))
	}
	expect(t, run(ann, "out")[ann], "You can't go that way.") // Hidden until the start
	expect(t, run(ann, "open glove compartment")[ann], "Inside: the registration")
	expect(t, run(bo, "look glove box")[bo], "It hangs open.")
	expect(t, run(bo, "use radio")[ann], "Bo switches the radio on.")
	expect(t, tick(25000)[ann], "The wipers thump back and forth")

	// The host starts: the opening plays out and the party arrives.
	g.Start(ann)
	h = heard(g)
	expect(t, h[ann], "You take the last exit.")
	expect(t, h[bo], "Rain thickens against the windshield.")
	if phase(g) != "PLAYING" {
		t.Fatalf("phase %q, want PLAYING", phase(g))
	}
	// Ann slips into the foyer early and back; the opening takes her there
	// again with its short entry.
	run(ann, "out")
	run(ann, "out")
	tick(3000)
	tick(3000)
	tick(3000)
	h = tick(3000)
	expect(t, h[bo], "A grandfather clock stands beside a worn reception desk.")
	expect(t, h[ann], "The clock ticks beside the reception desk.")
	if strings.Contains(h[ann], "A grandfather clock stands") {
		t.Errorf("Ann had been in the foyer, but read its first entry again: %q", h[ann])
	}
	if g.RoomOf(ann) != "foyer" || g.RoomOf(bo) != "foyer" {
		t.Fatalf("after the opening Ann is in %q and Bo in %q", g.RoomOf(ann), g.RoomOf(bo))
	}
	expect(t, run(ann, "look")[ann], "PLEASE WAKE MY SISTER IN ROOM 12")
	expect(t, run(ann, "look at the clock")[ann], "Taller than you, in dark walnut.")

	// The clerk talks by topic, and becomes Mr. Alder once asked his name.
	expect(t, run(ann, "talk clerk")[ann], "A clerk: Evening. Looking for the brass key")
	h = run(ann, "ask clerk about the key")
	expect(t, h[ann], "beside the cold tea")
	expect(t, run(ann, "ask clerk who are you")[ann], "Mr. Alder, the night clerk")
	expect(t, run(bo, "charm alder about the key")[bo], "Mr. Alder: Between us?")
	// A topic the party learned is a word every player can complete,
	// though nothing of that name is in reach.
	for _, p := range []Entity{ann, bo} {
		if v := g.VocabPane(p); v.Targets["manager"] != "topic" || v.Targets["key"] != "topic" || v.Targets["bell"] == "topic" {
			t.Errorf("%s's vocab: manager %q, key %q, bell %q", p, v.Targets["manager"], v.Targets["key"], v.Targets["bell"])
		}
	}
	// Press is also use, but a person in reach doesn't answer use, so
	// pressing one is still talk.
	expect(t, run(bo, "press alder about the key")[bo], "I'll not say it louder.")

	// The bell opens the unnumbered door.
	h = run(ann, "ring bell")
	expect(t, h[ann], "Its note hangs in the air.")
	expect(t, h[bo], "Ann rings the reception bell.")
	expect(t, run(ann, "ask alder about the bell")[ann], "Something answered from the hallway")
	run(ann, "north")
	expect(t, run(ann, "look")[ann], "An unnumbered door now stands in the east wall.")
	expect(t, run(ann, "east")[ann], "A chair faces the wall beneath a bare bulb.")
	expect(t, run(ann, "use phone")[ann], "Only a dial tone.")
	expect(t, run(ann, "press phone")[ann], "Only a dial tone.")
	run(ann, "west")

	// The elevator is in the basement, and the B button needs the key.
	expect(t, run(ann, "west")[ann], "The grille won't budge.")
	// The map draws only rooms linked to Ann's: cut the grille, and the
	// shaft behind it drops off the ground floor's map.
	if _, ok := g.MapPane(ann).Nodes["shaft-g"]; !ok {
		t.Fatal("the shaft behind the hallway grille isn't on the map")
	}
	if err := g.set("hallway-west", "Exit", "to", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.MapPane(ann).Nodes["shaft-g"]; ok {
		t.Fatal("the shaft is on the map with nothing linking it")
	}
	if err := g.set("hallway-west", "Exit", "to", "shaft-g", nil); err != nil {
		t.Fatal(err)
	}
	h = run(ann, "press button")
	expect(t, h[ann], "Somewhere in the shaft, chains clatter.")
	tick(3999)
	h = tick(1)
	expect(t, h[ann], "A bell chimes, and the elevator grille folds open.")
	run(ann, "north")
	expect(t, run(ann, "take key")[ann], "You take the brass key.")
	run(ann, "south")
	expect(t, run(ann, "west")[ann], "Through the grille, the hallway's faded roses.")
	expect(t, run(ann, "press b")[ann], "The button clicks, but nothing changes.")
	expect(t, run(ann, "turn keyhole")[ann], "a motor hums awake")
	h = run(ann, "press b")
	expect(t, h[ann], "The grille rattles shut, and the car starts to move.")
	expect(t, run(ann, "out")[ann], "The grille is shut while the car rides.")
	// Between floors nothing links the car to a floor, so its map is the
	// car alone.
	if m := g.MapPane(ann); m == nil || m.Map != "elevator" || m.Here != "elevator" || len(m.Nodes) != 1 || m.Zone != nil || m.Floor != "" {
		t.Fatalf("map while riding: %+v", m)
	}
	expect(t, tick(4000)[ann], "settles with a bump")
	if m := g.MapPane(ann); m == nil || m.Map != "cellar-floor" || m.Zone == nil {
		t.Fatalf("map on arriving: %+v", m)
	}
	expect(t, run(ann, "west")[ann], "A duckboard runs over black water")

	// The board needs Kit registered at the press first.
	run(ann, "use moon")
	run(ann, "use crown")
	expect(t, run(ann, "pull lever")[ann], "The lever clunks, and nothing connects.")
	run(ann, "east")
	run(ann, "press g")
	tick(4000)
	run(ann, "east")
	run(ann, "south")
	run(ann, "west")
	run(ann, "west")
	expect(t, run(ann, "take tag")[ann], "You take the luggage tag.")
	run(ann, "west")
	h = run(ann, "use press")
	expect(t, h[ann], "KIT / 12 / REGISTERED")
	expect(t, run(ann, "look tag")[ann], "It sits clamped in the press's jaws.")
	expect(t, run(ann, "take tag")[ann], "You can't take that.")
	run(ann, "east")
	run(ann, "east")
	run(ann, "east")
	run(ann, "north")
	run(ann, "press button")
	tick(4000)
	run(ann, "west")
	run(ann, "press b")
	tick(4000)
	run(ann, "west")
	expect(t, run(ann, "look")[ann], "The register reads KIT / 12.")
	h = run(ann, "pull lever")
	expect(t, h[ann], "a telephone starts to ring")
	expect(t, run(ann, "use pine")[ann], "The switches are locked for the call.")

	// Bo answers the telephone, and the game is won.
	run(bo, "north")
	run(bo, "east")
	h = run(bo, "answer phone")
	expect(t, h[bo], "You’ve won")
	if phase(g) != "FINISHED" || g.Get(g.WorldEntity(), "World", "won") != true {
		t.Errorf("after the call, phase %q won %v", phase(g), g.Get(g.WorldEntity(), "World", "won"))
	}
	if e, _ := g.Get(g.WorldEntity(), "World", "ending").(string); !strings.HasPrefix(e, "Bo answers the call.") {
		t.Errorf("ending %q", e)
	}
}

// TestPressIsUse checks that in every world, whatever answers use answers
// press as well, unless it has a press of its own, and that help says so.
func TestPressIsUse(t *testing.T) {
	for _, name := range []string{"hotel", "playground", "kings-road"} {
		t.Run(name, func(t *testing.T) {
			g := world(t, name)
			for _, u := range g.reg.verbs["use"] {
				if !slices.ContainsFunc(g.reg.verbs["press"], func(p *verbDef) bool { return p.component == u.component && !p.GetText() }) {
					t.Errorf("%s answers use but not press", u.component)
				}
			}
			var help strings.Builder
			for _, r := range g.Help() {
				help.WriteString(r.Text)
			}
			if strings.Count(help.String(), "\n  use ") != 1 || !strings.Contains(help.String(), "press)") {
				t.Errorf("help should list use once, with press:\n%s", help.String())
			}
		})
	}
}
