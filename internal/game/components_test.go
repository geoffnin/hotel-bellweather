package game

import (
	"maps"
	"slices"
	"testing"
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
	if !slices.Equal(s.visited[playerID("b")], []entity{roomID("atrium"), roomID("gallery")}) {
		t.Fatal("revisiting the starting room duplicated map entries")
	}
	if !newGame(t, d, "c").View("c").AcceptingPlayers {
		t.Fatal("another party was closed")
	}
}

func TestLocationQueriesAndIsolation(t *testing.T) {
	w := testWorld(t)
	// Text IDs are allowed to collide across namespaces.
	w.Items["atrium"] = w.Items["coin"]
	w.NPCs["atrium"] = w.NPCs["keeper"]
	d := Compile(w)
	s := newGame(t, d, "atrium")
	apply(t, s, "atrium", "start", 0)
	room, owner, coin, keeper := roomID("atrium"), playerID("atrium"), itemID("atrium"), npcID("atrium")
	candidates := []entity{room, owner, coin, keeper}
	if got := slices.Collect(s.at(room, candidates)); !slices.Equal(got, []entity{owner, coin, keeper}) {
		t.Fatal(got)
	}
	before := maps.Clone(s.locations)
	candidate := s.Clone()
	apply(t, candidate, "atrium", "take atrium", 0)
	moveTo(t, candidate, keeper, roomID("gallery"))
	_, err := candidate.Apply("atrium", "talk atrium", 0, nil)
	hasCode(t, err, "NO_NPC")
	apply(t, candidate, "atrium", "north", 0)
	apply(t, candidate, "atrium", "talk atrium", 0)
	if v := candidate.View("atrium"); len(v.Inventory) != 1 || v.Inventory[0].ID != "atrium" || len(v.Items) != 0 {
		t.Fatal(v)
	}
	if candidate.parent(coin) != owner {
		t.Fatal("moving the player detached their inventory")
	}
	apply(t, candidate, "atrium", "drop atrium", 0)
	if candidate.parent(coin) != roomID("gallery") {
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
		{roomID("atrium"), roomID("gallery")},
		{playerID("a"), playerID("a")},
		{playerID("b"), playerID("a")},
		{npcID("keeper"), playerID("a")},
		{itemID("switch"), playerID("a")},
		{itemID("coin"), itemID("coin")},
		{itemID("coin"), playerID("absent")},
		{itemID("missing"), roomID("atrium")},
		{playerID("a"), roomID("absent")},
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
	coinDef := w.Items["coin"]
	coinDef.Parent = ""
	w.Items["coin"] = coinDef
	s := newGame(t, Compile(w), "a")
	coin := itemID("coin")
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
	moveTo(t, s, coin, roomID("atrium"))
	apply(t, s, "a", "take coin", 0)
	if s.parent(coin) != playerID("a") {
		t.Fatal("placed item could not be taken")
	}
}
