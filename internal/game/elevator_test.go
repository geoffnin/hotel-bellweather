package game

import (
	"hotel-bellweather/internal/protocol"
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

func step(t *testing.T, s *State, input, want string) string {
	t.Helper()
	got := said(apply(t, s, "a", input, 0))
	if !strings.Contains(got, want) {
		t.Fatalf("%s: want %q in\n%s", input, want, got)
	}
	return got
}

// The elevator is one room that moves: its name never changes, its buttons
// move it, and a floor's grille is a locked door while the car is elsewhere.
func TestHotelElevatorIsARoomThatMoves(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	apply(t, s, "a", "start", 0)
	s.Advance(60_000)
	for _, input := range []string{"north", "north", "take key", "south"} {
		apply(t, s, "a", input, 0)
	}
	step(t, s, "look", "west (locked)")
	step(t, s, "west", "empty shaft")
	step(t, s, "look button", "It is dark.")
	step(t, s, "press button", "rises into view")
	step(t, s, "look button", "It is lit")
	step(t, s, "west", "Service elevator")
	step(t, s, "look", "Exits: east.")
	step(t, s, "press b", "won't light")
	// The key works on the lock it fits, said either way.
	step(t, s, "use key", "The key turns")
	step(t, s, "use panel with key", "already turned")
	step(t, s, "look keyhole", "turned to ON")
	got := step(t, s, "push b", "settles with a bump")
	if strings.Contains(got, "exchange") && strings.HasPrefix(got, "Basement") {
		t.Fatal("riding the car must not move the player out of it")
	}
	if s.parent(playerID("a")) != roomID("elevator") {
		t.Fatal("the player rides in the car")
	}
	step(t, s, "look", "Exits: west.")
	step(t, s, "west", "Basement telephone exchange")
	step(t, s, "east", "Service elevator")
	step(t, s, "press g", "hallway slides into view")
	step(t, s, "east", "Hallway")
	// Call it back down from the exchange side: the hallway grille locks.
	apply(t, s, "a", "west", 0)
	apply(t, s, "a", "press b", 0)
	apply(t, s, "a", "west", 0)
	step(t, s, "look", "east")
	if p := s.MapPane("a"); p.Nodes["exchange"].Links == nil || !slices.ContainsFunc(p.Nodes["exchange"].Links, func(l protocol.MapLink) bool { return l.Side == "e" }) {
		t.Fatalf("the car door is drawn on the exchange's east side: %+v", p.Nodes["exchange"])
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
