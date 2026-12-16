package world

import (
	"math"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

func TestPlaceFollowsExits(t *testing.T) {
	room := func(id, in string, plot *worldpb.Plot) *worldpb.Entity {
		return &worldpb.Entity{Id: id, Room: &worldpb.Room{}, Location: &worldpb.Location{In: in}, Plot: plot}
	}
	exit := func(from, dir, to, back string) *worldpb.Entity {
		return &worldpb.Entity{Id: from + "-" + dir, Exit: &worldpb.Exit{From: from, Direction: dir, To: to, Back: back}}
	}
	c := &worldpb.Collection{Entities: []*worldpb.Entity{
		room("hall", "z", nil),
		room("north", "z", nil),
		// Already plotted where hall's east neighbour would go.
		room("fixed", "z", &worldpb.Plot{X: 5, Y: 5}),
		room("east", "z", nil),
		room("upstairs", "z", nil),
		room("island", "z", nil),
		room("elsewhere", "other", nil),
		exit("hall", "north", "north", "south"),
		// Only reachable by its way back.
		exit("east", "west", "fixed", "east"),
		exit("hall", "up", "upstairs", "down"),
		exit("north", "east", "elsewhere", "west"),
	}}
	placed := Place(c)
	if want := []string{"hall", "north", "east", "upstairs", "island", "elsewhere"}; !slices.Equal(placed, want) {
		t.Fatalf("placed %v, want %v", placed, want)
	}
	at := map[string][2]int32{}
	for _, e := range c.Entities {
		if e.Room != nil {
			at[e.Id] = [2]int32{e.Plot.X, e.Plot.Y}
		}
	}
	// fixed is seeded first; east is reached from it through the way back.
	// hall starts a new group two east of everything; north follows it.
	// upstairs (only an up exit) and island start their own groups.
	// elsewhere is on another map, so it starts at 0,0 there.
	want := map[string][2]int32{
		"fixed": {5, 5}, "east": {6, 5}, "hall": {8, 0}, "north": {8, -1},
		"upstairs": {10, 0}, "island": {12, 0}, "elsewhere": {0, 0},
	}
	for id, w := range want {
		if at[id] != w {
			t.Errorf("%s at %v, want %v", id, at[id], w)
		}
	}
	before := proto.Clone(c)
	if again := Place(c); len(again) != 0 || !proto.Equal(before, c) {
		t.Fatalf("a second Place moved %v", again)
	}
}

// On a tie the cell first in reading order wins: above before beside.
func TestPlaceTakesNearestFreeCell(t *testing.T) {
	taken := map[[2]int]bool{{0, 0}: true, {0, -1}: true}
	if got := nearestFree(taken, [2]int{0, -1}); got != [2]int{0, -2} {
		t.Fatalf("got %v", got)
	}
}

// A free cell in a later ring can be closer than the corners of an earlier
// one.
func TestPlaceLooksPastTheFirstFreeRing(t *testing.T) {
	taken := map[[2]int]bool{}
	for y := -3; y <= 3; y++ {
		for x := -3; x <= 3; x++ {
			taken[[2]int{x, y}] = true
		}
	}
	delete(taken, [2]int{3, 3})
	if got := nearestFree(taken, [2]int{0, 0}); got != [2]int{0, -4} {
		t.Fatalf("got %v, want [0 -4]", got)
	}
}

// Plots are int32, so a neighbour past the edge must not wrap around.
func TestPlaceStaysInPlotRange(t *testing.T) {
	edge := [2]int{math.MaxInt32, 0}
	taken := map[[2]int]bool{edge: true, {math.MinInt32, 0}: true}
	got := nearestFree(taken, [2]int{math.MaxInt32 + 1, 0})
	if got[0] != math.MaxInt32 || taken[got] {
		t.Fatalf("got %v", got)
	}
}

func TestPlaceUsesPrototypes(t *testing.T) {
	c := &worldpb.Collection{Entities: []*worldpb.Entity{
		{Id: "study", Prototype: &worldpb.Prototype{}, Room: &worldpb.Room{}},
		{Id: "door", Prototype: &worldpb.Prototype{}, Exit: &worldpb.Exit{From: "hall", Direction: "west", To: "study-1"}},
		{Id: "hall", Room: &worldpb.Room{}, Location: &worldpb.Location{In: "z"}},
		{Id: "study-1", BasedOn: "study", Location: &worldpb.Location{In: "z"}},
		// A prototype's own exit (listed first, pointing west) is never
		// followed; the one based on it is.
		{Id: "hall-east", BasedOn: "door", Exit: &worldpb.Exit{From: "hall", Direction: "east", To: "study-1"}},
		// An exit that inherits its whole Exit component from a prototype.
		{Id: "hall-way", Prototype: &worldpb.Prototype{}, Exit: &worldpb.Exit{From: "hall", Direction: "south", To: "cellar"}},
		{Id: "cellar", Room: &worldpb.Room{}, Location: &worldpb.Location{In: "z"}},
		{Id: "hall-south", BasedOn: "hall-way"},
	}}
	if placed := Place(c); !slices.Equal(placed, []string{"hall", "study-1", "cellar"}) {
		t.Fatalf("placed %v", placed)
	}
	if c.Entities[0].GetPlot() != nil {
		t.Fatal("a prototype was placed")
	}
	if p := c.Entities[3].GetPlot(); p.GetX() != 1 || p.GetY() != 0 {
		t.Fatalf("study-1 at %v", p)
	}
	if p := c.Entities[6].GetPlot(); p.GetX() != 0 || p.GetY() != 1 {
		t.Fatalf("cellar at %v, want south of hall", p)
	}
}

func TestPlaceSpreadsFromPlottedInheritedRooms(t *testing.T) {
	c := &worldpb.Collection{Entities: []*worldpb.Entity{
		{Id: "study", Prototype: &worldpb.Prototype{}, Room: &worldpb.Room{}},
		{Id: "a", BasedOn: "study", Location: &worldpb.Location{In: "z"}, Plot: &worldpb.Plot{}},
		{Id: "b", Room: &worldpb.Room{}, Location: &worldpb.Location{In: "z"}},
		{Id: "a-east", Exit: &worldpb.Exit{From: "a", Direction: "east", To: "b"}},
	}}
	Place(c)
	if p := c.Entities[2].GetPlot(); p.GetX() != 1 || p.GetY() != 0 {
		t.Fatalf("b at %v, want east of a", p)
	}
}
