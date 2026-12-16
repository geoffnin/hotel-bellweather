package game

import (
	"maps"
	"slices"
	"testing"

	"hotel-bellweather/internal/world"
)

func TestAdmissionIndependentOfLocation(t *testing.T) {
	w := testWorld(t)
	w.StartingRoom = w.Entry
	d := Compile(w)
	s := newGame(t, d, "a")
	if err := s.Add("b", "Bob"); err != nil {
		t.Fatal(err)
	}
	if v := s.View("b"); v.Room.ID != "atrium" || !v.AcceptingPlayers {
		t.Fatal(v)
	}
	// The lobby is the start room's zone, here the whole observatory, so
	// players can walk it before the game starts.
	apply(t, s, "b", "north", 0)
	apply(t, s, "b", "south", 0)
	_, err := s.Apply("b", "start", 0, nil)
	hasCode(t, err, "HOST_ONLY")
	if !s.View("a").AcceptingPlayers {
		t.Fatal("failed start closed the game")
	}
	apply(t, s, "a", "start", 0)
	if v := s.View("b"); v.Room.ID != "atrium" || v.AcceptingPlayers {
		t.Fatal(v)
	}
	apply(t, s, "b", "north", 0)
	apply(t, s, "b", "south", 0)
	hasCode(t, s.Add("c", "Carol"), "STARTED")
	if !slices.Equal(s.visited[playerID("b")], []entity{entity("atrium"), entity("gallery")}) {
		t.Fatal("revisiting the starting room duplicated map entries")
	}
	if !newGame(t, d, "c").View("c").AcceptingPlayers {
		t.Fatal("another party was closed")
	}
}

func TestLocationQueriesAndIsolation(t *testing.T) {
	w := testWorld(t)
	d := Compile(w)
	// A player's id may equal an authored id: players have their own prefix.
	s := newGame(t, d, "atrium")
	apply(t, s, "atrium", "start", 0)
	room, owner, coin, keeper := entity("atrium"), playerID("atrium"), entity("coin"), entity("keeper")
	candidates := []entity{room, owner, coin, keeper}
	if got := slices.Collect(s.at(room, candidates)); !slices.Equal(got, []entity{owner, coin, keeper}) {
		t.Fatal(got)
	}
	before := maps.Clone(s.locations)
	candidate := s.Clone()
	apply(t, candidate, "atrium", "take coin", 0)
	moveTo(t, candidate, keeper, entity("gallery"))
	_, err := candidate.Apply("atrium", "talk keeper", 0, nil)
	hasCode(t, err, "NO_NPC")
	apply(t, candidate, "atrium", "north", 0)
	apply(t, candidate, "atrium", "talk keeper", 0)
	if v := candidate.View("atrium"); len(v.Inventory) != 1 || v.Inventory[0].ID != "coin" || len(v.Items) != 0 {
		t.Fatal(v)
	}
	if candidate.parent(coin) != owner {
		t.Fatal("moving the player detached their inventory")
	}
	apply(t, candidate, "atrium", "drop coin", 0)
	if candidate.parent(coin) != entity("gallery") {
		t.Fatal("drop used the original room")
	}
	if !maps.Equal(s.locations, before) || len(s.visited[owner]) != 2 {
		t.Fatal("candidate mutated shared components")
	}
}

func TestRejectIllegalContainment(t *testing.T) {
	s := party(t)
	before := maps.Clone(s.locations)
	for _, pair := range [][2]entity{
		{entity("atrium"), entity("gallery")},
		{playerID("a"), playerID("a")},
		{playerID("b"), playerID("a")},
		{entity("keeper"), playerID("a")},
		{entity("switch"), playerID("a")},
		{entity("coin"), entity("coin")},
		{entity("coin"), playerID("absent")},
		{entity("missing"), entity("atrium")},
		{playerID("a"), entity("absent")},
	} {
		if s.move(pair[0], pair[1]) == nil {
			t.Errorf("accepted %v", pair)
		}
	}
	if !maps.Equal(before, s.locations) {
		t.Fatal("invalid move changed locations")
	}
}

// An item with no starting location is offstage: defined, but nowhere a
// player can see or take it until something moves it.
func TestOffstageItem(t *testing.T) {
	w := testWorld(t)
	w.StartingRoom = w.Entry
	delete(w.Spawn, "coin")
	s := newGame(t, Compile(w), "a")
	coin := entity("coin")
	if _, placed := s.locations[coin]; placed {
		t.Fatal("offstage item has a location")
	}
	for _, it := range s.View("a").Items {
		if it.ID == "coin" {
			t.Fatal("offstage item is visible")
		}
	}
	_, err := s.Apply("a", "take coin", 0, nil)
	if err == nil {
		t.Fatal("took an offstage item")
	}
	moveTo(t, s, coin, entity("atrium"))
	apply(t, s, "a", "take coin", 0)
	if s.parent(coin) != playerID("a") {
		t.Fatal("placed item could not be taken")
	}
}

// Workflows bind and resolve canonical entity ids, so a player whose client id
// equals an authored id is never mistaken for it; marker components hold only
// the entities that have them.
func TestCanonicalIDsAndMarkers(t *testing.T) {
	d := Compile(testWorld(t))
	s := newGame(t, d, "coin")
	coin, player := entity("coin"), playerID("coin")
	if player == coin || player.clientID() != coin.clientID() {
		t.Fatal("player and authored ids should differ inside the engine and agree for clients")
	}
	for _, e := range []entity{coin, player} {
		got := s.targets(coin, &world.Target{Arg: "x"}, map[string]string{"x": string(e)})
		if e == player && len(got) != 0 || e == coin && !slices.Equal(got, []entity{coin}) {
			t.Fatalf("binding %q resolved to %v", e, got)
		}
	}
	if !s.portable[coin] {
		t.Fatal("coin should be portable")
	}
	for _, marker := range []map[entity]bool{s.portable, s.scenery} {
		for e, v := range marker {
			if !v {
				t.Fatalf("%q is in a marker component without having it", e)
			}
		}
	}
	if _, ok := s.portable[entity("keeper")]; ok {
		t.Fatal("keeper isn't portable")
	}
}
