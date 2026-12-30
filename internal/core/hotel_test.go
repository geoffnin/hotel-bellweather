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

// carDoors checks the glyphs that the hotel elevator's two grilles draw
// in the car's cell, as "shape side", the way out first.
func carDoors(t *testing.T, g *Game, player Entity, want ...string) {
	t.Helper()
	var got []string
	for _, owner := range []Entity{"elevator-out", "elevator-shut"} {
		for _, gl := range g.MapPane(player).Nodes["elevator"].Glyphs {
			if gl.Owner == owner {
				got = append(got, gl.Shape+" "+gl.Side)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the car's grilles: got %v, want %v", got, want)
	}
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
	expect(t, run(ann, "go out")[ann], "You can't go that way.") // Hidden until the start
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
	// Ann slips up the steps into the foyer early and back to the car; the opening takes her there
	// again with its short entry.
	run(ann, "go out")
	run(ann, "north")
	run(ann, "go out")
	run(ann, "go car")
	if g.RoomOf(ann) != "car" {
		t.Fatalf("Ann went back to the car, but is in %q", g.RoomOf(ann))
	}
	tick(3000)
	tick(3000)
	tick(3000)
	h = tick(3000)
	expect(t, h[bo], "The reception desk is the bank’s old counter")
	expect(t, h[ann], "The clock ticks beside the old marble counter.")
	if strings.Contains(h[ann], "The reception desk is the bank’s old counter") {
		t.Errorf("Ann had been in the foyer, but read its first entry again: %q", h[ann])
	}
	if g.RoomOf(ann) != "foyer" || g.RoomOf(bo) != "foyer" {
		t.Fatalf("after the opening Ann is in %q and Bo in %q", g.RoomOf(ann), g.RoomOf(bo))
	}
	expect(t, run(ann, "look")[ann], "PLEASE WAKE MY SISTER IN ROOM 12")
	expect(t, run(ann, "look at the clock")[ann], "Taller than you, in dark walnut.")
	// Looking through an exit shows the room beyond, and use knocks on
	// box 12, as knock does.
	expect(t, run(ann, "look east")[ann], "Benches face the bank’s old clock in rows")
	expect(t, run(ann, "look banking hall")[ann], "Benches face the bank’s old clock in rows")
	expect(t, run(ann, "look front doors")[ann], "Glass doors with brass push-plates")
	expect(t, run(ann, "look doors")[ann], "Glass doors with brass push-plates")
	for _, dir := range []string{"east", "north", "east"} {
		run(bo, dir)
	}
	h = run(bo, "use box 12")
	expect(t, h[bo], "You knock twice on box 12.")
	expect(t, run(bo, "look south")[bo], "Two velvet seats face a bedsheet.")
	for _, dir := range []string{"west", "south", "west"} {
		run(bo, dir)
	}
	if g.RoomOf(bo) != "foyer" {
		t.Fatalf("back from the vault, Bo is in %q", g.RoomOf(bo))
	}

	// The clerk talks by topic, and becomes Mr. Alder once asked his name.
	expect(t, run(ann, "talk clerk")[ann], "A clerk: Evening. Looking for the brass key")
	h = run(ann, "ask clerk about the key")
	expect(t, h[ann], "beside the cold tea")
	expect(t, run(ann, "ask clerk who are you")[ann], "Mr. Alder, the night clerk")
	expect(t, run(bo, "ask alder about the key")[bo], "Mr. Alder: The lounge, as I said.")
	// The vocabulary marks who can be spoken to, so completion offers
	// the clerk after "say to" and not the bell.
	if v := g.VocabPane(bo).Targets; v["mr. alder"] != "name.npc" || v["ann"] != "name.player" || v["bell"] != "item.usable" {
		t.Errorf("vocab targets %v", v)
	}
	if v := g.VocabPane(bo); v.Verbs["ask"] != "verb.social" || !slices.Contains(v.Speech, "ask") || !slices.Contains(v.Speech, "discuss") {
		t.Errorf("ask and discuss should read as say: %v %v", v.Verbs["ask"], v.Speech)
	}
	// Completion offers only what each verb can name: the clerk after
	// ask, never Ann or the clock; the bell after use; exits after go.
	acts := g.VocabPane(bo).Acts
	for verb, want := range map[string]string{"ask": "mr. alder", "say": "clerk", "talk": "night clerk", "use": "bell", "press": "bell", "look": "clock"} {
		if !slices.Contains(acts[verb], want) {
			t.Errorf("%s should offer %q: %v", verb, want, acts[verb])
		}
	}
	for verb, not := range map[string]string{"ask": "ann", "say": "clock", "use": "clock", "go": "bell", "shout": "clerk"} {
		if slices.Contains(acts[verb], not) {
			t.Errorf("%s should not offer %q: %v", verb, not, acts[verb])
		}
	}

	// The bell opens the unnumbered door, upstairs: up the grand staircase
	// to the landing, and west to the hallway.
	h = run(ann, "use bell")
	expect(t, h[ann], "Its note hangs in the air.")
	expect(t, h[bo], "Ann rings the reception bell.")
	expect(t, run(ann, "ask alder about the bell")[ann], "Something answered from the hallway")
	expect(t, run(ann, "ask alder about the hallway")[ann], "Upstairs.")
	run(ann, "north")
	run(ann, "north")
	if g.RoomOf(ann) != "landing" {
		t.Fatalf("up the grand staircase, Ann is in %q", g.RoomOf(ann))
	}
	expect(t, run(ann, "north")[ann], "You can't go that way.") // The grand staircase stops here.
	run(ann, "west")
	expect(t, run(ann, "look")[ann], "An unnumbered door now stands in the south wall.")
	expect(t, run(ann, "south")[ann], "A chair faces the wall beneath a bare bulb.")
	expect(t, run(ann, "use phone")[ann], "Only a dial tone.")
	expect(t, run(ann, "press phone")[ann], "Only a dial tone.")
	expect(t, run(ann, "open phone")[ann], "Only a dial tone.")
	expect(t, run(ann, "read phone")[ann], "Only a dial tone.")
	run(ann, "north")
	run(ann, "east")
	run(ann, "south")
	run(ann, "south")
	if g.RoomOf(ann) != "foyer" {
		t.Fatalf("back down, Ann is in %q", g.RoomOf(ann))
	}

	// The elevator is in the basement, at the west end of the long
	// gallery, and the B button needs the key.
	for _, dir := range []string{"west", "north", "north", "west", "west"} {
		run(ann, dir)
	}
	if g.RoomOf(ann) != "service-passage" {
		t.Fatalf("on the way to the elevator, Ann is in %q", g.RoomOf(ann))
	}
	expect(t, run(ann, "look west")[ann], "The grille won't budge.")
	expect(t, run(ann, "west")[ann], "The grille won't budge.")
	// The map draws only rooms linked to Ann's: cut the grille, and the
	// shaft behind it drops off the ground floor's map.
	if _, ok := g.MapPane(ann).Nodes["shaft-g"]; !ok {
		t.Fatal("the shaft behind the service passage grille isn't on the map")
	}
	if err := g.set("service-passage-west", "Exit", "to", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.MapPane(ann).Nodes["shaft-g"]; ok {
		t.Fatal("the shaft is on the map with nothing linking it")
	}
	if err := g.set("service-passage-west", "Exit", "to", "shaft-g", nil); err != nil {
		t.Fatal(err)
	}
	h = run(ann, "press button")
	expect(t, h[ann], "Somewhere in the shaft, chains clatter.")
	tick(3999)
	h = tick(1)
	expect(t, h[ann], "A bell chimes, and the elevator grille folds open.")
	// The key is in the lounge, west of the lobby.
	for _, dir := range []string{"east", "east", "south", "south", "west"} {
		run(ann, dir)
	}
	expect(t, run(ann, "take key")[ann], "You take the brass key.")
	run(ann, "east")
	run(ann, "east")

	// Speech: say to a person (or ask, tell or discuss) is heard by the
	// room and answered; said to no one, it is only heard. Shown the key,
	// the clerk warms (his state machine goes from wary to warm), and his
	// answers about the hotel and the manager change.
	h = run(ann, "ask alder about the hotel")
	expect(t, h[ann], "keep to the lit rooms")
	expect(t, h[bo], "Ann asks Mr. Alder about the hotel.")
	h = run(bo, "say to alder where is the lounge?")
	expect(t, h[bo], "West through the lobby, past the palms.")
	expect(t, h[ann], `Bo says to Mr. Alder, "where is the lounge?"`)
	expect(t, run(ann, "say good evening, everyone")[bo], `Ann says, "good evening, everyone"`)
	expect(t, run(bo, "say good evening to alder")[ann], `Bo says to Mr. Alder, "good evening"`)
	expect(t, run(bo, "tell alder your name, please")[bo], "Alder. The name hasn't changed.")
	h = run(ann, "discuss the manager with alder")
	expect(t, h[bo], "Ann asks Mr. Alder about the manager.")
	expect(t, h[ann], "not available to guests")
	expect(t, run(ann, "tell alder about the manager")[ann], "not available to guests")
	h = run(ann, "show alder key")
	expect(t, h[ann], "You show Mr. Alder the brass key.")
	expect(t, h[ann], "Not many guests bother.")
	expect(t, h[bo], "Ann shows Mr. Alder the brass key.")
	expect(t, run(ann, "show key to alder")[ann], "Mind you put it back where you found it.")
	expect(t, run(bo, "ask alder about the hotel")[bo], "The manager keeps the upper rooms locked")
	h = run(bo, "ask alder about the manager")
	expect(t, h[bo], "We don't speak of him after dark.")
	expect(t, h[bo], "New name: Mr. Voss (the manager).")
	expect(t, run(ann, "ask alder about voss")[ann], "His name is Mr. Voss. We don't speak of him")
	expect(t, run(bo, "talk alder")[bo], "Quietly now, it's late.")

	// Back to the elevator, which waits on the ground floor.
	for _, dir := range []string{"west", "north", "north", "west", "west"} {
		run(ann, dir)
	}
	expect(t, run(ann, "west")[ann], "Through the grille, the service passage shows its whitewashed brick.")
	// The car shows both its grilles: the way out east onto the landing,
	// and the other, shut, west; both are shut while it rides.
	carDoors(t, g, ann, "doorway e", "locked w")
	expect(t, run(ann, "west")[ann], "That grille is shut fast.")
	expect(t, run(ann, "look back grille")[ann], "only bare brick")
	expect(t, run(ann, "press b")[ann], "The button clicks, but nothing changes.")
	expect(t, run(ann, "press 2")[ann], "The button clicks, but nothing changes.")
	expect(t, run(ann, "look socket")[ann], "prised out")
	expect(t, run(ann, "use keyhole")[ann], "a motor hums awake")
	h = run(ann, "press b")
	expect(t, h[ann], "The grille rattles shut, and the car starts to move.")
	expect(t, run(ann, "go out")[ann], "The grille is shut while the car rides.")
	// Between floors nothing links the car to a floor, so its map is the
	// car alone.
	if m := g.MapPane(ann); m == nil || m.Map != "elevator" || m.Here != "elevator" || len(m.Nodes) != 1 || m.Zone != nil || m.Floor != "" {
		t.Fatalf("map while riding: %+v", m)
	}
	carDoors(t, g, ann, "locked e", "locked w")
	expect(t, tick(4000)[ann], "settles with a bump")
	if m := g.MapPane(ann); m == nil || m.Map != "cellar-floor" || m.Zone == nil {
		t.Fatalf("map on arriving: %+v", m)
	}
	carDoors(t, g, ann, "doorway e", "locked w")
	expect(t, run(ann, "east")[ann], "A duckboard runs over black water")

	// The board needs Kit registered at the press first. The tag is in the
	// cellar, down the kitchen stairs, and the press west of it.
	run(ann, "use moon")
	run(ann, "use crown")
	expect(t, run(ann, "use lever")[ann], "The lever clunks, and nothing connects.")
	run(ann, "west")
	run(ann, "press g")
	tick(4000)
	run(ann, "east")
	run(ann, "north")
	run(ann, "west")
	if g.RoomOf(ann) != "cellar" {
		t.Fatalf("down the kitchen stairs, Ann is in %q", g.RoomOf(ann))
	}
	expect(t, run(ann, "take tag")[ann], "You take the luggage tag.")
	run(ann, "west")
	h = run(ann, "use press")
	expect(t, h[ann], "KIT / 12 / REGISTERED")
	expect(t, run(ann, "look tag")[ann], "It sits clamped in the press's jaws.")
	expect(t, run(ann, "take tag")[ann], "You can't take that.")
	run(ann, "east")
	run(ann, "east")
	run(ann, "south")
	run(ann, "west")
	run(ann, "press b")
	tick(4000)
	run(ann, "east")
	expect(t, run(ann, "look")[ann], "The register reads KIT / 12.")
	h = run(ann, "use lever")
	expect(t, h[ann], "a telephone starts to ring")
	expect(t, run(ann, "use pine")[ann], "The switches are locked for the call.")

	// Bo answers the telephone, and the game is won.
	for _, dir := range []string{"north", "north", "west", "south"} {
		run(bo, dir)
	}
	h = run(bo, "use phone")
	expect(t, h[bo], "You’ve won")
	if phase(g) != "FINISHED" || g.Get(g.WorldEntity(), "World", "won") != true {
		t.Errorf("after the call, phase %q won %v", phase(g), g.Get(g.WorldEntity(), "World", "won"))
	}
	if e, _ := g.Get(g.WorldEntity(), "World", "ending").(string); !strings.HasPrefix(e, "Bo answers the call.") {
		t.Errorf("ending %q", e)
	}
}

// started is the hotel after its opening, with Ann in the foyer.
func started(t *testing.T) (*Game, Entity) {
	t.Helper()
	g := world(t, "hotel")
	ann := g.Join("Ann")
	g.Start(ann)
	for range 4 {
		g.Advance(g.Now() + 3000)
	}
	heard(g)
	if g.RoomOf(ann) != "foyer" {
		t.Fatalf("after the opening Ann is in %q", g.RoomOf(ann))
	}
	return g, ann
}

// TestHotelUpperFloors rides the staff key to the closed second floor,
// draws the bolt on the back stair and walks down it to the kitchen.
func TestHotelUpperFloors(t *testing.T) {
	g, ann := started(t)
	run := func(line string) string {
		t.Helper()
		g.Command(ann, line)
		return heard(g)[ann]
	}
	if err := g.move("key", ann, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := g.move(ann, "elevator", "", nil); err != nil {
		t.Fatal(err)
	}
	run("use keyhole")
	expect(t, run("press 2"), "The grille rattles shut, and the car starts to move.")
	g.Advance(g.Now() + 12000)
	expect(t, heard(g)[ann], "settles with a bump")
	run("east")
	if g.RoomOf(ann) != "lift-landing-2" {
		t.Fatalf("out of the car on 2, Ann is in %q", g.RoomOf(ann))
	}
	expect(t, run("east"), "Room 207 is locked.") // Nothing behind it.
	if g.RoomOf(ann) != "lift-landing-2" {
		t.Fatalf("a locked guest door let Ann through to %q", g.RoomOf(ann))
	}
	run("north")
	run("north")
	expect(t, run("west"), "You can't go that way.") // Bolted.
	expect(t, run("east"), "padlocked gate")
	run("open bolt")
	run("west")
	if g.RoomOf(ann) != "corridor-1-nw" {
		t.Fatalf("down the back stair, Ann is in %q", g.RoomOf(ann))
	}
	// The first floor reads as a hallway of doors: Room 105's locked door
	// is drawn on the corridor's north side.
	var doors []string
	for _, gl := range g.MapPane(ann).Nodes["corridor-1-nw"].Glyphs {
		doors = append(doors, gl.Owner+" "+gl.Shape+" "+gl.Side)
	}
	if !slices.Contains(doors, "door-105 locked n") {
		t.Errorf("corridor-1-nw's glyphs: %v", doors)
	}
	run("west")
	run("south")
	if g.RoomOf(ann) != "kitchen" {
		t.Fatalf("down the back stairs and south, Ann is in %q", g.RoomOf(ann))
	}
}

// TestHotelCheckout plays one guest's favour: Mr. Rudge's letter went
// down the wrong tube. Shown it, he says goodbye and leaves the hotel.
func TestHotelCheckout(t *testing.T) {
	g, ann := started(t)
	run := func(line string) string {
		t.Helper()
		g.Command(ann, line)
		return heard(g)[ann]
	}
	if err := g.move(ann, "laundry", "", nil); err != nil {
		t.Fatal(err)
	}
	expect(t, run("take letter"), "You don't see that here.")
	run("open receiver")
	expect(t, run("take letter"), "You take")
	if err := g.move(ann, "lobby-east", "", nil); err != nil {
		t.Fatal(err)
	}
	h := run("show letter to traveller")
	expect(t, h, "That’s her hand.")
	expect(t, h, "goes out into the rain")
	if r := g.RoomOf("traveller"); r != "" {
		t.Errorf("Mr. Rudge checked out but is still in %q", r)
	}
}

// TestPressIsUse checks that in every world, whatever answers use answers
// press, open and read as well, unless it has one of its own, and that help
// says so.
func TestPressIsUse(t *testing.T) {
	for _, name := range []string{"hotel", "playground", "kings-road"} {
		t.Run(name, func(t *testing.T) {
			g := world(t, name)
			for _, u := range g.reg.verbs["use"] {
				for _, w := range []string{"press", "open", "read"} {
					if !slices.ContainsFunc(g.reg.verbs[w], func(p *verbDef) bool { return p.component == u.component && !p.GetText() }) {
						t.Errorf("%s answers use but not %s", u.component, w)
					}
				}
			}
			var help strings.Builder
			for _, r := range g.Help() {
				help.WriteString(r.Text)
			}
			if strings.Count(help.String(), "\n  use ") != 1 || !strings.Contains(help.String(), "press, open, read)") {
				t.Errorf("help should list use once, with press:\n%s", help.String())
			}
		})
	}
}

// TestHelpFoldsShortcuts checks that a shortcut for a whole command, like
// north for "go north", has no help line of its own but joins go's.
func TestHelpFoldsShortcuts(t *testing.T) {
	g := world(t, "hotel")
	var help strings.Builder
	for _, r := range g.Help() {
		help.WriteString(r.Text)
	}
	h := help.String()
	if strings.Contains(h, "\n  north") || !strings.Contains(h, "\n  go <something> (also move, walk, north, n, south, s,") {
		t.Errorf("north should be on go's line:\n%s", h)
	}
}
