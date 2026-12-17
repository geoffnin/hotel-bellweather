package game

import (
	"hotel-bellweather/internal/world"
	"strings"
	"testing"
)

func TestDescriptionSummaryAndDetails(t *testing.T) {
	w := testWorld(t)
	r := w.Descriptions["atrium"]
	r.Summary = "SUMMARY"
	r.Details = []world.Detail{{Names: []string{"brass rail", "rail"}, Text: "RAIL"}}
	w.Descriptions["atrium"] = r
	s := newGame(t, Compile(w), "a")
	apply(t, s, "a", "start", 0)
	for _, input := range []string{"look rail", "look at the brass rail", "x Brass  Rail"} {
		if text, _ := find(apply(t, s, "a", input, 0), "a", "command", "examine"); text != "RAIL" {
			t.Fatalf("%s: %q", input, text)
		}
	}
	_, err := s.Apply("a", "take rail", 0, nil)
	hasCode(t, err, "FIXED_ITEM")
	apply(t, s, "a", "north", 0)
	text, _ := find(apply(t, s, "a", "south", 0), "a", "command", "moved")
	if !strings.Contains(text, "SUMMARY") || strings.Contains(text, r.Text) {
		t.Fatalf("a return visit shows the summary, not the full text: %q", text)
	}
}

func TestPlayersAreDescribedButNotCarried(t *testing.T) {
	w := testWorld(t)
	w.PlayerDescription = "{name} wears a travelling cloak."
	s := newGame(t, Compile(w), "a")
	if err := s.Add("b", "Bob"); err != nil {
		t.Fatal(err)
	}
	if text, _ := find(apply(t, s, "a", "look bob", 0), "a", "command", "examine"); text != "Bob wears a travelling cloak." {
		t.Fatal(text)
	}
	if text, _ := find(apply(t, s, "a", "look me", 0), "a", "command", "examine"); text != "Alice wears a travelling cloak." {
		t.Fatal(text)
	}
	for _, input := range []string{"take bob", "take me"} {
		_, err := s.Apply("a", input, 0, nil)
		hasCode(t, err, "FIXED_ITEM")
	}
	_, err := s.Apply("a", "use bob", 0, nil)
	hasCode(t, err, "NO_ACTION")
	apply(t, s, "a", "start", 0)
	for e := range s.at(entity(w.Entry), s.speakers) {
		_, err := s.Apply("a", "take "+e.clientID(), 0, nil)
		hasCode(t, err, "FIXED_ITEM")
		return
	}
	t.Fatal("the test world needs an NPC in its entry room")
}
