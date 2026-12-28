package core

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// playground loads worlds/playground, which runs on the standard packages
// and its own.
func playground(t *testing.T) *Game {
	t.Helper()
	w, warnings, err := Compile(os.DirFS(std), os.DirFS("../../worlds/playground"))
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
	// A script that fails logs an error and carries on, so a test that
	// only reads the text could miss it.
	t.Cleanup(func() {
		if strings.Contains(l.String(), "level=ERROR") {
			t.Errorf("errors logged:\n%s", l.String())
		}
	})
	return g
}

// heard splits what was told since the last call by player.
func heard(g *Game) map[Entity]string {
	out := map[Entity][]string{}
	for _, l := range g.Out() {
		out[l.Player] = append(out[l.Player], l.Text)
	}
	joined := map[Entity]string{}
	for p, lines := range out {
		joined[p] = strings.Join(lines, "\n")
	}
	return joined
}

// TestPlaygroundTour walks through each of the playground's exhibits, with
// a second player watching some of them.
func TestPlaygroundTour(t *testing.T) {
	g := playground(t)
	ann := g.Join("Ann")
	bo := g.Join("Bo")
	h := heard(g)
	expect(t, h[ann], "Worn brass glints")
	expect(t, h[ann], "Bo arrives.")
	run := func(p Entity, line string) map[Entity]string {
		t.Helper()
		g.Command(p, line)
		return heard(g)
	}

	// A Room's first_entry is what a player reads on walking in the first
	// time; look shows its Description.
	h = run(ann, "look")
	expect(t, h[ann], "A narrow lobby")
	if strings.Contains(h[ann], "Worn brass glints") {
		t.Errorf("look shows the first_entry line: %q", h[ann])
	}

	// The bell counts its rings and is heard a room or two away.
	expect(t, run(ann, "look bell")[ann], "Nobody has struck it today.")
	h = run(ann, "ring bell")
	expect(t, h[ann], "You strike the bell. Ding.")
	expect(t, h[bo], "Ding. The desk bell rings in the Lobby.")
	expect(t, run(ann, "look bell")[ann], "It has been struck once today.")

	// The panes are components on each player, and what a player knows of
	// the map is their MapView, which systems write: the plan teaches its
	// reader the first floor, and nobody else.
	for _, c := range []string{"CommandStream", "WorldStream", "RoomView", "MapView"} {
		if !g.Has(ann, c) {
			t.Fatalf("Ann has no %s", c)
		}
	}
	if !g.Visited(ann, "lobby") || g.Revealed(ann, "gallery") {
		t.Fatalf("Ann's map before the plan: %v", g.Get(ann, "MapView", "revealed"))
	}
	before := len(g.Get(ann, "MapView", "revealed").([]any))
	h = run(ann, "read plan")
	expect(t, h[ann], "You trace the first floor")
	expect(t, h[bo], "Ann studies the framed plan.")
	for _, r := range []Entity{"landing", "gallery", "room-101"} {
		if !g.Revealed(ann, r) || g.Visited(ann, r) || g.Revealed(bo, r) {
			t.Fatalf("after Ann reads the plan, %s: Ann %v, Bo %v", r, g.Revealed(ann, r), g.Revealed(bo, r))
		}
	}
	run(ann, "read plan")
	if got := g.Get(ann, "MapView", "revealed").([]any); len(got) != before+3 {
		t.Fatalf("reading the plan twice: %v", got)
	}
	if f := g.MapPane(ann).Zone.Floors; f[0].State != "visited" || g.MapPane(bo).Zone.Floors[0].State != "known" {
		t.Fatalf("floor list: Ann %+v, Bo %+v", f, g.MapPane(bo).Zone.Floors)
	}

	// The cabinet is seen into, so what it holds can be taken.
	run(ann, "west")
	expect(t, run(ann, "take key")[ann], "You take the brass key.")
	expect(t, run(ann, "inventory")[ann], "You are carrying the brass key.")

	// The corridor marks whoever enters, and everyone sees the stripe.
	run(ann, "east")
	h = run(ann, "north")
	expect(t, h[ann], "The smell of fresh paint fills the Long Corridor.")
	expect(t, h[ann], "The wet wall leaves a green stripe down your sleeve.")
	expect(t, h[bo], "Ann leaves north.")
	h = run(bo, "north")
	expect(t, h[ann], "Bo brushes the wet wall")
	run(bo, "south")
	h = run(ann, "south")
	expect(t, h[bo], "Ann has a stripe of green paint down one sleeve.")
	// Her MapView has visited the Lobby and the corridor, so she reads
	// their shorter entry lines now.
	expect(t, h[ann], "Dark panelling and worn brass line the Lobby.")
	h = run(ann, "north")
	expect(t, h[ann], "The Long Corridor smells of fresh paint.")
	if strings.Contains(h[ann], "The smell of fresh paint fills") {
		t.Errorf("a second visit shows first_entry: %q", h[ann])
	}

	// The candlestick reveals the stair; the cellar is dark without the lamp.
	run(ann, "north")
	if !g.Has("library-down", "Hidden") {
		t.Fatal("the stair shows before the candlestick is pulled")
	}
	expect(t, run(ann, "pull candlestick")[ann], "the bookcase swings inward")
	if g.Has("library-down", "Hidden") || g.Has("cellar-up", "Hidden") {
		t.Fatal("the stair is still Hidden")
	}
	run(ann, "take lamp")
	expect(t, run(ann, "down")[ann], "It is pitch dark.")
	expect(t, run(ann, "look")[ann], "It is pitch dark.")
	if p := g.RoomPane(ann); p.Name != "Darkness" || len(p.Things)+len(p.Exits) != 0 {
		t.Errorf("the dark cellar's panel shows %+v", p)
	}
	run(ann, "light lamp")
	expect(t, run(ann, "look")[ann], "A vaulted wine cellar.")
	if p := g.RoomPane(ann); p.Name != "The Wine Cellar" || len(p.Things) == 0 {
		t.Errorf("the lit cellar's panel shows %+v", p)
	}
	expect(t, run(ann, "look lamp")[ann], "A steady flame burns inside.")
	run(ann, "south")
	// Lighting the lamp in the cellar was the visit, so this is a return.
	expect(t, run(ann, "north")[ann], "Lamplight runs along the wine racks")

	// The sink washes the paint off.
	run(ann, "south")
	expect(t, run(ann, "wash")[ann], "The green paint lifts away")
	if g.Has(ann, "Painted") {
		t.Error("still painted after washing")
	}

	// The lift: the grille is shut until the car comes down a floor.
	expect(t, run(ann, "east")[ann], "The grille is locked.")
	expect(t, run(ann, "use button")[ann], "You press the call button.")
	g.Advance(g.Now() + 2999)
	if g.Holder("car") != "" {
		t.Fatalf("the car arrived early, in %q", g.Holder("car"))
	}
	g.Advance(g.Now() + 1)
	expect(t, heard(g)[ann], "A bell chimes and the grille rattles open.")
	run(ann, "east")
	expect(t, run(ann, "press 1")[ann], "The car shudders and begins to move.")
	expect(t, run(ann, "press g")[ann], "The car is already on its way somewhere.")
	expect(t, run(ann, "go out")[ann], "The car's grille is locked.")
	g.Advance(g.Now() + 6000)
	expect(t, heard(g)[ann], "rattles open on the First-Floor Landing.")
	run(ann, "go out")
	if g.RoomOf(ann) != "landing" {
		t.Fatalf("Ann is in %q, want the landing", g.RoomOf(ann))
	}

	// Room 101's door is shared by both sides and opens with the key.
	expect(t, run(ann, "west")[ann], "The door of Room 101 is locked.")
	expect(t, run(ann, "unlock door")[ann], "You turn the brass key in the lock. It clicks open.")
	run(ann, "west")
	if g.RoomOf(ann) != "room-101" {
		t.Fatalf("Ann is in %q, want Room 101", g.RoomOf(ann))
	}
	expect(t, run(ann, "unlock door")[ann], "The door of Room 101 isn't locked.")
	expect(t, run(ann, "lock door")[ann], "You turn the brass key and the bolt shoots home.")
	expect(t, run(ann, "lock door")[ann], "The door of Room 101 is already locked.")
	expect(t, run(ann, "drop key")[ann], "You drop the brass key.")
	expect(t, run(ann, "unlock door")[ann], "You have no key that fits the door of Room 101.")
	expect(t, run(ann, "take key")[ann], "You take the brass key.")
	expect(t, run(ann, "unlock door")[ann], "It clicks open.")

	// The music box plays over several seconds, once at a time.
	expect(t, run(ann, "wind box")[ann], "You turn the key in the base of the music box.")
	expect(t, run(ann, "wind box")[ann], "The music box is still playing.")
	g.Advance(g.Now() + 1500)
	expect(t, heard(g)[ann], "opening bars of a waltz")
	g.Advance(g.Now() + 6000)
	expect(t, heard(g)[ann], "stops.")

	// The clock strikes on its Timer, heard two rooms away.
	g.Advance(90000)
	expect(t, heard(g)[ann], "The grandfather clock in the Gallery strikes 12.")
	run(ann, "east")
	run(ann, "north")
	expect(t, run(ann, "look clock")[ann], "A tall grandfather clock in a walnut case. Its hands stand at 12 o'clock.")
	g.Advance(g.Now() + 90000)
	expect(t, heard(g)[ann], "The grandfather clock in the Gallery strikes 1.")
}

