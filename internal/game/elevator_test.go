package game

import (
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"slices"
	"strings"
	"testing"
)

// said is what the actor was told by a command.
func said(out []Delivery) string {
	var lines []string
	for _, d := range out {
		if d.Message.Stream == "command" {
			lines = append(lines, d.Message.Text)
		}
	}
	return strings.Join(lines, "\n")
}

// heard is what reached a player in the world stream.
func heard(out []Delivery, id string) string {
	var lines []string
	for _, d := range out {
		if d.Message.Stream == "world" && slices.Contains(d.Recipients, id) {
			lines = append(lines, d.Message.Text)
		}
	}
	return strings.Join(lines, "\n")
}

func step(t *testing.T, s *State, input, want string) string {
	t.Helper()
	got := said(apply(t, s, "a", input, 0))
	if !strings.Contains(got, want) {
		t.Fatalf("%s: want %q in\n%s", input, want, got)
	}
	return got
}

// press is step for a button: what happens comes from the workflow
// listening to it, in the world stream.
func press(t *testing.T, s *State, input, want string) {
	t.Helper()
	out := apply(t, s, "a", input, 0)
	if got := said(out) + "\n" + heard(out, "a"); !strings.Contains(got, want) {
		t.Fatalf("%s: want %q in\n%s", input, want, got)
	}
}

// wait lets game time pass and returns what was delivered meanwhile.
func wait(s *State, ms int64) []Delivery {
	out, _ := s.Advance(s.LastTime + ms)
	return out
}

// The elevator car is a room that docks: docked, it takes its dock's place
// and its grille opens on that floor; on its way, it has no ways out and
// the floor's grille is a locked door with nothing behind it.
func TestHotelElevatorDocksAtEachFloor(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	apply(t, s, "a", "start", 0)
	s.Advance(60_000)
	for _, input := range []string{"north", "north", "take key", "south"} {
		apply(t, s, "a", input, 0)
	}
	// The car starts in the basement.
	step(t, s, "look", "west (locked)")
	step(t, s, "west", "empty shaft")
	if _, ok := s.MapPane("a").Nodes["elevator"]; ok {
		t.Fatal("an empty dock draws nothing behind the grille")
	}
	step(t, s, "look button", "It is dark.")
	step(t, s, "press button", "You press the elevator button.")
	step(t, s, "west", "empty shaft")
	if got := heard(wait(s, 4000), "a"); !strings.Contains(got, "bell chimes") {
		t.Fatalf("the hallway hears the car arrive: %q", got)
	}
	step(t, s, "look button", "It is lit.")
	step(t, s, "west", "Service elevator")
	step(t, s, "look", "Exits: east.")
	if p := s.MapPane("a"); p.Map != "ground" || p.Nodes["elevator"].At != [2]int{-1, -1} {
		t.Fatalf("docked at G, the car is drawn at its dock: %+v", p)
	}
	step(t, s, "look b", "turned to OFF")
	press(t, s, "press b", "nothing changes")
	step(t, s, "use key", "The key turns")
	press(t, s, "press b", "the car starts to move")
	step(t, s, "look", "Exits: none.")
	// One ride at a time: a press mid-ride does nothing until the car arrives.
	press(t, s, "press 1", "You press the 1 button.")
	if len(s.pending) != 1 {
		t.Fatalf("a press mid-ride queues nothing: %d pending", len(s.pending))
	}
	if p := s.MapPane("a"); len(p.Nodes) != 1 || p.Floor == "Ground floor" {
		t.Fatalf("on its way, only the car is on the map: %+v", p)
	}
	if got := heard(wait(s, 4000), "a"); !strings.Contains(got, "settles with a bump") {
		t.Fatalf("the car arrives: %q", got)
	}
	if s.parent(playerID("a")) != entity("elevator") {
		t.Fatal("the player rides in the car")
	}
	// At the exchange the grille is on the other side.
	step(t, s, "look", "Exits: west.")
	if p := s.MapPane("a"); p.Map != "cellar-floor" || p.Floor != "Cellar" {
		t.Fatalf("the map shows the floor the car is on: %+v", p)
	}
	step(t, s, "west", "Basement telephone exchange")
	step(t, s, "east", "Service elevator")
	press(t, s, "press 1", "the car starts to move")
	wait(s, 4000)
	step(t, s, "look", "Exits: east.")
	step(t, s, "east", "First-floor landing")
	press(t, s, "press button", "nothing changes")
	if p := s.MapPane("a"); !slices.ContainsFunc(p.Edges, func(e []string) bool { return slices.Equal(e, []string{"elevator", "landing"}) }) {
		t.Fatalf("the car is beside the landing: %+v", p.Edges)
	}
}

