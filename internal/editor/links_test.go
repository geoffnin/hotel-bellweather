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
			return l.From == want.From && l.To == want.To && l.Kind == want.Kind && l.Verb == want.Verb && l.Via == want.Via && (want.Flow == "" || l.Flow == want.Flow)
		}) {
			t.Errorf("no link %s -%s %s-> %s (via %q)", want.From, want.Kind, want.Verb, want.To, want.Via)
		}
	}
	// The reception bell reveals the passage east of the hallway.
	// Cause runs from the bell into the flag, and from the flag into the
	// passage that needs it ("in": the passage is acted on).
	has(Link{From: "bell", To: "hallway-east", Kind: "effect", Verb: "reveals", Via: "flag:door-revealed", Flow: "on"})
	has(Link{From: "bell", To: "flag:door-revealed", Kind: "fact", Verb: "sets", Flow: "on"})
	has(Link{From: "hallway-east", To: "flag:door-revealed", Kind: "fact", Verb: "needs", Flow: "in"})
	has(Link{From: "hallway-east", To: "hidden-room", Kind: "ref", Verb: "leads into", Flow: "on"})
	has(Link{From: "beat-door", To: "flag:door-revealed", Kind: "ref", Verb: "is observed by", Flow: "in"})
	has(Link{From: "beat-waking", To: "state:phone.answered", Kind: "ref", Verb: "is observed by", Flow: "in"})
	has(Link{From: "hallway-east", To: "hallway", Kind: "ref", Verb: "leads out of"})
	has(Link{From: "bell", To: "foyer", Kind: "ref", Verb: "is in"})
	for _, l := range s.Links {
		if l.Verb == "is in" && l.Flow != "" {
			t.Errorf("placing %s in %s is said to cause something", l.From, l.To)
		}
	}
	has(Link{From: "clerk", To: "file:dialogue/clerk.textproto", Kind: "ref", Verb: "speaks"})
	// A switch turns what depends on it on and off.
	has(Link{From: "crown", To: "board", Kind: "effect", Verb: "switches", Via: "state:crown.lit"})

	again, _ := w.State()
	if !slices.Equal(s.Links, again.Links) {
		t.Error("links come out in a different order each time")
	}
}

// Moving an entity changes its place in the file, where the order of beats
// is the order of the story; moving it back undoes that.
func TestMoveReordersTheFile(t *testing.T) {
	w := open(t, hotel(t))
	order := func() []string {
		var ids []string
		for _, e := range w.table.GetEntities() {
			if e.GetBeat() != nil {
				ids = append(ids, e.GetId())
			}
		}
		return ids
	}
	before := order()
	to := w.find(before[0])
	from, err := w.Move(before[2], to)
	if err != nil {
		t.Fatal(err)
	}
	if got := order(); got[0] != before[2] || got[1] != before[0] {
		t.Fatalf("after the move the beats are %v", got)
	}
	if _, err := w.Move(before[2], from); err != nil {
		t.Fatal(err)
	}
	if got := order(); !slices.Equal(got, before) {
		t.Fatalf("moving back gave %v, want %v", got, before)
	}
	if _, err := w.Move("nobody", 0); err == nil {
		t.Fatal("moved an entity that doesn't exist")
	}
}