// Rollback undoes an operation whole: what it changed, who it moved,
// what it told, the players it added and the waits it started.
func TestRollbackUndoesAnOperation(t *testing.T) {
	g := playground(t)
	ann := g.Join("Ann")
	g.Out()
	g.Begin()
	g.Command(ann, "ring bell")
	g.Command(ann, "north")
	bo := g.Join("Bo")
	g.Rollback()
	if g.Get("bell", "Bell", "rings") != int64(0) || g.RoomOf(ann) != "lobby" || g.Exists(bo) {
		t.Fatalf("after the rollback: rings %v, Ann in %s, Bo exists %v", g.Get("bell", "Bell", "rings"), g.RoomOf(ann), g.Exists(bo))
	}
	if !slices.Contains(g.Contents("lobby"), ann) || slices.Contains(g.Contents("corridor"), ann) {
		t.Fatalf("lobby %v, corridor %v", g.Contents("lobby"), g.Contents("corridor"))
	}
	if h := heard(g); h[ann] != "" {
		t.Fatalf("Ann still has the rolled-back lines: %q", h[ann])
	}
	if len(g.With("Player")) != 1 || len(g.With("Inventory")) != 1 {
		t.Fatalf("players after the rollback: %v", g.With("Player"))
	}
	g.Begin()
	g.Command(ann, "ring bell")
	g.Commit()
	if g.Get("bell", "Bell", "rings") != int64(1) {
		t.Fatal("the committed ring didn't count")
	}

	// The lift's call waits; rolled back, it never arrives.
	g.Command(ann, "east")
	was := g.Holder("car")
	g.Out()
	g.Begin()
	expect(t, do(g, ann, "press 1"), "The car shudders and begins to move.")
	if g.Holder("car") != "" {
		t.Fatal("the car didn't leave")
	}
	g.Rollback()
	if g.Holder("car") != was || g.Get("car", "Elevator", "moving") != false {
		t.Fatalf("after the rollback: car in %q, moving %v", g.Holder("car"), g.Get("car", "Elevator", "moving"))
	}
	g.Advance(g.Now() + 60000)
	if h := heard(g); strings.Contains(h[ann], "chimes") || g.Holder("car") != was {
		t.Fatalf("the rolled-back call arrived: %q", h[ann])
	}
}

// set writes a list from a list of values; an empty list empties it.
func TestSetWritesAList(t *testing.T) {
	g := playground(t)
	ann := g.Join("Ann")
	if err := g.set(ann, "MapView", "visited", []any{"lobby", "gallery"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := strs(g.Get(ann, "MapView", "visited")); !slices.Equal(got, []string{"lobby", "gallery"}) {
		t.Fatalf("visited = %q", got)
	}
	if err := g.set(ann, "MapView", "visited", []any{}, nil); err != nil {
		t.Fatal(err)
	}
	if got := strs(g.Get(ann, "MapView", "visited")); len(got) != 0 {
		t.Fatalf("an empty list left %q", got)
	}
}
