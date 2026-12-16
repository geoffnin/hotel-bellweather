package game

import (
	"hotel-bellweather/internal/world"
	"strings"
	"testing"
)

// A lobby that stays part of the world: the shuttle opens onto the atrium
// when the host starts, and nobody is moved.
func TestLobbyJoinsTheWorldWhenTheGameStarts(t *testing.T) {
	w := testWorld(t)
	w.Entry = ""
	w.Rooms["shuttle"].Exits["out"] = world.Exit{To: "atrium"}
	w.Rooms["atrium"].Exits["shuttle"] = world.Exit{To: "shuttle"}
	w.Clocks = nil
	s := newGame(t, Compile(w), "a")
	if err := s.Add("b", "Bob"); err != nil {
		t.Fatal(err)
	}
	_, err := s.Apply("a", "out", 0, nil)
	hasCode(t, err, "UNKNOWN_COMMAND")
	_, err = s.Apply("a", "go out", 0, nil)
	hasCode(t, err, "NO_EXIT")
	if strings.Contains(s.View("a").Room.Description, "out") {
		t.Fatal("the lobby shows a way out before the start")
	}
	out := apply(t, s, "a", "start", 0)
	if !s.Flags["started"] {
		t.Fatal("start sets the started flag")
	}
	for _, id := range []string{"a", "b"} {
		if s.parent(playerID(id)) != entity("shuttle") {
			t.Fatal("with no entry room nobody is moved")
		}
		if text, _ := find(out, id, "command", "arrived"); !strings.Contains(text, "Exits: out.") {
			t.Fatalf("each player sees the way out: %q", text)
		}
	}
	apply(t, s, "a", "out", 0)
	if s.parent(playerID("a")) != entity("atrium") {
		t.Fatal("an exit's word walks")
	}
	apply(t, s, "a", "shuttle", 0)
	if s.parent(playerID("a")) != entity("shuttle") {
		t.Fatal("the lobby can be visited again")
	}
	if out, _ := s.Advance(10 * ChimeMS); len(out) != 0 {
		t.Fatal("a world without a clock never chimes")
	}
}

func TestMaxPlayers(t *testing.T) {
	w := testWorld(t)
	w.MaxPlayers = 2
	s := newGame(t, Compile(w), "a")
	if err := s.Add("b", "Bob"); err != nil {
		t.Fatal(err)
	}
	hasCode(t, s.Add("c", "Cy"), "FULL")
	if s.View("a").AcceptingPlayers {
		t.Fatal("a full game takes nobody")
	}
}
