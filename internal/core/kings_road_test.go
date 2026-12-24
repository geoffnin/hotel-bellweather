package core

import (
	"strings"
	"testing"
)

// TestKingsRoadWalkthrough plays the King's Road: the lobby of two rooms
// on the plains, where nobody is moved when the game starts; the steward,
// who becomes Lord Edric; the flagstone and the shaft; the ring; and the
// pardon, which wins.
func TestKingsRoadWalkthrough(t *testing.T) {
	g := world(t, "kings-road")
	ann := g.Join("Ann")
	bo := g.Join("Bo")
	h := heard(g)
	expect(t, h[ann], "A low fire in a ring of stones")
	expect(t, h[ann], "Bo joins the game.")
	run := func(p Entity, line string) map[Entity]string {
		t.Helper()
		g.Command(p, line)
		return heard(g)
	}
	tick := func(ms int64) map[Entity]string {
		g.Advance(g.Now() + ms)
		return heard(g)
	}

	run(ann, "east")
	expect(t, run(ann, "north")[ann], "You can't go that way.") // Hidden until the start
	expect(t, run(ann, "take saddlebag")[ann], "You take the saddlebag.")
	expect(t, tick(25000)[bo], "The fire pops")

	g.Start(ann)
	h = heard(g)
	expect(t, h[ann], "The game begins.")
	expect(t, h[bo], "A rider in the king's blue")
	tick(3000)
	h = tick(3000)
	expect(t, h[bo], "The road north is open.")
	tick(3000)
	if g.RoomOf(ann) != "horse-line" || g.RoomOf(bo) != "campfire" {
		t.Fatalf("nobody is moved at the start: Ann in %q, Bo in %q", g.RoomOf(ann), g.RoomOf(bo))
	}
	expect(t, run(ann, "look")[ann], "The horses are saddled and ready")

	expect(t, run(ann, "north")[ann], "A vaulted passage through the castle wall")
	run(ann, "north")
	expect(t, run(ann, "look banners")[ann], "a newer green banner bearing a stag")
	expect(t, run(ann, "talk steward")[ann], "A steward: Welcome, welcome.")
	expect(t, run(ann, "ask steward where is the king")[ann], "Resting in the tower.")
	expect(t, run(ann, "ask steward about the weather")[ann], "Ask me about the king, or about Castle Harrow.")
	expect(t, run(ann, "ask steward tell me about the castle")[ann], "Harrow has stood four hundred years.")
	expect(t, run(ann, "ask steward who are you")[ann], "Lord Edric, steward of Harrow")
	expect(t, run(ann, "look edric")[ann], "A tall man in a green doublet")
	if p := g.RoomPane(ann); len(p.People) != 1 || p.People[0].Name != "Lord Edric" {
		t.Errorf("the steward is one of the people in the hall: %+v", p.People)
	}
	// The shaft is closed from below too, until the flagstone is lifted.
	run(ann, "down")
	run(ann, "east")
	expect(t, run(ann, "up")[ann], "You can't go that way.")
	run(ann, "west")
	run(ann, "up")
	run(ann, "west")
	expect(t, run(ann, "down")[ann], "You can't go that way.") // under the flagstone
	expect(t, run(ann, "open stone")[ann], "You lever the flagstone up.")
	expect(t, run(ann, "look flagstone")[ann], "Iron rungs lead down a narrow shaft.")
	expect(t, run(ann, "down")[ann], "Black water, and rungs up to the light.")
	run(ann, "west")
	expect(t, run(ann, "take ring")[ann], "You take the signet ring.")
	run(ann, "up")
	expect(t, run(ann, "ask steward where is the king")[ann], "Why are your boots wet?")
	run(ann, "up")
	expect(t, run(ann, "look chessboard")[ann], "hemmed in by his own knights")
	run(ann, "down")

	// Without the ring, nothing can be sealed.
	run(bo, "east")
	run(bo, "north")
	run(bo, "north")
	run(bo, "north")
	run(bo, "east")
	expect(t, run(bo, "seal warrant")[bo], "You need the king's signet ring")
	if phase(g) != "PLAYING" {
		t.Fatalf("phase %q after a failed seal", phase(g))
	}

	run(ann, "east")
	h = run(ann, "seal pardon")
	expect(t, h[ann], "The king returns to his throne.")
	expect(t, h[bo], "Ann seals the pardon.")
	if phase(g) != "FINISHED" || g.Get(g.WorldEntity(), "World", "won") != true {
		t.Errorf("after the pardon, phase %q won %v", phase(g), g.Get(g.WorldEntity(), "World", "won"))
	}
	if e, _ := g.Get(g.WorldEntity(), "World", "ending").(string); !strings.HasPrefix(e, "Ann seals the pardon.") {
		t.Errorf("ending %q", e)
	}
}

// TestKingsRoadWarrant: sealing the warrant ends the game lost.
func TestKingsRoadWarrant(t *testing.T) {
	g := world(t, "kings-road")
	ann := g.Join("Ann")
	g.Start(ann)
	g.Advance(g.Now() + 9000)
	for _, line := range []string{"east", "north", "north", "west", "open flagstone", "down", "west", "take ring", "up", "east"} {
		g.Command(ann, line)
	}
	heard(g)
	g.Command(ann, "use warrant")
	expect(t, heard(g)[ann], "The guards march the king away.")
	if phase(g) != "FINISHED" || g.Get(g.WorldEntity(), "World", "won") != false {
		t.Errorf("after the warrant, phase %q won %v", phase(g), g.Get(g.WorldEntity(), "World", "won"))
	}
}
