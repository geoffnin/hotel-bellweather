package game

import (
	"strings"
	"testing"
)

// The hotel's clerk is "a clerk" until he says who he is, then Mr. Alder,
// and answers to clerk, night clerk and alder throughout.
func TestAClerkBecomesMrAlder(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	apply(t, s, "a", "start", 0)
	s.Advance(60_000)
	if text := s.lookText(playerID("a"), roomID("foyer")); !strings.Contains(text, "A clerk is here.") {
		t.Fatal(text)
	}
	_, err := s.Apply("a", "look alder", 0, nil)
	hasCode(t, err, "NO_ITEM")
	for _, input := range []string{"look clerk", "look the night clerk", "talk to the clerk", "talk night clerk"} {
		apply(t, s, "a", input, 0)
	}
	out := apply(t, s, "a", "ask night clerk who are you?", 0)
	if text, _ := find(out, "a", "command", "dialogue"); !strings.HasPrefix(text, "A clerk: Alder.") {
		t.Fatalf("he introduces himself under the name he had: %q", text)
	}
	if !s.Flags["clerk-introduced"] {
		t.Fatal("the reply sets its flag")
	}
	if text := s.lookText(playerID("a"), roomID("foyer")); !strings.Contains(text, "Mr. Alder is here.") {
		t.Fatal(text)
	}
	for _, input := range []string{"look alder", "look mr. alder", "look clerk", "ask alder who are you", "ask to clerk who are you"} {
		apply(t, s, "a", input, 0)
	}
	if text, _ := find(apply(t, s, "a", "ask mr. alder who are you", 0), "a", "command", "dialogue"); !strings.HasPrefix(text, "Mr. Alder: ") {
		t.Fatal(text)
	}
	_, err = s.Apply("a", "take alder", 0, nil)
	hasCode(t, err, "FIXED_ITEM")
}

func TestHotelDetailsAndFloors(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	for _, input := range []string{"look wipers", "look kit", "look glove compartment"} {
		apply(t, s, "a", input, 0)
	}
	apply(t, s, "a", "start", 0)
	s.Advance(60_000)
	for _, step := range []string{"look guest book", "look awning", "west", "look kettle", "west", "take luggage tag", "east", "east", "north", "north", "north", "east", "look window", "west", "south", "south", "south", "out"} {
		apply(t, s, "a", step, 0)
	}
	if s.parent(playerID("a")) != roomID("car") || s.parent(itemID("luggage-tag")) != playerID("a") {
		t.Fatal("the walk ends back in the car with the tag")
	}
}
