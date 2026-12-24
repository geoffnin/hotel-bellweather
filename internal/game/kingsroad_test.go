package game

import (
	"hotel-bellweather/internal/world"
	"strings"
	"testing"
)

// The King's Road is the second example world: a lobby of two rooms on
// the plains that opens onto a castle with floors above and below, and
// nobody is moved when the game starts.
func TestTheKingsRoad(t *testing.T) {
	w, err := world.Load("../../tests/worlds/kings-road-v2")
	if err != nil {
		t.Fatal(err)
	}
	s := newGame(t, Compile(w), "a")
	apply(t, s, "a", "east", 0)
	_, err = s.Apply("a", "north", 0, nil)
	hasCode(t, err, "NO_EXIT")
	apply(t, s, "a", "take saddlebag", 0)
	apply(t, s, "a", "start", 0)
	s.Advance(60_000)
	if s.parent(playerID("a")) != entity("horse-line") {
		t.Fatal("nobody is moved at the start")
	}
	for _, step := range []string{"north", "north", "look banners", "ask steward who are you", "look edric", "west", "open stone", "down", "west", "take ring", "up", "up", "look chessboard", "down", "south", "south", "west"} {
		apply(t, s, "a", step, 0)
	}
	if s.parent(playerID("a")) != entity("campfire") || s.parent(entity("ring")) != playerID("a") {
		t.Fatal("the walk ends back at the campfire, ring in hand")
	}
	if text := s.lookText(playerID("a"), entity("great-hall")); !strings.Contains(text, "Lord Edric is here.") {
		t.Fatal(text)
	}
}
