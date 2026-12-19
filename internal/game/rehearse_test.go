package game

import (
	"slices"
	"strings"
	"testing"
)

// A rehearsal stands the player beside the NPC with the chosen setup, so a
// late-game line can be tried at once.
func TestRehearse(t *testing.T) {
	d := Compile(hotel(t))
	s, err := d.Rehearse(Rehearsal{NPC: "clerk", Carrying: []string{"key"}, Rapport: 2, Topics: []string{"manager"}, Flags: []string{"clerk-introduced"}})
	if err != nil {
		t.Fatal(err)
	}
	say := func(input string) string {
		t.Helper()
		out, err := s.Apply(RehearsalPlayer, input, 0, nil)
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		text, ok := find(out, RehearsalPlayer, "command", "dialogue")
		if !ok {
			t.Fatalf("%s: no dialogue", input)
		}
		return text
	}
	if text := say("ask alder about the manager"); !strings.Contains(text, "after dark") {
		t.Fatalf("warm line: %q", text)
	}
	if text := say("show key to clerk"); !strings.Contains(text, "That's the one") {
		t.Fatalf("show: %q", text)
	}
	if s.Rapport("clerk") != 2 || !slices.Contains(s.KnownTopics(), "manager") || !slices.Contains(s.SetFlags(), "clerk-introduced") {
		t.Fatalf("state: %d %v %v", s.Rapport("clerk"), s.KnownTopics(), s.SetFlags())
	}
	if !slices.Equal(s.Carried(RehearsalPlayer), []string{"key"}) {
		t.Fatalf("carried: %v", s.Carried(RehearsalPlayer))
	}
	if _, err := d.Rehearse(Rehearsal{NPC: "key"}); err == nil {
		t.Fatal("a thing with no speech can't be rehearsed")
	}
	if _, err := d.Rehearse(Rehearsal{NPC: "clerk", Carrying: []string{"clerk"}}); err == nil {
		t.Fatal("only portable things can be carried")
	}
}

// A slow opening is played out in full, so it can't carry the player away
// from the NPC once the chat begins.
func TestRehearseSlowOpening(t *testing.T) {
	w := hotel(t)
	w.OpeningPaceMS = 60 * 60_000
	s, err := Compile(w).Rehearse(Rehearsal{NPC: "clerk"})
	if err != nil {
		t.Fatal(err)
	}
	if s.openingNext >= 0 {
		t.Fatal("the opening is still playing")
	}
	s.Advance(24 * 60 * 60_000)
	if _, err := s.Apply(RehearsalPlayer, "talk clerk", 0, nil); err != nil {
		t.Fatal(err)
	}
}
