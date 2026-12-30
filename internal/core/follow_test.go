package core

import (
	"strings"
	"testing"
)

// Bo follows Maya into the lift, rides up with her, and out onto the
// landing; walking off on his own lets her go.
func TestFollowAnotherPlayer(t *testing.T) {
	g := load(t)
	maya, bo, cy := g.Join("Maya"), g.Join("Bo"), g.Join("Cy")
	g.Out()

	expect(t, do(g, bo, "unfollow"), "You aren't following anyone.")
	expect(t, do(g, bo, "follow coin"), "You can't follow that.")
	g.Command(bo, "follow maya")
	h := heard(g)
	expect(t, h[bo], "You start following Maya.")
	expect(t, h[maya], "Bo starts following you.")
	expect(t, h[cy], "Bo starts following Maya.")
	expect(t, do(g, bo, "follow maya"), "You are already following Maya.")

	g.Command(maya, "go lift car")
	// What Bo's own move tells him is in his command stream, and Maya
	// reads him arriving in her world stream.
	out := g.Out()
	for _, l := range out {
		want := ""
		switch {
		case l.Player == bo && (strings.Contains(l.Text, "You follow Maya.") || strings.Contains(l.Text, "A brass cage")):
			want = "command"
		case l.Player == maya && l.Text == "Bo arrives.":
			want = "world"
		}
		if want != "" && l.Stream != want {
			t.Errorf("%s was told %q in the %s stream, want %s", l.Player, l.Text, l.Stream, want)
		}
	}
	h = map[Entity]string{}
	for _, l := range out {
		h[l.Player] += l.Text + "\n"
	}
	if g.Holder(bo) != "car" {
		t.Fatalf("Bo is in %q, want the car", g.Holder(bo))
	}
	expect(t, h[bo], "You follow Maya.")
	expect(t, h[bo], "A brass cage")
	expect(t, h[maya], "Bo arrives.")
	if strings.Contains(h[bo], "Maya arrives.") {
		t.Errorf("Bo saw Maya arrive though he came after her: %q", h[bo])
	}
	expect(t, h[cy], "Bo leaves")
	if g.Holder(cy) != "lobby" {
		t.Fatal("Cy moved without following anyone")
	}

	// The car carries them both; then Bo follows her out.
	g.Command(maya, "press 1")
	g.Advance(g.Now() + 4000)
	g.Out()
	g.Command(maya, "go landing")
	if g.Holder(bo) != "landing" {
		t.Fatalf("Bo is in %q, want the landing", g.Holder(bo))
	}
	g.Out()

	// Going somewhere himself, Bo stops following.
	g.Command(bo, "go grille")
	h = heard(g)
	expect(t, h[bo], "You stop following Maya.")
	expect(t, h[maya], "Bo stops following you.")
	g.Command(maya, "go grille")
	g.Out()
	if g.Holder(bo) != "car" || g.Holder(maya) != "car" {
		t.Fatalf("Bo in %q, Maya in %q", g.Holder(bo), g.Holder(maya))
	}

	// A leader can shake off a follower.
	expect(t, do(g, maya, "lose bo"), "Bo isn't following you.")
	g.Command(bo, "follow maya")
	g.Out()
	g.Command(maya, "lose bo")
	h = heard(g)
	expect(t, h[maya], "You slip away from Bo.")
	expect(t, h[bo], "Maya slips away from you.")
	if g.Has(bo, "Following") {
		t.Fatal("Bo still follows Maya")
	}

	// Following each other doesn't loop.
	g.Command(bo, "follow maya")
	g.Command(maya, "follow bo")
	g.Out()
	g.Command(maya, "go landing")
	if g.Holder(bo) != "landing" || g.Holder(maya) != "landing" {
		t.Fatalf("Bo in %q, Maya in %q", g.Holder(bo), g.Holder(maya))
	}
}
