package editor

import (
	"slices"
	"testing"
)

func TestLinksIndexTheHotel(t *testing.T) {
	w, err := Open("../../worlds/hotel", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	s, err := w.State()
	if err != nil {
		t.Fatal(err)
	}
	has := func(want Link) {
		t.Helper()
		if !slices.ContainsFunc(s.Links, func(l Link) bool {
			return l.From == want.From && l.To == want.To && l.Kind == want.Kind && l.Verb == want.Verb && l.Via == want.Via
		}) {
			t.Errorf("no link %s -%s %s-> %s (via %q)", want.From, want.Kind, want.Verb, want.To, want.Via)
		}
	}
	// The reception bell reveals the passage east of the hallway.
	has(Link{From: "bell", To: "hallway-east", Kind: "effect", Verb: "reveals", Via: "flag:door-revealed"})
	has(Link{From: "bell", To: "flag:door-revealed", Kind: "fact", Verb: "sets"})
	has(Link{From: "hallway-east", To: "flag:door-revealed", Kind: "fact", Verb: "needs"})
	has(Link{From: "hallway-east", To: "hallway", Kind: "ref", Verb: "leads out of"})
	has(Link{From: "bell", To: "foyer", Kind: "ref", Verb: "is in"})
	has(Link{From: "clerk", To: "file:dialogue/clerk.textproto", Kind: "ref", Verb: "speaks"})
	// A switch turns what depends on it on and off.
	has(Link{From: "crown", To: "board", Kind: "effect", Verb: "switches", Via: "state:crown.lit"})

	again, _ := w.State()
	if !slices.Equal(s.Links, again.Links) {
		t.Error("links come out in a different order each time")
	}
}