func TestHotelSwitchesSayTheirState(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	step(t, s, "look radio", "It is off.")
	step(t, s, "use radio", "switch the radio on")
	step(t, s, "look radio", "It is on")
}

// Stairs are walked in a compass direction, and lead back the opposite way.
// The map marks them up or down from the floors, on the side they leave by.
func TestHotelStairsGoBackTheWayYouCame(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	apply(t, s, "a", "start", 0)
	s.Advance(60_000)
	for _, input := range []string{"north", "north"} {
		apply(t, s, "a", input, 0)
	}
	if !slices.Contains(s.MapPane("a").Nodes["lounge"].Links, protocol.MapLink{Kind: "up", Side: "n"}) {
		t.Fatalf("lounge links %+v", s.MapPane("a").Nodes["lounge"].Links)
	}
	step(t, s, "north", "First-floor landing")
	if !slices.Contains(s.MapPane("a").Nodes["landing"].Links, protocol.MapLink{Kind: "down", Side: "s", Seen: true}) {
		t.Fatalf("landing links %+v", s.MapPane("a").Nodes["landing"].Links)
	}
	step(t, s, "south", "Lounge")
}

// A room with a one-way exit into a dock still hears the car come and go,
// and before the game starts an exit into a lobby dock is shown, locked.
func TestDockNeighboursAndLobbyDocks(t *testing.T) {
	w := hotel(t)
	d := w.Docks["shaft-g"]
	d.Exits = nil
	w.Docks["shaft-g"] = d
	w.StartingRoom = "hallway"
	s := newGame(t, Compile(w), "a")
	if got := s.beside(entity("shaft-g")); !slices.Equal(got, []entity{entity("hallway")}) {
		t.Fatalf("beside shaft-g = %v", got)
	}
	step(t, s, "look", "west (locked)")
	step(t, s, "press button", "You press the elevator button.")
	if got := heard(wait(s, 4000), "a"); !strings.Contains(got, "bell chimes") {
		t.Fatalf("the hallway hears the car arrive: %q", got)
	}
}

// A button's listeners are worked out at the press, so a call button moved
// into the car during play counts as a car button: it sends the car off
// from inside, with no chains heard in the shaft.
func TestPressedQueriesRunAtThePress(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	button := s.authored["button"]
	for _, e := range []entity{button, playerPrefix + "a"} {
		if err := s.move(e, s.authored["elevator"]); err != nil {
			t.Fatal(err)
		}
	}
	var texts []string
	for _, d := range s.press(button, "a") {
		texts = append(texts, d.Message.Text)
	}
	got := strings.Join(texts, "\n")
	if !strings.Contains(got, "the car starts to move") || strings.Contains(got, "chains") {
		t.Fatalf("a call button in the car is heard as a car button: %q", got)
	}
}

// Only the basement needs the key: with the keyhole OFF the car still
// goes between G and 1, and B clicks and stays put.
func TestUnpoweredCarServesGAndFirst(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	apply(t, s, "a", "start", 0)
	s.Advance(60_000)
	for _, input := range []string{"north", "north", "south"} {
		apply(t, s, "a", input, 0)
	}
	step(t, s, "press button", "You press the elevator button.")
	wait(s, 4000)
	step(t, s, "west", "Service elevator")
	press(t, s, "press b", "nothing changes")
	if s.parent(entity("elevator")) != entity("shaft-g") {
		t.Fatal("B needs the key")
	}
	for _, trip := range []struct{ button, dock string }{{"press 1", "shaft-1"}, {"press g", "shaft-g"}} {
		press(t, s, trip.button, "the car starts to move")
		wait(s, 4000)
		if got := s.parent(entity("elevator")); got != entity(trip.dock) {
			t.Fatalf("%s: the car is at %v", trip.button, got)
		}
	}
}

// A query's location comes from the game for things and moving rooms only;
// fixed rooms keep the floor the world file puts them on, and select reads
// the same live value its where tests.
func TestLiveQueriesKeepFixedLocations(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	rooms := world.Query{With: []string{"room", "location"}, Where: []world.Match{{Component: "location", Field: "in", Equals: "ground"}}}
	if got, want := len(s.find(rooms, nil)), len(hotel(t).Find(rooms, nil)); got == 0 || got != want {
		t.Fatalf("rooms on the ground floor: %d live, %d in the world file", got, want)
	}
	moveTo(t, s, entity("button"), entity("elevator"))
	buttons := world.Query{With: []string{"button", "location"}, Where: []world.Match{{Component: "location", Field: "in", Equals: "elevator"}}, Select: "location.in"}
	for _, in := range s.find(buttons, nil) {
		if in != "elevator" {
			t.Fatalf("select read the world file: %v", s.find(buttons, nil))
		}
	}
}
