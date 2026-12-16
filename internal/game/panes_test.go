package game

import (
	"encoding/json"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"reflect"
	"slices"
	"testing"
)

func hotel(t *testing.T) *world.World {
	t.Helper()
	w, err := world.Load("../../worlds/hotel")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func nodeStates(p *protocol.MapPane) map[string]string {
	out := map[string]string{}
	for id, n := range p.Nodes {
		out[id] = n.State
	}
	return out
}

func TestMapPaneShowsOnlyWhatThePlayerKnows(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	p := s.MapPane("a")
	if p.Map != "car-zone" || p.Here != "car" || !reflect.DeepEqual(nodeStates(p), map[string]string{"car": "visited"}) || len(p.Edges) != 0 {
		t.Fatalf("in the car: %+v", p)
	}
	apply(t, s, "a", "start", 0)
	s.Advance(60_000) // the hotel paces its arrival
	p = s.MapPane("a")
	want := map[string]string{"foyer": "visited", "hallway": "remembered", "vault": "remembered", "kitchen": "remembered"}
	if p.Map != "ground" || p.Floor != "Ground floor" || p.Here != "foyer" || !reflect.DeepEqual(nodeStates(p), want) {
		t.Fatalf("in the foyer: %+v", p)
	}
	if p.Nodes["hallway"].Name != "" || p.Nodes["foyer"].Name != "Foyer" || p.Nodes["hallway"].At != [2]int{0, -1} {
		t.Fatalf("remembered rooms are nameless: %+v", p.Nodes)
	}
	if want := [][]string{{"foyer", "hallway", "fade"}, {"foyer", "kitchen", "fade"}, {"foyer", "vault", "fade"}}; !reflect.DeepEqual(p.Edges, want) {
		t.Fatalf("edges %v", p.Edges)
	}
	apply(t, s, "a", "north", 0)
	p = s.MapPane("a")
	if _, ok := p.Nodes["hidden-room"]; ok {
		t.Fatal("a hidden exit's room was sent")
	}
	if p.Nodes["lounge"].State != "remembered" || !slices.ContainsFunc(p.Edges, func(e []string) bool { return slices.Equal(e, []string{"foyer", "hallway"}) }) || !slices.ContainsFunc(p.Edges, func(e []string) bool { return slices.Equal(e, []string{"elevator", "hallway", "locked"}) }) {
		t.Fatalf("in the hallway: %+v", p)
	}
	apply(t, s, "a", "south", 0)
	apply(t, s, "a", "use bell", 0)
	if s.MapPane("a").Nodes["hidden-room"].State != "remembered" {
		t.Fatal("a revealed exit's room should show")
	}
}

func TestMapPaneDrawsFarAndOffMapExits(t *testing.T) {
	w := hotel(t)
	// A secret passage from the lounge back to the foyer, two rooms away, and
	// a way from the foyer back to the car, which is on another map.
	w.Rooms["lounge"].Exits["down"] = world.Exit{To: "foyer"}
	w.Rooms["foyer"].Exits["out"] = world.Exit{To: "car"}
	s := newGame(t, Compile(w), "a")
	apply(t, s, "a", "start", 0)
	s.Advance(60_000) // the hotel paces its arrival
	p := s.MapPane("a")
	if !reflect.DeepEqual(p.Nodes["foyer"].Links, []protocol.MapLink{{Kind: "named", Seen: true}}) {
		t.Fatalf("links %+v", p.Nodes["foyer"].Links)
	}
	for _, step := range []string{"north", "north"} {
		apply(t, s, "a", step, 0)
	}
	p = s.MapPane("a")
	found := false
	for _, e := range p.Edges {
		found = found || reflect.DeepEqual(e, []string{"foyer", "lounge", "named"})
	}
	if !found {
		t.Fatalf("the passage should be a dotted line: %v", p.Edges)
	}
}

func TestMapPaneNeedsAPlottedWorld(t *testing.T) {
	s := newGame(t, Compile(testWorld(t)), "a")
	if s.MapPane("a") != nil {
		t.Fatal("a world with no plots should send no map")
	}
	if s.RoomPane("a") == nil {
		t.Fatal("the room pane doesn't need plots")
	}
}

func TestRoomPane(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	if err := s.Add("b", "Bo"); err != nil {
		t.Fatal(err)
	}
	apply(t, s, "a", "start", 0)
	s.Advance(60_000) // the hotel paces its arrival
	apply(t, s, "a", "north", 0)
	apply(t, s, "a", "south", 0)
	p := s.RoomPane("a")
	raw, _ := json.Marshal(p)
	want := `{"type":"room","name":"Foyer","exits":[{"dir":"east"},{"dir":"north","to":"Hallway"},{"dir":"out","to":"The car"},{"dir":"west"}],` +
		`"people":[{"name":"Bo"},{"name":"A clerk"}],"things":[{"name":"reception bell","usable":true},{"name":"grandfather clock"}],` +
		`"party":[{"name":"Alice","online":true,"self":true,"where":"Foyer"},{"name":"Bo","online":true,"where":"Foyer"}]}`
	if string(raw) != want {
		t.Fatalf("got  %s\nwant %s", raw, want)
	}
}

func TestRefreshSendsOnlyChanges(t *testing.T) {
	s := newGame(t, Compile(hotel(t)), "a")
	first := s.Refresh()
	if len(first) != 3 || first[0].Message.Type != "map" || first[1].Message.Type != "room" || first[2].Message.Type != "vocab" {
		t.Fatalf("first refresh %+v", first)
	}
	raw, _ := json.Marshal(first[0].Message)
	if string(raw[:13]) != `{"type":"map"` {
		t.Fatalf("a pane is sent as itself: %s", raw)
	}
	if again := s.Refresh(); len(again) != 0 {
		t.Fatalf("nothing changed, yet %d panes", len(again))
	}
	if err := s.Add("b", "Bo"); err != nil {
		t.Fatal(err)
	}
	again := s.Refresh()
	// a's room and vocab now name Bo; b gets all three.
	if len(again) != 5 || again[0].Message.Type != "room" || again[0].Recipients[0] != "a" || again[1].Message.Type != "vocab" {
		t.Fatalf("a new passenger changes a's room and vocab and sends b every pane: %+v", again)
	}
	s.Forget("a")
	if again := s.Refresh(); len(again) != 3 {
		t.Fatalf("after Forget every pane goes again, got %d", len(again))
	}
}
